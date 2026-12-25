package service

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/attachment"
	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const (
	// Of one text. The rest keep their links.
	importMaxImages    = 100
	importImageTries   = 2
	importImageTimeout = 2 * time.Minute
)

// errRepaired ends the writing of a record that is here already, after its images have been seen to.
var errRepaired = errors.New("the record is here already")

// importWords is a title and a body with where they come from. apiURL is where GitHub renders the body.
type importWords struct {
	kind                     model.ImportKind
	key                      string
	title, body, url, apiURL string
}

// words prepares a text for this server: its references and images point here, and it fits.
func (r *recordImporter) words(ctx context.Context, in importWords) (title, body string, err error) {
	if r.repairing {
		return "", "", cmp.Or(r.repairImages(ctx, in), errRepaired)
	}
	title = oneLine(in.title)
	short := len(title) > MaxTitleLen
	if short {
		title = clip(title, MaxTitleLen-len("…")) + "…"
	}
	if title == "" {
		title = "(no title)"
	}
	images := &imageCopier{r: r, in: in, copied: map[string]string{}}
	rewrites := r.rewrites()
	rewrites.Image = func(dest string, _ bool) (string, bool) { return images.link(ctx, dest) }
	body = cleanText(in.body)
	short = short || len(body) > importMaxBodyBytes
	body = markdown.Rewrite(clip(body, importMaxBodyBytes), rewrites)
	if images.err != nil {
		return "", "", images.err
	}
	if err := r.settleImages(ctx, in.record(), images.failed); err != nil {
		return "", "", err
	}
	return title, r.withOriginal(body, in.url, short), nil
}

type imageCopier struct {
	r  *recordImporter
	in importWords
	// By the address in the text; "" for one that couldn't be copied.
	copied   map[string]string
	rendered map[string]string
	// Finds an image that came with a wiki. Nil for other texts.
	local func(dest string) (io.ReadCloser, bool)
	// The keys of the images to copy when a retry goes over a text that is here already. Nil for all.
	only map[string]bool
	// The keys of the images that couldn't be copied.
	failed []string
	err    error
}

func (c *imageCopier) link(ctx context.Context, dest string) (string, bool) {
	if c.err != nil || c.only != nil && !c.only[c.key(dest)] {
		return "", false
	}
	to, seen := c.copied[dest]
	if !seen {
		a, reason, ok, err := c.fetch(ctx, dest)
		if err != nil {
			c.err = err
			return "", false
		}
		switch {
		case !ok:
			return "", false
		case a != nil:
			to = a.URL()
		case reason != "":
			if c.err = c.report(ctx, dest, reason); c.err != nil {
				return "", false
			}
		}
		c.copied[dest] = to
	}
	if to == "" {
		return c.original(dest)
	}
	return to, true
}

// fetch answers false for an image that is not the source's.
func (c *imageCopier) fetch(ctx context.Context, dest string) (a *model.Attachment, reason string, ok bool, err error) {
	if c.local != nil {
		if file, here := c.local(dest); here {
			defer func() { _ = file.Close() }()
			a, reason, err = c.store(ctx, file)
			return a, reason, true, err
		}
	}
	address, upload, ok := c.r.imageAddress(dest)
	if !ok {
		return nil, "", false, nil
	}
	if len(c.copied) >= importMaxImages {
		return nil, "", true, c.r.s.items.Note(ctx, c.r.repo.ID, model.ImportItem{Kind: model.ImportImage, Key: c.in.record() + ":more", State: model.ImportItemLeftOut,
			Reason: fmt.Sprintf("A text has more than %d images. The others still link to the source.", importMaxImages), SourceURL: c.r.sourceLink(c.in.url)})
	}
	a, reason, err = c.copy(ctx, address, upload)
	return a, reason, true, err
}

func (c *imageCopier) report(ctx context.Context, dest, reason string) error {
	it := model.ImportItem{Kind: model.ImportImage, Key: c.key(dest), SourceURL: c.r.sourceLink(c.in.url)}
	if c.in.kind == model.ImportWikiPage {
		// A retry reads the wiki only once.
		it.State, it.Reason = model.ImportItemLeftOut, reason
		return c.r.s.items.Note(ctx, c.r.repo.ID, it)
	}
	c.failed = append(c.failed, it.Key)
	return c.r.problem(ctx, it, reason)
}

