package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type conversationTable struct {
	name, hidden string
	// Every text that can name an uploaded image, for the item with ID $1. An image named only elsewhere is left behind.
	texts string
}

var conversationTables = map[string]conversationTable{
	model.ThreadKindIssue: {
		"issues", "t.visibility <> 'public'",
		`SELECT body FROM issues WHERE id = $1 UNION ALL SELECT body FROM comments WHERE issue_id = $1`,
	},
	model.ThreadKindDiscussion: {
		"discussions", "FALSE",
		`SELECT body FROM discussions WHERE id = $1 UNION ALL SELECT body FROM discussion_replies WHERE discussion_id = $1`,
	},
	model.ThreadKindPull: {
		"pull_requests", "(t.head_list_id IS NOT NULL OR t.base_list_id IS NOT NULL)",
		`SELECT body FROM pull_requests WHERE id = $1 UNION ALL SELECT body FROM comments WHERE pull_id = $1
		 UNION ALL SELECT body FROM pull_reviews WHERE pull_id = $1 UNION ALL SELECT body FROM pull_line_comments WHERE pull_id = $1`,
	},
}

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readConversation(ctx context.Context, q rowQuerier, repoID int64, kind string, number int, lock string) (*model.DeletableConversation, error) {
	table, ok := conversationTables[kind]
	if !ok {
		return nil, fmt.Errorf("unknown kind of item %q", kind)
	}
	c := &model.DeletableConversation{RepoID: repoID, Kind: kind, Number: number}
	err := q.QueryRowContext(ctx,
		`SELECT t.id, t.title, t.author_id, `+authorName("t", "u")+`, `+table.hidden+`
		 FROM `+table.name+` t JOIN users u ON u.id = t.author_id
		 WHERE t.repo_id = $1 AND t.number = $2 `+lock, repoID, number,
	).Scan(&c.ID, &c.Title, &c.AuthorID, &c.AuthorName, &c.Hidden)
	if err != nil {
		return nil, fmt.Errorf("deletable %s: %w", kind, err)
	}
	return c, nil
}

func (s *DeletionStore) Item(ctx context.Context, repoID int64, kind string, number int) (*model.DeletableConversation, error) {
	return readConversation(ctx, s.db, repoID, kind, number, "")
}

