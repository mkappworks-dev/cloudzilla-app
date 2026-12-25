package service

import (
	"context"
	"io"
	"log/slog"
	"net/url"
	"regexp"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/attachment"
)

const importMaxFileDepth = 32

var (
	repoFileRe   = regexp.MustCompile(`^(?:/-)?/(?:blob|raw)/(.+)$`)
	pullNumberRe = regexp.MustCompile(`/(?:pull|merge_requests)/(\d+)`)
)

func (r *recordImporter) repoFile(dest string) (string, bool) {
	u, err := url.Parse(dest)
	if err != nil || u.User != nil {
		return "", false
	}
	rest, own := strings.CutPrefix(u.Path, r.sourcePath)
	if !own {
		return "", false
	}
	if u.Scheme == "https" && strings.EqualFold(u.Host, "raw.githubusercontent.com") && strings.EqualFold(r.origin.Host, "github.com") {
		if file, ok := strings.CutPrefix(rest, "/"); ok {
			return file, true
		}
		return "", false
	}
	m := repoFileRe.FindStringSubmatch(rest)
	if m == nil || !sameOrigin(u, r.origin) {
		return "", false
	}
	return m[1], true
}

func (r *recordImporter) openClone() (*gogit.Repository, error) {
	if r.clone != nil {
		return r.clone, nil
	}
	dir, err := RepoDir(r.s.root, r.repo.OwnerName, r.repo.Name+".git")
	if err != nil {
		return nil, err
	}
	r.clone, err = gogit.PlainOpen(dir)
	return r.clone, err
}

func (r *recordImporter) openRepoFile(ctx context.Context, refAndPath, recordURL string) io.ReadCloser {
	repo, err := r.openClone()
	if err != nil {
		slog.Warn("import: open repository for images", "job_id", r.run.job.ID, "error", err)
		return nil
	}
	parts := strings.Split(strings.TrimPrefix(refAndPath, "refs/heads/"), "/")
	if len(parts) > importMaxFileDepth {
		return nil
	}
	for i := 1; i < len(parts) && ctx.Err() == nil; i++ {
		if commit, _, err := resolveRef(repo, strings.Join(parts[:i], "/")); err == nil {
			if body := imageIn(repo, commit, strings.Join(parts[i:], "/")); body != nil {
				return body
			}
		}
	}
	pull := pullNumberRe.FindStringSubmatch(recordURL)
	if pull == nil {
		return nil
	}
	head, _, err := resolveRef(repo, "refs/pull/"+pull[1]+"/head")
	if err != nil {
		return nil
	}
	for i := 1; i < len(parts) && ctx.Err() == nil; i++ {
		if body := imageIn(repo, head, strings.Join(parts[i:], "/")); body != nil {
			return body
		}
	}
	return nil
}

func imageIn(repo *gogit.Repository, commit *object.Commit, name string) io.ReadCloser {
	if !isImageName(name) {
		return nil
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil
	}
	entry, err := tree.FindEntry(name)
	if err != nil || !entry.Mode.IsFile() {
		return nil
	}
	if size, err := repo.Storer.EncodedObjectSize(entry.Hash); err != nil || size > attachment.MaxBytes {
		return nil
	}
	file, err := tree.TreeEntryFile(entry)
	if err != nil {
		return nil
	}
	if file.Size < 1024 {
		text, err := file.Contents()
		if _, pointer := ParseLFSPointer([]byte(text)); err != nil || pointer {
			return nil
		}
	}
	body, err := file.Reader()
	if err != nil {
		return nil
	}
	return body
}
