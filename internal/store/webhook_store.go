package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type WebhookStore struct{ db *sql.DB }

func NewWebhookStore(db *sql.DB) *WebhookStore { return &WebhookStore{db: db} }

const webhookColumns = `id, repo_id, org_id, url, secret, events, active, created_at, updated_at`

func scanWebhook(sc interface{ Scan(...any) error }) (model.Webhook, error) {
	var wh model.Webhook
	var repoID, orgID sql.NullInt64
	if err := sc.Scan(&wh.ID, &repoID, &orgID, &wh.URL, &wh.Secret, &wh.Events, &wh.Active, &wh.CreatedAt, &wh.UpdatedAt); err != nil {
		return wh, err
	}
	wh.RepoID, wh.OrgID = repoID.Int64, orgID.Int64
	return wh, nil
}

func (s *WebhookStore) list(ctx context.Context, what, where string, arg int64) ([]model.Webhook, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+webhookColumns+` FROM webhooks WHERE `+where+` ORDER BY created_at DESC`, arg)
	if err != nil {
		return nil, fmt.Errorf("webhook list %s: %w", what, err)
	}
	defer rows.Close()
	var hooks []model.Webhook
	for rows.Next() {
		wh, err := scanWebhook(rows)
		if err != nil {
			return nil, err
		}
		hooks = append(hooks, wh)
	}
	return hooks, rows.Err()
}

func (s *WebhookStore) Create(ctx context.Context, wh *model.Webhook) error {
	var repoID, orgID sql.NullInt64
	if wh.RepoID != 0 {
		repoID = sql.NullInt64{Int64: wh.RepoID, Valid: true}
	}
	if wh.OrgID != 0 {
		orgID = sql.NullInt64{Int64: wh.OrgID, Valid: true}
	}
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO webhooks (repo_id, org_id, url, secret, events, active) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		repoID, orgID, wh.URL, wh.Secret, wh.Events, wh.Active,
	).Scan(&wh.ID)
	if err != nil {
		return fmt.Errorf("webhook create: %w", err)
	}
	return nil
}

func (s *WebhookStore) ListByRepo(ctx context.Context, repoID int64) ([]model.Webhook, error) {
	return s.list(ctx, "by repo", "repo_id = $1", repoID)
}

func (s *WebhookStore) ListByOrg(ctx context.Context, orgID int64) ([]model.Webhook, error) {
	return s.list(ctx, "by org", "org_id = $1", orgID)
}

// Includes the hooks of the organization that owns the repository now, so a transfer changes which hooks fire without
// moving any rows.
func (s *WebhookStore) ListForRepoEvents(ctx context.Context, repoID int64) ([]model.Webhook, error) {
	return s.list(ctx, "for repo events",
		"repo_id = $1 OR org_id = (SELECT org_id FROM repositories WHERE id = $1)", repoID)
}

func (s *WebhookStore) CountByOrg(ctx context.Context, orgID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM webhooks WHERE org_id = $1`, orgID).Scan(&n)
	return n, err
}

func (s *WebhookStore) GetByID(ctx context.Context, id int64) (*model.Webhook, error) {
	wh, err := scanWebhook(s.db.QueryRowContext(ctx, `SELECT `+webhookColumns+` FROM webhooks WHERE id = $1`, id))
	if err != nil {
		return nil, fmt.Errorf("webhook get by id: %w", err)
	}
	return &wh, nil
}

func (s *WebhookStore) Delete(ctx context.Context, id, repoID int64) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM webhooks WHERE id = $1 AND repo_id = $2`,
		id, repoID,
	)
	return err
}

func (s *WebhookStore) DeleteForOrg(ctx context.Context, id, orgID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM webhooks WHERE id = $1 AND org_id = $2`, id, orgID)
	return err
}

func (s *WebhookStore) Update(ctx context.Context, wh *model.Webhook) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE webhooks SET url=$1, secret=$2, events=$3, active=$4, updated_at=NOW() WHERE id=$5`,
		wh.URL, wh.Secret, wh.Events, wh.Active, wh.ID,
	)
	return err
}

