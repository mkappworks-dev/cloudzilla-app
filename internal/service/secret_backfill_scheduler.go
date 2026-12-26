package service

import (
	"context"
	"log/slog"
	"time"
)

const (
	backfillPollInterval = 30 * time.Second
	// The lease outlives the scan's own timeout by enough to record its result.
	backfillLeaseSlack = time.Minute
	failedScanRetry    = time.Hour
	failedRecheckRetry = 5 * time.Minute
	blockedAlertTTL    = 7 * 24 * time.Hour
)

func (s *SecretScanService) RunBackfill(ctx context.Context) {
	ticker := time.NewTicker(backfillPollInterval)
	defer ticker.Stop()
	for {
		s.sweepBlocked(ctx)
		s.drain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

func (s *SecretScanService) drain(ctx context.Context) {
	for ctx.Err() == nil {
		// A claim can cover a re-check and a scan, each with the timeout.
		claim, ok, err := s.scans.Claim(ctx, 2*s.cfg.BackfillTimeout+backfillLeaseSlack)
		if err != nil {
			slog.Error("secret scan: claim failed", "error", err)
			return
		}
		if !ok {
			return
		}
		s.runClaim(ctx, claim)
	}
}

func (s *SecretScanService) sweepBlocked(ctx context.Context) {
	n, err := s.alerts.SweepBlocked(ctx, time.Now().Add(-blockedAlertTTL))
	if err != nil {
		slog.Error("secret scan: sweep blocked alerts failed", "error", err)
		return
	}
	if n > 0 {
		slog.Info("secret scan: swept blocked alerts", "count", n)
	}
}