// repairImages tries again the images that a text here still links to at the source, and leaves the rest of it alone.
func (r *recordImporter) repairImages(ctx context.Context, in importWords) error {
	record := in.record()
	lost, it := r.lostImages[record], model.ImportItem{Kind: in.kind, Key: importItemKey(in.key)}
	if len(lost) == 0 {
		return nil
	}
	text, err := r.s.items.Text(ctx, r.repo.ID, it)
	if err != nil {
		return err
	}
	images := &imageCopier{r: r, in: in, copied: map[string]string{}, only: lost}
	repaired := markdown.Rewrite(text, markdown.Rewrites{Image: func(dest string, _ bool) (string, bool) { return images.link(ctx, dest) }})
	if images.err != nil {
		return images.err
	}
	if repaired != text {
		if ok, err := r.s.items.SetText(ctx, r.repo.ID, it, text, repaired); err != nil || !ok {
			// Someone is editing it, so the next retry tries again.
			return err
		}
	}
	return r.settleImages(ctx, record, images.failed)
}

// settleImages takes back the problems of a text's images, except for those that remain.
func (r *recordImporter) settleImages(ctx context.Context, record string, failed []string) error {
	for key := range r.lostImages[record] {
		if slices.Contains(failed, key) {
			continue
		}
		if err := r.s.items.Forget(ctx, r.repo.ID, model.ImportImage, key); err != nil {
			return err
		}
	}
	delete(r.lostImages, record)
	return nil
}

func (in importWords) record() string { return string(in.kind) + ":" + importItemKey(in.key) }

// original spells out a GitLab upload's address, which its texts give without a host.
func (c *imageCopier) original(dest string) (string, bool) {
	if !strings.HasPrefix(dest, "/uploads/") {
		return "", false
	}
	return c.r.origin.String() + c.r.sourcePath + dest, true
}

// key names an image the same whether or not its address has been spelled out by original.
func (c *imageCopier) key(dest string) string {
	if upload, ok := strings.CutPrefix(dest, c.r.origin.String()+c.r.sourcePath); ok && strings.HasPrefix(upload, "/uploads/") {
		dest = upload
	}
	sum := sha256.Sum256([]byte(dest))
	return c.in.record() + ":" + hex.EncodeToString(sum[:8])
}

// copy answers with a reason when the image stays where it is, and with an error only when the job can't go on.
func (c *imageCopier) copy(ctx context.Context, address string, upload bool) (*model.Attachment, string, error) {
	r := c.r
	if reason, err := r.noSpace(ctx, 1); reason != "" || err != nil {
		return nil, reason, err
	}
	if r.run.job.Provider == model.ImportProviderGitHub && r.run.job.SourcePrivate {
		private, err := c.privateAddress(ctx, address)
		if err != nil {
			return nil, "", err
		}
		address = private
	}
	var resp *http.Response
	var err error
	if upload {
		if resp, err = r.src.api().openFile(ctx, address, importImageTries); errors.Is(err, errSourceGone) {
			resp, err = r.src.api().openFile(ctx, r.webUpload(address), importImageTries)
		}
	} else {
		resp, err = r.src.api().openAsAnyone(ctx, address, importImageTries)
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", context.Cause(ctx)
		}
		slog.Info("import: image not fetched", "job_id", r.run.job.ID, "error", redactURL(err))
		return nil, "An image couldn't be fetched, so it still links to the source.", nil
	}
	body := closeAfter(resp.Body, importImageTimeout)
	defer func() { _ = body.Close() }()
	return c.store(ctx, body)
}

func (c *imageCopier) store(ctx context.Context, body io.Reader) (*model.Attachment, string, error) {
	r := c.r
	if r.s.attachments == nil {
		return nil, "", ErrStorageUnconfigured
	}
	if reason, err := r.noSpace(ctx, 1); reason != "" || err != nil {
		return nil, reason, err
	}
	a, err := r.s.attachments.Upload(ctx, r.repo.ID, r.run.job.UserID, body)
	switch {
	case err == nil:
		r.copiedBytes += a.Size
		return a, "", nil
	case errors.Is(err, attachment.ErrTooLarge):
		return nil, "An image is larger than 10 MB, so it still links to the source.", nil
	case errors.Is(err, attachment.ErrUnsupportedType), errors.Is(err, attachment.ErrInvalidImage), errors.Is(err, attachment.ErrDimensions):
		return nil, "An image is not a PNG, JPEG, GIF or WebP file that can be stored here, so it still links to the source.", nil
	case ctx.Err() != nil:
		return nil, "", context.Cause(ctx)
	case errors.Is(err, errSourceRead):
		return nil, "An image couldn't be fetched, so it still links to the source.", nil
	}
	return nil, "", err
}