// LogDelivery drops a delivery about an item deleted since, and leaves d.ID at 0.
func (s *WebhookStore) LogDelivery(ctx context.Context, d *model.WebhookDelivery) error {
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO webhook_deliveries (webhook_id, event, payload, response_code, response_body, error, subject_repo_id, subject_kind, subject_number, queued_at)
		 SELECT $1::bigint, $2, $3, $4::int, $5, $6, $7::bigint, $8::text, $9::bigint, $10::timestamptz
		 WHERE $8::text IS NULL OR `+subjectLives+` RETURNING id`,
		append(append([]any{d.WebhookID, d.Event, d.Payload, d.ResponseCode, d.ResponseBody, d.Error}, subjectArgs(d.Subject)...),
			sql.NullTime{Time: d.QueuedAt, Valid: !d.QueuedAt.IsZero()})...,
	).Scan(&d.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("webhook log delivery: %w", err)
	}
	return nil
}

var subjectLives = `(` + notDeleted("$7::bigint", "$8::text", "$9::bigint") + `
	AND ($8::text <> '` + model.WebhookSubjectRun + `' OR EXISTS (SELECT 1 FROM workflow_runs WHERE id = $9::bigint FOR KEY SHARE)))`

func subjectArgs(s model.WebhookSubject) []any {
	if s.Kind == "" {
		return []any{nil, nil, nil}
	}
	return []any{s.RepoID, s.Kind, s.Number}
}

// SubjectLives reports whether a waiting delivery may still be sent.
func (s *WebhookStore) SubjectLives(ctx context.Context, subject model.WebhookSubject) (bool, error) {
	if subject.Kind == "" {
		return true, nil
	}
	var lives bool
	err := s.db.QueryRowContext(ctx,
		`SELECT NOT EXISTS (SELECT 1 FROM deleted_conversations WHERE repo_id = $1 AND kind = $2 AND number = $3)
		    AND ($2 <> '`+model.WebhookSubjectRun+`' OR EXISTS (SELECT 1 FROM workflow_runs WHERE id = $3))`,
		subject.RepoID, subject.Kind, subject.Number).Scan(&lives)
	if err != nil {
		return false, fmt.Errorf("webhook subject lives: %w", err)
	}
	return lives, nil
}

func (s *WebhookStore) ListDeliveries(ctx context.Context, webhookID int64) ([]model.WebhookDelivery, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, webhook_id, event, payload, response_code, response_body, error, delivered_at
		 FROM webhook_deliveries WHERE webhook_id = $1 ORDER BY delivered_at DESC LIMIT 50`,
		webhookID,
	)
	if err != nil {
		return nil, fmt.Errorf("webhook list deliveries: %w", err)
	}
	defer rows.Close()
	var deliveries []model.WebhookDelivery
	for rows.Next() {
		var d model.WebhookDelivery
		if err := rows.Scan(&d.ID, &d.WebhookID, &d.Event, &d.Payload, &d.ResponseCode, &d.ResponseBody, &d.Error, &d.DeliveredAt); err != nil {
			return nil, err
		}
		deliveries = append(deliveries, d)
	}
	return deliveries, rows.Err()
}

func (s *WebhookStore) ListPendingRetry(ctx context.Context) ([]model.WebhookDelivery, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, webhook_id, event, payload, response_code, response_body, error, delivered_at, attempt_count, next_retry_at, COALESCE(queued_at, delivered_at)
		 FROM webhook_deliveries
		 WHERE next_retry_at IS NOT NULL AND next_retry_at <= NOW() AND attempt_count < 5
		 ORDER BY next_retry_at ASC
		 LIMIT 100`,
	)
	if err != nil {
		return nil, fmt.Errorf("webhook list pending retry: %w", err)
	}
	defer rows.Close()
	var deliveries []model.WebhookDelivery
	for rows.Next() {
		var d model.WebhookDelivery
		var nextRetryAt sql.NullTime
		if err := rows.Scan(
			&d.ID, &d.WebhookID, &d.Event, &d.Payload,
			&d.ResponseCode, &d.ResponseBody, &d.Error, &d.DeliveredAt,
			&d.AttemptCount, &nextRetryAt, &d.QueuedAt,
		); err != nil {
			return nil, err
		}
		if nextRetryAt.Valid {
			d.NextRetryAt = &nextRetryAt.Time
		}
		deliveries = append(deliveries, d)
	}
	return deliveries, rows.Err()
}

func (s *WebhookStore) UpdateDeliveryRetry(ctx context.Context, deliveryID int64, nextRetryAt *time.Time, attemptCount int, responseCode int, errMsg string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE webhook_deliveries
		 SET attempt_count=$1, next_retry_at=$2, response_code=$3, error=$4
		 WHERE id=$5`,
		attemptCount, nextRetryAt, responseCode, errMsg, deliveryID,
	)
	return err
}

func (s *WebhookStore) UpdateWebhookEvents(ctx context.Context, webhookID, repoID int64, events string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE webhooks SET events=$1, updated_at=NOW() WHERE id=$2 AND repo_id=$3`,
		events, webhookID, repoID,
	)
	return err
}

func (s *WebhookStore) UpdateWebhookEventsForOrg(ctx context.Context, webhookID, orgID int64, events string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE webhooks SET events=$1, updated_at=NOW() WHERE id=$2 AND org_id=$3`,
		events, webhookID, orgID,
	)
	return err
}

