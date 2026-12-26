package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func (s *SecretScanService) RecheckState(ctx context.Context, repoID int64) (model.SecretRecheck, error) {
	return s.scans.Recheck(ctx, repoID)
}

// RecheckProgress counts the repositories whose open alerts have been checked against the current rules.
func (s *SecretScanService) RecheckProgress(ctx context.Context) (checked, total int, err error) {
	return s.scans.RecheckProgress(ctx)
}

// recheckClaimed reports false when the claim is over: the re-check failed, or the server is shutting down.
func (s *SecretScanService) recheckClaimed(parent context.Context, c store.SecretScanClaim) bool {
	record := context.WithoutCancel(parent)
	ctx, cancel := context.WithTimeout(parent, s.cfg.BackfillTimeout)
	defer cancel()
	closed, err := s.recheckRepo(ctx, c.RepoID)
	if parent.Err() != nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		// The alerts it did not reach stay open, which is safe; trying again would only time out again.
		slog.Warn("secret re-check: timed out, leaving the other alerts open", "repo_id", c.RepoID, "closed", closed)
		err = nil
	}
	if err != nil {
		slog.Error("secret re-check failed", "repo_id", c.RepoID, "error", err)
		if err := s.scans.PostponeRecheck(record, c.RepoID, failedRecheckRetry); err != nil {
			slog.Error("secret re-check: record failure failed", "repo_id", c.RepoID, "error", err)
		}
		return false
	}
	if err := s.scans.FinishRecheck(record, c, closed); err != nil {
		slog.Error("secret re-check: record result failed", "repo_id", c.RepoID, "error", err)
		return false
	}
	return true
}

func (s *SecretScanService) recheckRepo(ctx context.Context, repoID int64) (closed int, err error) {
	alerts, err := s.alerts.Open(ctx, repoID)
	if err != nil || len(alerts) == 0 {
		return 0, err
	}
	repo, err := s.repos.GetByID(ctx, repoID)
	if err != nil {
		return 0, err
	}
	dir, err := RepoDir(s.git.ReposRoot, repo.OwnerName, repo.Name+".git")
	if err != nil {
		return 0, err
	}
	local, err := gogit.PlainOpen(dir)
	if err != nil {
		return 0, fmt.Errorf("open repo: %w", err)
	}
	return s.recheckAlerts(ctx, repoID, local.Storer, alerts)
}

func (s *SecretScanService) recheckAlerts(ctx context.Context, repoID int64, st storage.Storer, alerts []model.SecretScanAlert) (closed int, err error) {
	// Not rulesOrDefault: closing alerts by rules the repository does not have would be wrong.
	rules := secretscan.Default()
	if s.rules != nil {
		if rules, err = s.rules.For(ctx, repoID); err != nil {
			return 0, err
		}
	}
	r := &recheck{st: st, rules: rules, repoID: repoID, maxBytes: s.cfg.MaxBlobBytes, files: map[blobAt]map[string]struct{}{}}
	for _, a := range alerts {
		// Its value was a live token of this instance, whatever the rules say.
		if a.SecretType == model.SecretTypeCloudzillaToken {
			continue
		}
		locs, err := s.alerts.Locations(ctx, a.ID)
		if err != nil {
			return closed, err
		}
		still, err := r.stillFound(ctx, a.SecretHash, locs)
		if err != nil {
			return closed, err
		}
		if still {
			continue
		}
		ok, err := s.alerts.CloseByRuleChange(ctx, repoID, a.ID, len(locs))
		if err != nil {
			return closed, err
		}
		if ok {
			closed++
		}
	}
	return closed, nil
}

type recheck struct {
	st       storage.Storer
	rules    *secretscan.Ruleset
	repoID   int64
	maxBytes int
	files    map[blobAt]map[string]struct{}
}

// stillFound is also true when a location can no longer be read: nothing then shows that its secret was never one.
func (r *recheck) stillFound(ctx context.Context, hash string, locs []model.SecretScanLocation) (bool, error) {
	for _, l := range locs {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		found, ok := r.hashesIn(plumbing.NewHash(l.CommitSHA), l.FilePath)
		if !ok {
			return true, nil
		}
		if _, ok := found[hash]; ok {
			return true, nil
		}
	}
	return len(locs) == 0, nil
}

func (r *recheck) hashesIn(commit plumbing.Hash, path string) (map[string]struct{}, bool) {
	c, err := object.GetCommit(r.st, commit)
	if err != nil {
		return nil, false
	}
	f, err := c.File(path)
	if err != nil || f.Size > int64(r.maxBytes) {
		return nil, false
	}
	at := blobAt{f.Hash, path}
	if found, ok := r.files[at]; ok {
		return found, true
	}
	rd, err := f.Reader()
	if err != nil {
		return nil, false
	}
	content, err := io.ReadAll(rd)
	_ = rd.Close()
	if err != nil {
		return nil, false
	}
	found := map[string]struct{}{}
	r.rules.Each(path, content, r.maxBytes, func(f secretscan.Finding) bool {
		found[secretscan.Hash(r.repoID, f.Value)] = struct{}{}
		return true
	})
	r.files[at] = found
	return found, true
}