func (s *DeletionStore) Items(ctx context.Context, repoID int64, kind string, ids []int64) ([]model.DeletableConversation, error) {
	table, ok := conversationTables[kind]
	if !ok {
		return nil, fmt.Errorf("unknown kind of item %q", kind)
	}
	order := "t.number DESC"
	if kind == model.ThreadKindPull {
		order = "t.stack_id DESC NULLS LAST, t.stack_position DESC, t.number DESC"
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT t.id, t.number, t.title, t.author_id, `+authorName("t", "u")+`, `+table.hidden+`
		 FROM `+table.name+` t JOIN users u ON u.id = t.author_id
		 WHERE t.repo_id = $1 AND t.id = ANY($2) ORDER BY `+order, repoID, ids)
	if err != nil {
		return nil, fmt.Errorf("deletable %ss: %w", kind, err)
	}
	defer func() { _ = rows.Close() }()
	var items []model.DeletableConversation
	for rows.Next() {
		c := model.DeletableConversation{RepoID: repoID, Kind: kind}
		if err := rows.Scan(&c.ID, &c.Number, &c.Title, &c.AuthorID, &c.AuthorName, &c.Hidden); err != nil {
			return nil, fmt.Errorf("deletable %ss: %w", kind, err)
		}
		items = append(items, c)
	}
	return items, rows.Err()
}

func (s *DeletionStore) PullsLeft(ctx context.Context, repoID int64, ids []int64) (merged int, above []int, err error) {
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pull_requests WHERE repo_id = $1 AND id = ANY($2) AND state = 'merged'`, repoID, ids).Scan(&merged); err != nil {
		return 0, nil, fmt.Errorf("merged pull requests: %w", err)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT up.number FROM pull_requests up JOIN pull_requests t ON t.stack_id = up.stack_id AND t.stack_position = up.stack_position - 1
		 WHERE t.repo_id = $1 AND t.id = ANY($2) AND NOT up.id = ANY($2) ORDER BY up.number`, repoID, ids)
	if err != nil {
		return 0, nil, fmt.Errorf("pull requests above: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return 0, nil, fmt.Errorf("pull requests above: %w", err)
		}
		above = append(above, n)
	}
	return merged, above, rows.Err()
}

// What foreign keys don't reach is named here one by one: deletion_purge_test.go fails for a table that could name an
// item and isn't known.
func (s *DeletionStore) Purge(ctx context.Context, repoID int64, kind string, number int, by int64) (item *model.DeletableConversation, left model.DeletionCleanup, err error) {
	err = retryDeadlock(func() error {
		item, left, err = s.purge(ctx, repoID, kind, number, by)
		return err
	})
	return item, left, err
}

func (s *DeletionStore) purge(ctx context.Context, repoID int64, kind string, number int, by int64) (*model.DeletableConversation, model.DeletionCleanup, error) {
	left := model.DeletionCleanup{RepoID: repoID, Kind: kind, Number: number}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, left, fmt.Errorf("purge: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Users, repository, item, before everything else: the lock order of notDeleted.
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM users WHERE id = $1 FOR KEY SHARE`, by); err != nil {
		return nil, left, fmt.Errorf("purge: administrator: %w", err)
	}
	repositoryLock := "KEY SHARE"
	if kind == model.ThreadKindPull {
		repositoryLock = "NO KEY UPDATE" // purgePull updates the repository
	}
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM repositories WHERE id = $1 FOR `+repositoryLock, repoID); err != nil {
		return nil, left, fmt.Errorf("purge: repository: %w", err)
	}
	item, err := readConversation(ctx, tx, repoID, kind, number, "FOR UPDATE OF t")
	if err != nil {
		return nil, left, err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO deleted_conversations (repo_id, kind, number, was_hidden, deleted_by) VALUES ($1, $2, $3, $4, $5)`,
		repoID, kind, number, item.Hidden, by); err != nil {
		return nil, left, fmt.Errorf("purge: record: %w", err)
	}

	table := conversationTables[kind]
	images, err := purgeStrings(ctx, tx, `SELECT DISTINCT m[1] FROM (`+table.texts+`) x(body), regexp_matches(x.body, '/attachments/([0-9a-f]{32})', 'g') m`, item.ID)
	if err != nil {
		return nil, left, fmt.Errorf("purge: images: %w", err)
	}
	if kind == model.ThreadKindPull {
		if err := purgePull(ctx, tx, item, &left); err != nil {
			return nil, left, fmt.Errorf("purge: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM `+table.name+` WHERE id = $1`, item.ID); err != nil {
		return nil, left, fmt.Errorf("purge: %s: %w", kind, err)
	}
	for _, token := range images {
		keys, err := purgeStrings(ctx, tx, `DELETE FROM attachments a WHERE a.token = $1 AND a.repo_id = $2 AND NOT `+referenced+` RETURNING a.storage_key`, token, repoID)
		if err != nil {
			return nil, left, fmt.Errorf("purge: attachment: %w", err)
		}
		left.Objects = append(left.Objects, keys...)
	}
	for _, by := range []string{
		`notifications WHERE repo_id = $1 AND subject_kind = $2 AND subject_id = $3`,
		`thread_subscriptions WHERE repo_id = $1 AND kind = $2 AND number = $3`,
		`saved_threads WHERE repo_id = $1 AND kind = $2 AND number = $3`,
		`webhook_deliveries WHERE subject_repo_id = $1 AND subject_kind = $2 AND subject_number = $3`,
	} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+by, repoID, kind, number); err != nil {
			return nil, left, fmt.Errorf("purge: %w", err)
		}
	}
	err = tx.QueryRowContext(ctx,
		`WITH gone AS (DELETE FROM deletion_requests WHERE repo_id = $1 AND kind = $2 AND number = $3 RETURNING requested_by, state)
		 SELECT requested_by FROM gone WHERE state = 'waiting'`, repoID, kind, number).Scan(&item.AskedBy)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, left, fmt.Errorf("purge: request: %w", err)
	}
	if !left.Empty() {
		queued, err := json.Marshal(left)
		if err != nil {
			return nil, left, fmt.Errorf("purge: cleanup: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE deleted_conversations SET cleanup = $4 WHERE repo_id = $1 AND kind = $2 AND number = $3`,
			repoID, kind, number, queued); err != nil {
			return nil, left, fmt.Errorf("purge: cleanup: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, left, fmt.Errorf("purge: %w", err)
	}
	return item, left, nil
}

func purgeStrings(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *DeletionStore) PendingCleanups(ctx context.Context) ([]model.DeletionCleanup, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT d.repo_id, d.kind, d.number, d.cleanup FROM deleted_conversations d JOIN repositories r ON r.id = d.repo_id
		 WHERE d.cleanup IS NOT NULL AND r.deleted_at IS NULL ORDER BY d.deleted_at`)
	if err != nil {
		return nil, fmt.Errorf("pending cleanups: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []model.DeletionCleanup
	for rows.Next() {
		var c model.DeletionCleanup
		var queued []byte
		if err := rows.Scan(&c.RepoID, &c.Kind, &c.Number, &queued); err != nil {
			return nil, fmt.Errorf("pending cleanups: %w", err)
		}
		if err := json.Unmarshal(queued, &c); err != nil {
			return nil, fmt.Errorf("pending cleanups: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *DeletionStore) CleanedUp(ctx context.Context, c model.DeletionCleanup) error {
	_, err := s.db.ExecContext(ctx, `UPDATE deleted_conversations SET cleanup = NULL WHERE repo_id = $1 AND kind = $2 AND number = $3`, c.RepoID, c.Kind, c.Number)
	if err != nil {
		return fmt.Errorf("cleaned up: %w", err)
	}
	return nil
}
