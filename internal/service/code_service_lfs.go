package service

import (
	"context"
	"fmt"
	"io"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/revlist"
)

// LFSPointers returns the objects named by pointer files that head reaches and branch does not.
func (s *CodeService) LFSPointers(ctx context.Context, owner, repoName, branch string, head plumbing.Hash) ([]LFSObject, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return nil, err
	}
	var have []plumbing.Hash
	if ref, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true); err == nil {
		have = append(have, ref.Hash())
	}
	hashes, err := revlist.Objects(repo.Storer, []plumbing.Hash{head}, have)
	if err != nil {
		return nil, fmt.Errorf("list new objects: %w", err)
	}
	return pointersAmong(repo, hashes)
}

// pointersAmong reads the pointer files among the objects hashes names.
func pointersAmong(repo *gogit.Repository, hashes []plumbing.Hash) ([]LFSObject, error) {
	var out []LFSObject
	for _, h := range hashes {
		size, err := repo.Storer.EncodedObjectSize(h)
		if err != nil || size >= LFSPointerMaxBytes {
			continue
		}
		blob, err := repo.BlobObject(h)
		if err != nil {
			continue // a tree or commit of that size
		}
		r, err := blob.Reader()
		if err != nil {
			return nil, fmt.Errorf("read blob %s: %w", h, err)
		}
		data, err := io.ReadAll(r)
		_ = r.Close()
		if err != nil {
			return nil, fmt.Errorf("read blob %s: %w", h, err)
		}
		if obj, ok := ParseLFSPointer(data); ok {
			out = append(out, obj)
		}
	}
	return out, nil
}