// noSpace also counts what this run has copied: images and release files are not part of a repository's size.
func (r *recordImporter) noSpace(ctx context.Context, size int64) (string, error) {
	if r.s.repo.quota == nil {
		return "", nil
	}
	used, limit, err := r.s.repo.quota.usedStorage(ctx, RepoQuotaOwner(r.repo))
	if err != nil {
		return "", err
	}
	if limit > 0 && used+r.copiedBytes+max(size, 1) > limit {
		return "The owner's storage quota is used up.", nil
	}
	return "", nil
}

var errSourceRead = errors.New("reading from the source failed")

// timedBody ends a download that a server drags out, and marks its errors as the source's rather than the storage's.
type timedBody struct {
	io.ReadCloser
	timer *time.Timer
}

func closeAfter(body io.ReadCloser, d time.Duration) io.ReadCloser {
	return timedBody{body, time.AfterFunc(d, func() { _ = body.Close() })}
}

func (b timedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil && err != io.EOF {
		err = errors.Join(errSourceRead, err)
	}
	return n, err
}

func (b timedBody) Close() error {
	b.timer.Stop()
	return b.ReadCloser.Close()
}

// The hosts of images pasted into github.com, besides its own.
var githubImageHosts = map[string]bool{"user-images.githubusercontent.com": true, "private-user-images.githubusercontent.com": true}

var gitlabUploadRe = regexp.MustCompile(`^/uploads/([0-9a-f]{32})/([^/]+)$`)

// imageAddress is where to fetch an image that the source hosts. Nothing else is ever requested: a text could name any
// address, and who reads it at the source must not learn of the import. upload marks one of the project's own GitLab
// uploads, the only kind that is asked for with the token.
func (r *recordImporter) imageAddress(dest string) (address string, upload, ok bool) {
	gitlab := r.run.job.Provider == model.ImportProviderGitLab
	if gitlab && strings.HasPrefix(dest, "/uploads/") {
		dest = r.origin.String() + r.sourcePath + dest
	}
	u, err := url.Parse(dest)
	if err != nil || u.User != nil {
		return "", false, false
	}
	if !sameOrigin(u, r.origin) {
		github := u.Scheme == "https" && strings.EqualFold(r.origin.Host, "github.com") && githubImageHosts[strings.ToLower(u.Host)]
		return u.String(), false, github
	}
	if rest, own := strings.CutPrefix(u.Path, r.sourcePath); gitlab && own {
		if m := gitlabUploadRe.FindStringSubmatch(rest); m != nil && m[2] != "." && m[2] != ".." {
			project := url.PathEscape(strings.Trim(r.sourcePath, "/"))
			return r.src.api().endpoint("/projects/"+project+"/uploads/"+m[1]+"/"+url.PathEscape(m[2]), nil), true, true
		}
	}
	return u.String(), false, true
}

// webUpload is for a GitLab that is too old to have uploads in its API.
func (r *recordImporter) webUpload(address string) string {
	return r.origin.String() + r.sourcePath + address[strings.LastIndex(address, "/uploads/"):]
}

var imageIDRe = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// privateAddress finds the short-lived address of a private repository's image. Only GitHub's rendering of the text has
// it, and the image's UUID is what the two have in common.
func (c *imageCopier) privateAddress(ctx context.Context, address string) (string, error) {
	id := imageIDRe.FindString(address)
	if id == "" || c.in.apiURL == "" {
		return address, nil
	}
	if c.rendered == nil {
		c.rendered = map[string]string{}
		var out struct {
			Body string `json:"body_html"`
		}
		api := c.r.src.api()
		u, err := url.Parse(c.in.apiURL)
		if err != nil || !sameOrigin(u, api.base) {
			return address, nil
		}
		if _, err := api.request(ctx, "GET", c.in.apiURL, "application/vnd.github.full+json", nil, &out); err != nil && !sourceRefused(err) {
			return "", err
		}
		for _, src := range markdown.ImageSources(out.Body) {
			if u, err := url.Parse(src); err == nil && githubImageHosts[strings.ToLower(u.Host)] && u.Scheme == "https" {
				c.rendered[imageIDRe.FindString(u.Path)] = src
			}
		}
	}
	if private := c.rendered[id]; private != "" {
		return private, nil
	}
	return address, nil
}
