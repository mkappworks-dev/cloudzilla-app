package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// Run claims due push mirrors and syncs them, at most mirror.max_concurrent at
// a time on this instance, until ctx ends. Syncs still running then are Shutdown's to stop.
func (s *PushMirrorService) Run(ctx context.Context) {
	ticker := time.NewTicker(mirrorPollInterval)
	defer ticker.Stop()
	slots := make(chan struct{}, max(s.cfg.MaxConcurrent, 1))
	for {
		s.claimAndSync(ctx, slots)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

// Wake makes Run look for due mirrors now rather than at its next poll.
func (s *PushMirrorService) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *PushMirrorService) claimAndSync(ctx context.Context, slots chan struct{}) {
	free := cap(slots) - len(slots)
	if free == 0 || ctx.Err() != nil {
		return
	}
	claimed, err := s.mirrors.ClaimDue(ctx, free, s.cfg.Timeout+mirrorLeaseSlack)
	if err != nil {
		slog.Error("push mirror: claim due mirrors failed", "error", err)
		return
	}
	for _, m := range claimed {
		slots <- struct{}{}
		s.inflight.Add(1)
		concurrency.Go("push_mirror.sync", func() {
			defer s.inflight.Done()
			defer func() {
				<-slots
				s.Wake() // a freed slot may take a mirror that was due but didn't fit
			}()
			s.syncAndRecord(m)
		})
	}
}

// Shutdown stops the syncs in flight and hands their mirrors back, due, without
// counting a failure. It returns when they are done or ctx ends.
func (s *PushMirrorService) Shutdown(ctx context.Context) {
	s.stopping.Store(true)
	s.stop()
	done := make(chan struct{})
	go func() {
		s.inflight.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		slog.Warn("push mirror: shutdown left syncs running; their leases expire on their own")
	}
}

func (s *PushMirrorService) syncAndRecord(m model.PushMirror) {
	ctx, cancel := context.WithTimeout(s.stopCtx, s.cfg.Timeout)
	defer cancel()
	note, err := s.Sync(ctx, &m)
	record := context.Background()
	switch {
	case err != nil && s.stopping.Load():
		if err := s.mirrors.ReleaseLease(record, m.ID); err != nil {
			slog.Error("push mirror: release lease at shutdown failed", "push_mirror_id", m.ID, "error", err)
		}
	case err == nil:
		if err := s.mirrors.RecordSuccess(record, m.ID, note); err != nil {
			slog.Error("push mirror: record success failed", "push_mirror_id", m.ID, "error", err)
		}
	default:
		msg := "The push failed."
		var syncErr *MirrorSyncError
		if errors.As(err, &syncErr) {
			msg = syncErr.Msg
		} else {
			slog.Error("push mirror sync failed", "push_mirror_id", m.ID, "repo_id", m.RepoID, "error", err)
		}
		if _, err := s.mirrors.RecordFailure(record, m.ID, msg); err != nil {
			slog.Error("push mirror: record failure failed", "push_mirror_id", m.ID, "error", err)
		}
	}
}
