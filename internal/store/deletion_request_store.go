package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const deletionRequestCols = `q.repo_id, q.kind, q.number, q.requested_by, u.username, q.reason, q.state, q.answer, q.created_at`

func scanDeletionRequest(row interface{ Scan(...any) error }, more ...any) (*model.DeletionRequest, error) {
	q := &model.DeletionRequest{}
	err := row.Scan(append([]any{&q.RepoID, &q.Kind, &q.Number, &q.RequestedBy, &q.RequesterName, &q.Reason, &q.State, &q.Answer, &q.CreatedAt}, more...)...)
	if err != nil {
		return nil, fmt.Errorf("deletion request: %w", err)
	}
	return q, nil
}

// Request returns nil for an item nobody asked about.
func (s *DeletionStore) Request(ctx context.Context, repoID int64, kind string, number int) (*model.DeletionRequest, error) {
	q, err := scanDeletionRequest(s.db.QueryRowContext(ctx,
		`SELECT `+deletionRequestCols+` FROM deletion_requests q JOIN users u ON u.id = q.requested_by
		 WHERE q.repo_id = $1 AND q.kind = $2 AND q.number = $3`, repoID, kind, number))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return q, err
}

// AddRequest reports false for an item that was asked about before, or was deleted meanwhile.
func (s *DeletionStore) AddRequest(ctx context.Context, q *model.DeletionRequest) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO deletion_requests (repo_id, kind, number, requested_by, reason)
		 SELECT $1::bigint, $2::text, $3::int, $4::bigint, $5 WHERE `+notDeleted("$1::bigint", "$2::text", "$3::int", "$4::bigint")+`
		 ON CONFLICT DO NOTHING`, q.RepoID, q.Kind, q.Number, q.RequestedBy, q.Reason)
	if err != nil {
		return false, fmt.Errorf("deletion request add: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *DeletionStore) WithdrawRequest(ctx context.Context, repoID int64, kind string, number int, userID int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM deletion_requests WHERE repo_id = $1 AND kind = $2 AND number = $3 AND requested_by = $4 AND state = 'waiting'`,
		repoID, kind, number, userID)
	if err != nil {
		return false, fmt.Errorf("deletion request withdraw: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DeclineRequest returns who asked, or sql.ErrNoRows when no request waits.
func (s *DeletionStore) DeclineRequest(ctx context.Context, repoID int64, kind string, number int, by int64, answer string) (int64, error) {
	var asked int64
	err := s.db.QueryRowContext(ctx,
		`UPDATE deletion_requests SET state = 'declined', decided_by = $4, decided_at = NOW(), answer = $5
		 WHERE repo_id = $1 AND kind = $2 AND number = $3 AND state = 'waiting' RETURNING requested_by`,
		repoID, kind, number, by, answer).Scan(&asked)
	if err != nil {
		return 0, fmt.Errorf("deletion request decline: %w", err)
	}
	return asked, nil
}

// WaitingRequests returns the oldest requests up to limit, and how many there are in all.
func (s *DeletionStore) WaitingRequests(ctx context.Context, repoID int64, limit int) ([]model.DeletionRequest, int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+deletionRequestCols+`, COALESCE(i.title, p.title, d.title, ''), COUNT(*) OVER ()
		 FROM deletion_requests q JOIN users u ON u.id = q.requested_by
		 LEFT JOIN issues i ON q.kind = 'issue' AND i.repo_id = q.repo_id AND i.number = q.number
		 LEFT JOIN pull_requests p ON q.kind = 'pull' AND p.repo_id = q.repo_id AND p.number = q.number
		 LEFT JOIN discussions d ON q.kind = 'discussion' AND d.repo_id = q.repo_id AND d.number = q.number
		 WHERE q.repo_id = $1 AND q.state = 'waiting' ORDER BY q.created_at, q.id LIMIT $2`, repoID, limit)
	if err != nil {
		return nil, 0, fmt.Errorf("deletion requests list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []model.DeletionRequest
	var title string
	total := 0
	for rows.Next() {
		q, err := scanDeletionRequest(rows, &title, &total)
		if err != nil {
			return nil, 0, err
		}
		q.Title = title
		out = append(out, *q)
	}
	return out, total, rows.Err()
}
