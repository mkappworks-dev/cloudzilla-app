package service

import (
	"context"
	"errors"
	"log/slog"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// ReleaseSecrets shows every writer the alerts whose commits everybody sees now.
func (s *RefAccessService) ReleaseSecrets(ctx context.Context, repo *model.Repository) {
	if s == nil {
		return
	}
	// Every scanned push comes here, and waiting for the lock holds up all that share it.
	if strict, err := s.lists.Strict(ctx, repo.ID); err == nil && !strict {
		return
	}
	_ = s.whileRefsStay(repo.ID, func() error {
		s.releaseSecrets(ctx, repo)
		return nil
	})
}

// releaseSecrets is ReleaseSecrets for a caller inside whileRefsStay. A failure leaves alerts hidden, and the next push
// tries again.
func (s *RefAccessService) releaseSecrets(ctx context.Context, repo *model.Repository) {
	if s == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	if err := s.tryReleaseSecrets(ctx, repo); err != nil {
		slog.Error("private branch: published secret alerts stay hidden", "repo_id", repo.ID, "error", err)
	}
}

func (s *RefAccessService) tryReleaseSecrets(ctx context.Context, repo *model.Repository) error {
	commits, err := s.lists.SecretCommits(ctx, repo.ID)
	if err != nil || len(commits) == 0 {
		return err
	}
	public, err := s.PublicView(ctx, repo)
	if err != nil {
		return err
	}
	git, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		return err
	}
	sees := public.commitCheck(ctx, git)
	var shown []string
	for _, sha := range commits {
		ok, err := sees(plumbing.NewHash(sha))
		if err != nil {
			return err
		}
		if ok {
			shown = append(shown, sha)
		}
	}
	if len(shown) == 0 {
		return nil
	}
	return s.lists.ReleaseSecrets(ctx, repo.ID, shown)
}

// heldOnlyBy returns the commits of the named branches that no visible ref outside them holds.
func (s *RefAccessService) heldOnlyBy(ctx context.Context, repo *model.Repository, names []string, live map[string]int64) ([]string, error) {
	git, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		return nil, err
	}
	hidden := make(map[string]bool, len(names)+len(live))
	for name := range live {
		hidden[name] = true
	}
	var tips []plumbing.Hash
	for _, name := range names {
		hidden[name] = true
		ref, err := git.Reference(plumbing.NewBranchReferenceName(name), true)
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		tips = append(tips, ref.Hash())
	}
	rest := RefView{repo: repo, limits: &refLimits{svc: s, hidden: hidden}}
	added, err := gittransport.AddedByTip(refViewStorer{git.Storer, ctx, rest}, tips)
	if err != nil {
		return nil, err
	}
	seen := map[plumbing.Hash]bool{}
	var out []string
	for _, tip := range tips {
		for h := range added[tip] {
			if !seen[h] {
				seen[h] = true
				out = append(out, h.String())
			}
		}
	}
	return out, nil
}

// countCommits adds what the commands put on visible branches to the commit statistics.
func (s *RefAccessService) countCommits(repo *model.Repository, git *gogit.Repository, commands []*packp.Command) {
	if len(commands) == 0 {
		return
	}
	concurrency.Go("private_branch.count_commits", func() {
		ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
		defer cancel()
		if _, err := s.repos.countPushed(ctx, repo, git, commands); err != nil {
			slog.Error("private branch: published commits aren't counted", "repo_id", repo.ID, "error", err)
		}
	})
}
