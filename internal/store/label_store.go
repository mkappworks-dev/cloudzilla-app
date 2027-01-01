package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrLabelNameTaken = errors.New("a label with this name already exists")

type LabelStore struct{ db *sql.DB }

func NewLabelStore(db *sql.DB) *LabelStore { return &LabelStore{db: db} }

func (s *LabelStore) Create(ctx context.Context, label *model.Label) error {
	err := createLabel(ctx, s.db, label)
	if isUniqueViolation(err) {
		return ErrLabelNameTaken
	}
	return err
}

func createLabel(ctx context.Context, q querier, label *model.Label) error {
	err := q.QueryRowContext(ctx,
		`INSERT INTO labels (repo_id, name, color, description) VALUES ($1, $2, $3, $4) RETURNING id, created_at`,
		label.RepoID, label.Name, label.Color, label.Description,
	).Scan(&label.ID, &label.CreatedAt)
	if err != nil {
		return fmt.Errorf("label create: %w", err)
	}
	return nil
}

func (s *LabelStore) ListByRepo(ctx context.Context, repoID int64) ([]model.Label, error) {
	return listLabels(ctx, s.db, repoID)
}

func listLabels(ctx context.Context, q querier, repoID int64) ([]model.Label, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, repo_id, name, color, description, created_at FROM labels WHERE repo_id = $1 ORDER BY name`,
		repoID,
	)
	if err != nil {
		return nil, fmt.Errorf("label list by repo: %w", err)
	}
	defer rows.Close()
	var labels []model.Label
	for rows.Next() {
		var l model.Label
		if err := rows.Scan(&l.ID, &l.RepoID, &l.Name, &l.Color, &l.Description, &l.CreatedAt); err != nil {
			return nil, err
		}
		labels = append(labels, l)
	}
	return labels, rows.Err()
}

func (s *LabelStore) GetByID(ctx context.Context, id, repoID int64) (*model.Label, error) {
	l := &model.Label{}
	err := s.db.QueryRowContext(ctx,
		`SELECT id, repo_id, name, color, description, created_at FROM labels WHERE id = $1 AND repo_id = $2`,
		id, repoID,
	).Scan(&l.ID, &l.RepoID, &l.Name, &l.Color, &l.Description, &l.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("label get: %w", err)
	}
	return l, nil
}

func (s *LabelStore) Delete(ctx context.Context, id, repoID int64) error {
	return deleteLabel(ctx, s.db, id, repoID)
}

func deleteLabel(ctx context.Context, q querier, id, repoID int64) error {
	_, err := q.ExecContext(ctx, `DELETE FROM labels WHERE id = $1 AND repo_id = $2`, id, repoID)
	return err
}

func updateLabel(ctx context.Context, q querier, l *model.Label) error {
	if _, err := q.ExecContext(ctx, `UPDATE labels SET color = $3, description = $4 WHERE id = $1 AND repo_id = $2`,
		l.ID, l.RepoID, l.Color, l.Description); err != nil {
		return fmt.Errorf("label update: %w", err)
	}
	return nil
}

func (s *LabelStore) AddToIssue(ctx context.Context, issueID, labelID int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO issue_labels (issue_id, label_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		issueID, labelID,
	)
	return err
}

func (s *LabelStore) RemoveFromIssue(ctx context.Context, issueID, labelID int64) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM issue_labels WHERE issue_id = $1 AND label_id = $2`,
		issueID, labelID,
	)
	return err
}

func (s *LabelStore) ListByIssue(ctx context.Context, issueID int64) ([]model.Label, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT l.id, l.repo_id, l.name, l.color, l.description, l.created_at
		 FROM labels l JOIN issue_labels il ON l.id = il.label_id
		 WHERE il.issue_id = $1 ORDER BY l.name`,
		issueID,
	)
	if err != nil {
		return nil, fmt.Errorf("label list by issue: %w", err)
	}
	defer rows.Close()
	return scanLabels(rows)
}

func (s *LabelStore) AddToPull(ctx context.Context, pullID, labelID int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO pull_labels (pull_id, label_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		pullID, labelID,
	)
	return err
}

func (s *LabelStore) RemoveFromPull(ctx context.Context, pullID, labelID int64) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM pull_labels WHERE pull_id = $1 AND label_id = $2`,
		pullID, labelID,
	)
	return err
}

