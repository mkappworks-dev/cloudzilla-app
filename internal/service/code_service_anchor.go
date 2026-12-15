package service

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// maxAnchorBlobBytes bounds a file re-anchoring will read; a thread on a bigger one goes Outdated rather than costing
// a diff on every Files tab load.
const maxAnchorBlobBytes = 2 << 20

// PullAnchorBlob returns the blob of path that line numbers on side refer to: the head's for "right", the merge
// base's for "left". It is empty when the file isn't on that side.
func (s *CodeService) PullAnchorBlob(ctx context.Context, owner, repoName string, pr *model.PullRequest, path, side string) (string, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return "", err
	}
	head, _, err := resolveRef(repo, pr.HeadRef())
	if err != nil {
		return "", err
	}
	from := head
	if side == "left" {
		base, _, err := resolveRef(repo, pr.BaseBranch)
		if err != nil {
			return "", err
		}
		if from, err = pullBaseCommit(repo, base, head); err != nil {
			return "", err
		}
	}
	f, err := from.File(path)
	if errors.Is(err, object.ErrFileNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return f.Hash.String(), nil
}

// BlobText reads a blob as text for re-anchoring.
func (s *CodeService) BlobText(ctx context.Context, owner, repoName, sha string) (string, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return "", err
	}
	blob, err := repo.BlobObject(plumbing.NewHash(sha))
	if err != nil {
		return "", err
	}
	if blob.Size > maxAnchorBlobBytes {
		return "", fmt.Errorf("blob %s is too large to re-anchor", sha)
	}
	r, err := blob.Reader()
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	data, err := io.ReadAll(r)
	return string(data), err
}
