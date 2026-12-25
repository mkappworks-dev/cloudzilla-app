package service

import (
	"io"
	"log/slog"
	"net/url"
	"regexp"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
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

func (r *recordImporter) openRepoFile(refAndPath, recordURL string) io.ReadCloser {
	dir, err := RepoDir(r.s.root, r.repo.OwnerName, r.repo.Name+".git")
	if err != nil {
		return nil
	}
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		slog.Warn("import: open repository for images", "job_id", r.run.job.ID, "error", err)
		return nil
	}
	parts := strings.Split(strings.TrimPrefix(refAndPath, "refs/heads/"), "/")
	if len(parts) > importMaxFileDepth {
		return nil
	}
	for i := 1; i < len(parts); i++ {
		if commit, _, err := resolveRef(repo, strings.Join(parts[:i], "/")); err == nil {
			if body := imageIn(commit, strings.Join(parts[i:], "/")); body != nil {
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
	for i := 1; i < len(parts); i++ {
		if body := imageIn(head, strings.Join(parts[i:], "/")); body != nil {
			return body
		}
	}
	return nil
}

func imageIn(commit *object.Commit, name string) io.ReadCloser {
	if !isImageName(name) {
		return nil
	}
	file, err := commit.File(name)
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