func (s *WebhookStore) ListDeliveriesWithRetry(ctx context.Context, webhookID int64) ([]model.WebhookDelivery, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, webhook_id, event, payload, response_code, response_body, error, delivered_at, attempt_count, next_retry_at
		 FROM webhook_deliveries WHERE webhook_id = $1 ORDER BY delivered_at DESC LIMIT 50`,
		webhookID,
	)
	if err != nil {
		return nil, fmt.Errorf("webhook list deliveries: %w", err)
	}
	defer rows.Close()
	var deliveries []model.WebhookDelivery
	for rows.Next() {
		var d model.WebhookDelivery
		var nextRetryAt sql.NullTime
		if err := rows.Scan(
			&d.ID, &d.WebhookID, &d.Event, &d.Payload,
			&d.ResponseCode, &d.ResponseBody, &d.Error, &d.DeliveredAt,
			&d.AttemptCount, &nextRetryAt,
		); err != nil {
			return nil, err
		}
		if nextRetryAt.Valid {
			d.NextRetryAt = &nextRetryAt.Time
		}
		deliveries = append(deliveries, d)
	}
	return deliveries, rows.Err()
}

func (s *WebhookStore) GetDeliveryByID(ctx context.Context, id int64) (*model.WebhookDelivery, error) {
	d := &model.WebhookDelivery{}
	var nextRetryAt sql.NullTime
	err := s.db.QueryRowContext(ctx,
		`SELECT id, webhook_id, event, payload, response_code, response_body, error, delivered_at, attempt_count, next_retry_at, COALESCE(queued_at, delivered_at)
		 FROM webhook_deliveries WHERE id = $1`,
		id,
	).Scan(
		&d.ID, &d.WebhookID, &d.Event, &d.Payload,
		&d.ResponseCode, &d.ResponseBody, &d.Error, &d.DeliveredAt,
		&d.AttemptCount, &nextRetryAt, &d.QueuedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("webhook delivery get: %w", err)
	}
	if nextRetryAt.Valid {
		d.NextRetryAt = &nextRetryAt.Time
	}
	return d, nil
}

func (s *WebhookStore) DeleteDeliveriesBefore(ctx context.Context, cutoff time.Time, limit int) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM webhook_deliveries WHERE id IN (
			SELECT id FROM webhook_deliveries
			 WHERE delivered_at < $1 AND NOT (next_retry_at IS NOT NULL AND attempt_count < 5)
			 LIMIT $2)`, cutoff, limit)
	if err != nil {
		return 0, fmt.Errorf("delete old webhook deliveries: %w", err)
	}
	return res.RowsAffected()
}

func (s *WebhookStore) PullIsPrivate(ctx context.Context, pullID int64) (bool, error) {
	var private bool
	err := s.db.QueryRowContext(ctx, `SELECT head_list_id IS NOT NULL OR base_list_id IS NOT NULL FROM pull_requests WHERE id = $1`, pullID).Scan(&private)
	if err != nil {
		return false, fmt.Errorf("pull is private: %w", err)
	}
	return private, nil
}

// RunIsPrivate returns sql.ErrNoRows for a Run that is gone.
func (s *WebhookStore) RunIsPrivate(ctx context.Context, runID int64) (bool, error) {
	var private bool
	err := s.db.QueryRowContext(ctx,
		`SELECT r.list_id IS NOT NULL OR EXISTS (SELECT 1 FROM pull_requests p WHERE p.id = r.pull_request_id
		            AND (p.head_list_id IS NOT NULL OR p.base_list_id IS NOT NULL))
		 FROM workflow_runs r WHERE r.id = $1`, runID).Scan(&private)
	if err != nil {
		return false, fmt.Errorf("run is private: %w", err)
	}
	return private, nil
}

// BranchPrivateSince reports whether the branch is private, or was at some time after since.
func (s *WebhookStore) BranchPrivateSince(ctx context.Context, repoID int64, branch string, since time.Time) (bool, error) {
	var private bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM private_branches WHERE repo_id = $1 AND name = $2 AND (deleted_at IS NULL OR deleted_at > $3))`,
		repoID, branch, since).Scan(&private)
	if err != nil {
		return false, fmt.Errorf("branch private since: %w", err)
	}
	return private, nil
}

func (s *WebhookStore) WasDeletedVisible(ctx context.Context, repoID int64, kind string, number int) (bool, error) {
	var visible bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM deleted_conversations WHERE repo_id = $1 AND kind = $2 AND number = $3 AND NOT was_hidden)`,
		repoID, kind, number).Scan(&visible)
	if err != nil {
		return false, fmt.Errorf("was deleted visible: %w", err)
	}
	return visible, nil
}

// An issue that no longer exists is not public.
func (s *WebhookStore) IssueIsPublic(ctx context.Context, issueID int64) (bool, error) {
	var public bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM issues WHERE id = $1 AND visibility = 'public')`, issueID).Scan(&public)
	if err != nil {
		return false, fmt.Errorf("issue is public: %w", err)
	}
	return public, nil
}
