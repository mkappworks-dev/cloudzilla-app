package service

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// Small batches keep each delete's row locks short on a table the app writes to.
const retentionBatch = 5000

// RetentionService deletes webhook deliveries and read notifications older than their configured retention.
// audit_log is never swept: it is the record of who did what.
type RetentionService struct {
	webhooks *store.WebhookStore
	notifs   *store.NotificationStore
	cfg      config.RetentionConfig
}

func NewRetentionService(webhooks *store.WebhookStore, notifs *store.NotificationStore, cfg config.RetentionConfig) *RetentionService {
	return &RetentionService{webhooks: webhooks, notifs: notifs, cfg: cfg}
}

func (s *RetentionService) Run(ctx context.Context) {
	concurrency.Every(ctx, 10*time.Minute, 24*time.Hour, func(ctx context.Context) {
		if err := s.Sweep(ctx); err != nil {
			slog.Error("retention sweep failed", "error", err)
		}
	})
}

func (s *RetentionService) Sweep(ctx context.Context) error {
	now := time.Now()
	return errors.Join(
		s.sweep(ctx, "webhook_deliveries", s.cfg.WebhookDeliveries, now, s.webhooks.DeleteDeliveriesBefore),
		s.sweep(ctx, "read_notifications", s.cfg.ReadNotifications, now, s.notifs.DeleteReadBefore),
	)
}

func (s *RetentionService) sweep(ctx context.Context, what string, keep time.Duration, now time.Time,
	del func(context.Context, time.Time, int) (int64, error)) error {
	if keep <= 0 {
		return nil
	}
	cutoff := now.Add(-keep)
	var total int64
	for {
		n, err := del(ctx, cutoff, retentionBatch)
		total += n
		if err != nil {
			return err
		}
		if n < retentionBatch {
			break
		}
	}
	if total > 0 {
		slog.Info("retention sweep deleted rows", "table", what, "rows", total)
	}
	return nil
}
