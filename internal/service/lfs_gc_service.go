package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	lfsSweepInterval = time.Hour
	lfsSweepBatch    = 500
)

// LFSGCService is the hourly sweep that deletes LFS objects no repository links.
type LFSGCService struct {
	lfs     *store.LFSStore
	cfg     config.LFSConfig
	backend storage.Backend
	now     func() time.Time
}

func NewLFSGCService(lfs *store.LFSStore, cfg config.LFSConfig) *LFSGCService {
	return &LFSGCService{lfs: lfs, cfg: cfg, now: time.Now}
}

// WithBackend must be called before the first sweep.
func (s *LFSGCService) WithBackend(b storage.Backend) *LFSGCService {
	s.backend = b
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
