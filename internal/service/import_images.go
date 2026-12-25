package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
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

// importWords is a title and a body with where they come from. apiURL is where GitHub renders the body.
type importWords struct {
	kind                     model.ImportKind
	key                      string
	title, body, url, apiURL string
}

// words prepares a text for this server: its references and images point here, and it fits.
func (r *recordImporter) words(ctx context.Context, in importWords) (title, body string, err error) {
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
	err   error
}

func (c *imageCopier) link(ctx context.Context, dest string) (string, bool) {
	var file io.ReadCloser
	var here bool
	if c.local != nil && c.err == nil {
		if file, here = c.local(dest); here {
			defer func() { _ = file.Close() }()
		}
	}
	address, upload, ok := c.r.imageAddress(dest)
	if !here && !ok || c.err != nil {
		return "", false
	}
	to, seen := c.copied[dest]
	if !seen {
		if len(c.copied) >= importMaxImages {
			return c.original(dest)
		}
		var a *model.Attachment
		var reason string
		var err error
		if here {
			a, reason, err = c.store(ctx, file)
		} else {
			a, reason, err = c.copy(ctx, address, upload)
		}
		if err != nil {
			c.err = err
			return "", false
		}
		if a != nil {
			to = a.URL()
		} else if c.err = c.r.problem(ctx, c.item(dest), reason); c.err != nil {
			return "", false
		}
		c.copied[dest] = to
	}
	if to == "" {
		return c.original(dest)
	}
	return to, true
}

// original spells out a GitLab upload's address, which its texts give without a host.
func (c *imageCopier) original(dest string) (string, bool) {
	if !strings.HasPrefix(dest, "/uploads/") {
		return "", false
	}
	return c.r.origin.String() + c.r.sourcePath + dest, true
}

func (c *imageCopier) item(dest string) model.ImportItem {
	sum := sha256.Sum256([]byte(dest))
	return model.ImportItem{
		Kind: model.ImportImage, Key: string(c.in.kind) + ":" + importItemKey(c.in.key) + ":" + hex.EncodeToString(sum[:8]), SourceURL: c.r.sourceLink(c.in.url),
	}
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
