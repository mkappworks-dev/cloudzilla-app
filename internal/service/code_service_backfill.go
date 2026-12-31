package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

type WalkedCommit struct {
	SHA         string
	AuthorEmail string
	When        time.Time
	Additions   int
	Deletions   int
}

// Walks every branch v sees, not just the default, so stats match what post-receive ingests for pushes to any branch.
func (s *CodeService) WalkAllRefCommits(ctx context.Context, v RefView) ([]WalkedCommit, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	branches, err := repo.Branches()
	if err != nil {
		return nil, err
	}
	seen := make(map[plumbing.Hash]struct{})
	var out []WalkedCommit
	err = branches.ForEach(func(ref *plumbing.Reference) error {
		iter, err := repo.Log(&gogit.LogOptions{From: ref.Hash()})
		if err != nil {
			return err
		}
		defer iter.Close()
		return iter.ForEach(func(c *object.Commit) error {
			if _, dup := seen[c.Hash]; dup {
				return nil
			}
			seen[c.Hash] = struct{}{}
			patch, err := firstParentPatch(ctx, repo, c)
			if errors.Is(err, ErrTreeTooLarge) {
				slog.Warn("stats: commit too large to count its lines", "owner", v.owner(), "repo", v.name(), "sha", c.Hash)
				patch, err = &object.Patch{}, nil
			}
			if err != nil {
				return err
			}
			add, del := 0, 0
			for _, fs := range patch.Stats() {
				add += fs.Addition
				del += fs.Deletion
			}
			out = append(out, WalkedCommit{
				SHA:         c.Hash.String(),
				AuthorEmail: c.Author.Email,
				When:        c.Author.When,
				Additions:   add,
				Deletions:   del,
			})
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
