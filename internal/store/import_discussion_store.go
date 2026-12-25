package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type ImportedDiscussion struct {
	Author     model.SourcePerson
	Category   string
	Answerable bool
	Labels     []string
}

func (s *ImportItemStore) AddDiscussion(ctx context.Context, repoID int64, it model.ImportItem, d model.Discussion, i ImportedDiscussion) error {
	return s.add(ctx, repoID, it, func(tx *sql.Tx) (int64, error) {
		author, err := importPerson(ctx, tx, repoID, i.Author)
		if err != nil {
			return 0, err
		}
		fallback := "General"
		if i.Answerable {
			fallback = model.QACategoryName
		}
		var category int64
		var named bool
		if err := tx.QueryRowContext(ctx,
			`SELECT id, LOWER(name) = LOWER($1) FROM discussion_categories WHERE LOWER(name) = LOWER($1) OR name = $2 ORDER BY 2 DESC LIMIT 1`,
			i.Category, fallback).Scan(&category, &named); err != nil {
			return 0, fmt.Errorf("category: %w", err)
		}
		labels := i.Labels
		if !named && i.Category != "" {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO labels (repo_id, name, color, description) VALUES ($1, $2, '#e5e5e5', 'Discussion category at the source') ON CONFLICT (repo_id, name) DO NOTHING`,
				repoID, i.Category); err != nil {
				return 0, err
			}
			labels = append(labels[:len(labels):len(labels)], i.Category)
		}
		id, err := scanID(tx.QueryRowContext(ctx,
			`INSERT INTO discussions (repo_id, category_id, number, title, body, author_id, author_name, imported_author_id, is_locked, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING id`,
			repoID, category, d.Number, d.Title, d.Body, author.userID, author.name, author.rowID, d.IsLocked, d.CreatedAt, d.UpdatedAt))
		if err != nil {
			return 0, err
		}
		return id, addImportedLabels(ctx, tx, "discussion", repoID, id, labels)
	})
}

type ImportedReply struct {
	Number           int
	ParentKey        string
	Author           model.SourcePerson
	Body             string
	Answer           bool
	Created, Updated time.Time
}

func (s *ImportItemStore) AddReply(ctx context.Context, repoID int64, it model.ImportItem, r ImportedReply) error {
	return s.addTo(ctx, repoID, it, model.ImportDiscussion, r.Number, func(tx *sql.Tx, discussion int64) (int64, error) {
		var parent sql.NullInt64
		if r.ParentKey != "" {
			err := tx.QueryRowContext(ctx,
				`SELECT p.id FROM import_items i JOIN discussion_replies p ON p.id = i.local_id
				 WHERE i.repo_id = $1 AND i.kind = 'reply' AND i.source_key = $2 AND i.state = 'done' AND p.discussion_id = $3`,
				repoID, r.ParentKey, discussion).Scan(&parent)
			if errors.Is(err, sql.ErrNoRows) {
				return 0, errImportNoParent
			}
			if err != nil {
				return 0, err
			}
		}
		author, err := importPerson(ctx, tx, repoID, r.Author)
		if err != nil {
			return 0, err
		}
		id, err := scanID(tx.QueryRowContext(ctx,
			`INSERT INTO discussion_replies (discussion_id, parent_id, reply_to_id, author_id, author_name, imported_author_id, body, created_at, updated_at)
			 VALUES ($1, $2, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			discussion, parent, author.userID, author.name, author.rowID, r.Body, r.Created, r.Updated))
		if err != nil || !r.Answer {
			return id, err
		}
		_, err = tx.ExecContext(ctx,
			`WITH answered AS (UPDATE discussions SET answer_id = $2, is_answered = TRUE WHERE id = $1 AND answer_id IS NULL RETURNING id)
			 UPDATE discussion_replies SET is_answer = TRUE WHERE id = $2 AND discussion_id IN (SELECT id FROM answered)`, discussion, id)
		return id, err
	})
}

const importedReply = `FROM import_items i JOIN discussions d ON d.repo_id = i.repo_id
	WHERE t.id = i.local_id AND t.discussion_id = d.id AND i.repo_id = $1 AND i.kind = 'reply' AND i.source_key = $2 AND i.state = 'done'`

func (s *ImportItemStore) replyText(ctx context.Context, repoID int64, key string) (string, error) {
	var text string
	err := s.db.QueryRowContext(ctx, `SELECT t.body FROM discussion_replies t WHERE EXISTS (SELECT 1 `+importedReply+`)`, repoID, key).Scan(&text)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("import text: %w", err)
	}
	return text, nil
}

func (s *ImportItemStore) setReplyText(ctx context.Context, repoID int64, key, old, text string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE discussion_replies t SET body = $4 `+importedReply+` AND t.body = $3`, repoID, key, old, text)
	if err != nil {
		return false, fmt.Errorf("import set text: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
