package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const (
	importFileTries    = 3
	importFileTimeout  = 2 * time.Hour
	importMaxFileLinks = 100
)

func (r *recordImporter) releases(ctx context.Context) error {
	return eachPage(ctx, r, model.ImportRelease, r.src.releases, func(page []sourceRelease) error {
		err := importAll(ctx, r, model.ImportRelease, page,
			func(v sourceRelease) model.ImportItem { return model.ImportItem{Key: v.key, SourceURL: v.url} }, r.addRelease)
		if err != nil {
			return err
		}
		// Also those of a release that is already here: the import may have stopped between them.
		for _, v := range page {
			if err := r.releaseFiles(ctx, v); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *recordImporter) addRelease(ctx context.Context, it model.ImportItem, v sourceRelease) error {
	if v.created.After(r.run.job.CreatedAt) {
		return nil
	}
	if !validTagName(v.tag) {
		return r.problem(ctx, it, "Its tag has a name that isn't valid here.")
	}
	if !v.draft && r.s.repo.code.RefHash(ctx, r.repo.OwnerName, r.repo.Name, plumbing.NewTagReferenceName(v.tag)) == "" {
		return r.problem(ctx, it, "Its tag "+v.tag+" didn't arrive.")
	}
	release := model.Release{TagName: v.tag, IsDraft: v.draft, IsPrerelease: v.prerelease, CreatedAt: v.created}
	if !v.draft {
		release.PublishedAt = orTime(v.published, v.created)
	}
	title, body, err := r.words(ctx, importWords{kind: it.Kind, key: it.Key, title: v.name, body: v.body, url: v.url, apiURL: v.apiURL})
	if err != nil {
		return err
	}
	if release.Body = body + fileLinks(v.externalLinks); strings.TrimSpace(v.name) != "" {
		release.Name = title
	}
	return r.s.items.AddRelease(ctx, r.repo.ID, it, r.person(v.author), release)
}

var markdownText = strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`, "<", `\<`, "*", `\*`, "_", `\_`, "`", "\\`", "!", `\!`)

// fileLinks lists the files that stay where they are.
func fileLinks(links []importFile) string {
	var b strings.Builder
	for i, l := range links {
		u, err := url.Parse(l.address)
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || i >= importMaxFileLinks {
			continue
		}
		if b.Len() == 0 {
			b.WriteString("\n\n")
		}
		name := clip(oneLine(l.name), importMaxNameLen)
		if name == "" {
			name = u.Host
		}
		address := strings.NewReplacer("<", "%3C", ">", "%3E", " ", "%20").Replace(u.String())
		fmt.Fprintf(&b, "- [%s](<%s>)\n", markdownText.Replace(name), address)
	}
	return b.String()
}

func (r *recordImporter) releaseFiles(ctx context.Context, v sourceRelease) error {
	if len(v.files) == 0 {
		return nil
	}
	release, err := r.s.items.ImportedRelease(ctx, r.repo.ID, v.key)
	if err != nil || release == 0 {
		return err
	}
	return importAll(ctx, r, model.ImportFile, v.files,
		func(f importFile) model.ImportItem {
			return model.ImportItem{Key: v.key + ":" + f.key, SourceURL: v.url}
		},
		func(ctx context.Context, it model.ImportItem, f importFile) error {
			reason, err := r.copyFile(ctx, &it, release, f)
			switch {
			case err != nil:
				return err
			case reason != "":
				return r.problem(ctx, it, clip(oneLine(f.name), importMaxNameLen)+": "+reason)
			}
			return r.s.items.Done(ctx, r.repo.ID, it)
		})
}

// copyFile sets the item's local ID, or answers with the reason why the file stays at the source.
func (r *recordImporter) copyFile(ctx context.Context, it *model.ImportItem, release int64, f importFile) (string, error) {
	assets := r.s.assets
	if assets == nil {
		return "", ErrStorageUnconfigured
	}
	name, err := CleanReleaseAssetName(f.name)
	if err != nil {
		return "It has no usable name.", nil
	}
	if it.LocalID, err = r.s.items.UnrecordedFile(ctx, r.repo.ID, release, r.run.job.UserID, name); err != nil || it.LocalID != 0 {
		return "", err
	}
	if f.size > assets.MaxBytes() {
		return importFileTooLarge(assets), nil
	}
	if reason, err := r.noSpace(ctx, f.size); reason != "" || err != nil {
		return reason, err
	}
	resp, err := r.openReleaseFile(ctx, f)
	if err != nil {
		if ctx.Err() != nil {
			return "", context.Cause(ctx)
		}
		var pause *importPause
		if f.trusted && errors.As(err, &pause) && pause.token {
			return "", err
		}
		slog.Info("import: release file not fetched", "job_id", r.run.job.ID, "error", redactURL(err))
		return "It couldn't be fetched.", nil
	}
	body := closeAfter(resp.Body, importFileTimeout)
	defer func() { _ = body.Close() }()
	if reason, err := r.noSpace(ctx, resp.ContentLength); reason != "" || err != nil {
		return reason, err
	}
	a, err := assets.Upload(ctx, r.repo.ID, release, r.run.job.UserID, name, body)
	switch {
	case err == nil:
		it.LocalID = a.ID
		r.copiedBytes += a.Size
		return "", nil
	case ctx.Err() != nil:
		return "", context.Cause(ctx)
	case errors.Is(err, ErrReleaseAssetTooLarge):
		return importFileTooLarge(assets), nil
	case errors.Is(err, ErrReleaseAssetLimit):
		return "The release has as many files as it may have here.", nil
	case errors.Is(err, ErrReleaseAssetNameTaken):
		return "Another file of the release has the same name here.", nil
	case errors.Is(err, errSourceRead):
		return "It couldn't be fetched.", nil
	}
	return "", err
}

func importFileTooLarge(assets *ReleaseAssetService) string {
	return "It is larger than " + formatImportBytes(assets.MaxBytes()) + "."
}

func (r *recordImporter) openReleaseFile(ctx context.Context, f importFile) (*http.Response, error) {
	if f.trusted {
		return r.src.api().openFile(ctx, f.address, importFileTries)
	}
	resp, err := r.src.api().openAsAnyone(ctx, f.address, importFileTries)
	// GitLab answers a stranger with its sign-in page, which is no file.
	if err == nil && resp.Request != nil && strings.HasSuffix(resp.Request.URL.Path, "/users/sign_in") {
		_ = resp.Body.Close()
		return nil, errSourceGone
	}
	return resp, err
}
