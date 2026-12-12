package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/revlist"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	lfsSweepInterval = time.Hour
	lfsSweepBatch    = 500
	// Pruning walks every repository's whole history, so it runs less often than the sweep.
	lfsPruneInterval = 24 * time.Hour
)

// LFSGCService is the hourly sweep that deletes LFS objects no repository links.
type LFSGCService struct {
	lfs     *store.LFSStore
	cfg     config.LFSConfig
	backend storage.Backend
	now     func() time.Time

	repos     *store.RepoStore
	reposRoot string
	lastPrune time.Time
}

func NewLFSGCService(lfs *store.LFSStore, cfg config.LFSConfig) *LFSGCService {
	return &LFSGCService{lfs: lfs, cfg: cfg, now: time.Now}
}

// WithBackend must be called before the first sweep.
func (s *LFSGCService) WithBackend(b storage.Backend) *LFSGCService {
	s.backend = b
	return s
}

// WithRepos lets Prune read each repository's refs from under reposRoot.
func (s *LFSGCService) WithRepos(repos *store.RepoStore, reposRoot string) *LFSGCService {
	s.repos, s.reposRoot = repos, reposRoot
	return s
}

func (s *LFSGCService) WithClock(now func() time.Time) *LFSGCService {
	s.now = now
	return s
}

// Run sweeps every hour until ctx ends.
func (s *LFSGCService) Run(ctx context.Context) {
	ticker := time.NewTicker(lfsSweepInterval)
	defer ticker.Stop()
	for {
		if s.cfg.PruneUnreferenced && s.now().Sub(s.lastPrune) >= lfsPruneInterval {
			s.lastPrune = s.now()
			if _, err := s.Prune(ctx, "", false); err != nil {
				slog.Error("lfs prune failed", "error", err)
			}
		}
		if err := s.Sweep(ctx); err != nil {
			slog.Error("lfs sweep failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Sweep stamps newly unlinked objects and deletes those stamped more than the grace ago.
func (s *LFSGCService) Sweep(ctx context.Context) error {
	now := s.now()
	for {
		n, err := s.lfs.MarkUnlinked(ctx, now, lfsSweepBatch)
		if err != nil {
			return err
		}
		if n < lfsSweepBatch {
			break
		}
	}
	cutoff, after := now.Add(-s.cfg.GCGrace), ""
	for {
		batch, err := s.lfs.UnlinkedAfter(ctx, cutoff, after, lfsSweepBatch)
		if err != nil {
			return err
		}
		for _, oid := range batch {
			if _, err := s.lfs.Reap(ctx, oid, cutoff, func(ctx context.Context) error { return s.deleteObject(ctx, oid) }); err != nil {
				slog.Warn("lfs sweep: reap failed; retrying next run", "oid", oid, "error", err)
			}
		}
		if len(batch) < lfsSweepBatch {
			return nil
		}
		after = batch[len(batch)-1]
	}
}

func (s *LFSGCService) deleteObject(ctx context.Context, oid string) error {
	if s.backend == nil {
		return ErrStorageUnconfigured
	}
	if err := s.backend.Delete(context.WithoutCancel(ctx), lfsKey(oid)); err != nil {
		return fmt.Errorf("delete lfs object: %w", err)
	}
	return nil
}

// LFSPruneResult is what Prune unlinked from one repository, or would have.
type LFSPruneResult struct {
	Repo   string
	Linked int
	OIDs   []string
	Err    error
}

// Prune unlinks, from the repository named owner/name or from every one when only is empty, the objects it linked
// before the grace period that no ref's history points to. The sweep then deletes what nothing links. A repository
// whose history can't be read is left alone. The walk covers all history of all refs, so run it off the request path.
func (s *LFSGCService) Prune(ctx context.Context, only string, dryRun bool) ([]LFSPruneResult, error) {
	if s.repos == nil {
		return nil, fmt.Errorf("lfs prune: repositories not configured")
	}
	var repos []model.Repository
	if only != "" {
		owner, name, ok := strings.Cut(only, "/")
		if !ok || owner == "" || name == "" {
			return nil, fmt.Errorf("repository must be owner/name, got %q", only)
		}
		r, err := s.repos.GetByOwnerName(ctx, owner, name)
		if err != nil {
			return nil, err
		}
		repos = []model.Repository{*r}
	} else {
		var err error
		if repos, err = s.repos.ListAll(ctx); err != nil {
			return nil, err
		}
	}
	var out []LFSPruneResult
	for _, r := range repos {
		res := LFSPruneResult{Repo: r.OwnerName + "/" + r.Name}
		res.Linked, res.OIDs, res.Err = s.pruneRepo(ctx, r, dryRun)
		if res.Err != nil {
			slog.Warn("lfs prune: repository skipped", "repo", res.Repo, "error", res.Err)
		}
		if res.Err != nil || len(res.OIDs) > 0 || only != "" {
			out = append(out, res)
		}
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
	}
	return out, nil
}

func (s *LFSGCService) pruneRepo(ctx context.Context, r model.Repository, dryRun bool) (linked int, unreferenced []string, err error) {
	cutoff := s.now().Add(-s.cfg.GCGrace)
	old, err := s.lfs.LinkedBefore(ctx, r.ID, cutoff)
	if err != nil || len(old) == 0 {
		return 0, nil, err
	}
	dir, err := RepoDir(s.reposRoot, r.OwnerName, r.Name+".git")
	if err != nil {
		return 0, nil, err
	}
	referenced, err := referencedLFSOIDs(dir)
	if err != nil {
		return 0, nil, err
	}
	for _, oid := range old {
		if !referenced[oid] {
			unreferenced = append(unreferenced, oid)
		}
	}
	if dryRun || len(unreferenced) == 0 {
		return len(old), unreferenced, nil
	}
	return len(old), unreferenced, s.lfs.Unlink(ctx, r.ID, unreferenced, cutoff)
}

// referencedLFSOIDs is the oids of every pointer in the history of any ref of the repository at gitDir.
func referencedLFSOIDs(gitDir string) (map[string]bool, error) {
	repo, err := gogit.PlainOpen(gitDir)
	if err != nil {
		return nil, err
	}
	refs, err := repo.References()
	if err != nil {
		return nil, err
	}
	var tips []plumbing.Hash
	if err := refs.ForEach(func(r *plumbing.Reference) error {
		if r.Type() == plumbing.HashReference {
			tips = append(tips, r.Hash())
		}
		return nil
	}); err != nil {
		return nil, err
	}
	out := make(map[string]bool)
	if len(tips) == 0 {
		return out, nil
	}
	hashes, err := revlist.Objects(repo.Storer, tips, nil)
	if err != nil {
		return nil, err
	}
	pointers, err := pointersAmong(repo, hashes)
	if err != nil {
		return nil, err
	}
	for _, p := range pointers {
		out[p.OID] = true
	}
	return out, nil
}