func (s *LabelStore) ListByPull(ctx context.Context, pullID int64) ([]model.Label, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT l.id, l.repo_id, l.name, l.color, l.description, l.created_at
		 FROM labels l JOIN pull_labels pl ON l.id = pl.label_id
		 WHERE pl.pull_id = $1 ORDER BY l.name`,
		pullID,
	)
	if err != nil {
		return nil, fmt.Errorf("label list by pull: %w", err)
	}
	defer rows.Close()
	return scanLabels(rows)
}

func (s *LabelStore) AddToDiscussion(ctx context.Context, discussionID, labelID int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO discussion_labels (discussion_id, label_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		discussionID, labelID,
	)
	return err
}

func (s *LabelStore) RemoveFromDiscussion(ctx context.Context, discussionID, labelID int64) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM discussion_labels WHERE discussion_id = $1 AND label_id = $2`,
		discussionID, labelID,
	)
	return err
}

func (s *LabelStore) ListByDiscussion(ctx context.Context, discussionID int64) ([]model.Label, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT l.id, l.repo_id, l.name, l.color, l.description, l.created_at
		 FROM labels l JOIN discussion_labels dl ON l.id = dl.label_id
		 WHERE dl.discussion_id = $1 ORDER BY l.name`,
		discussionID,
	)
	if err != nil {
		return nil, fmt.Errorf("label list by discussion: %w", err)
	}
	defer rows.Close()
	return scanLabels(rows)
}

func (s *LabelStore) ListByDiscussionIDs(ctx context.Context, discussionIDs []int64) (map[int64][]model.Label, error) {
	result := make(map[int64][]model.Label)
	if len(discussionIDs) == 0 {
		return result, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT dl.discussion_id, l.id, l.repo_id, l.name, l.color, l.description, l.created_at
		 FROM labels l JOIN discussion_labels dl ON l.id = dl.label_id
		 WHERE dl.discussion_id = ANY($1) ORDER BY l.name`,
		discussionIDs,
	)
	if err != nil {
		return nil, fmt.Errorf("label list by discussion ids: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var l model.Label
		if err := rows.Scan(&id, &l.ID, &l.RepoID, &l.Name, &l.Color, &l.Description, &l.CreatedAt); err != nil {
			return nil, err
		}
		result[id] = append(result[id], l)
	}
	return result, rows.Err()
}

func (s *LabelStore) ListByIssueIDs(ctx context.Context, issueIDs []int64) (map[int64][]model.Label, error) {
	if len(issueIDs) == 0 {
		return map[int64][]model.Label{}, nil
	}
	placeholders := make([]string, len(issueIDs))
	args := make([]any, len(issueIDs))
	for i, id := range issueIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	query := fmt.Sprintf(
		`SELECT il.issue_id, l.id, l.repo_id, l.name, l.color, l.description, l.created_at
		 FROM labels l JOIN issue_labels il ON l.id = il.label_id
		 WHERE il.issue_id IN (%s) ORDER BY l.name`,
		strings.Join(placeholders, ","),
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("label list by issue ids: %w", err)
	}
	defer rows.Close()
	result := make(map[int64][]model.Label)
	for rows.Next() {
		var issueID int64
		var l model.Label
		if err := rows.Scan(&issueID, &l.ID, &l.RepoID, &l.Name, &l.Color, &l.Description, &l.CreatedAt); err != nil {
			return nil, err
		}
		result[issueID] = append(result[issueID], l)
	}
	return result, rows.Err()
}

func (s *LabelStore) ListByPullIDs(ctx context.Context, pullIDs []int64) (map[int64][]model.Label, error) {
	if len(pullIDs) == 0 {
		return map[int64][]model.Label{}, nil
	}
	placeholders := make([]string, len(pullIDs))
	args := make([]any, len(pullIDs))
	for i, id := range pullIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	query := fmt.Sprintf(
		`SELECT pl.pull_id, l.id, l.repo_id, l.name, l.color, l.description, l.created_at
		 FROM labels l JOIN pull_labels pl ON l.id = pl.label_id
		 WHERE pl.pull_id IN (%s) ORDER BY l.name`,
		strings.Join(placeholders, ","),
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("label list by pull ids: %w", err)
	}
	defer rows.Close()
	result := make(map[int64][]model.Label)
	for rows.Next() {
		var pullID int64
		var l model.Label
		if err := rows.Scan(&pullID, &l.ID, &l.RepoID, &l.Name, &l.Color, &l.Description, &l.CreatedAt); err != nil {
			return nil, err
		}
		result[pullID] = append(result[pullID], l)
	}
	return result, rows.Err()
}

func scanLabels(rows *sql.Rows) ([]model.Label, error) {
	var labels []model.Label
	for rows.Next() {
		var l model.Label
		if err := rows.Scan(&l.ID, &l.RepoID, &l.Name, &l.Color, &l.Description, &l.CreatedAt); err != nil {
			return nil, err
		}
		labels = append(labels, l)
	}
	return labels, rows.Err()
}
