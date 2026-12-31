package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type ImportedAuthorStore struct{ db *sql.DB }

func NewImportedAuthorStore(db *sql.DB) *ImportedAuthorStore { return &ImportedAuthorStore{db: db} }

var ErrImportedNameNotOffered = errors.New("no such imported name for this account")

var importedAuthorColumns = []struct{ table, idCol, nameCol string }{
	{"issues", "author_id", ""},
	{"pull_requests", "author_id", ""},
	{"releases", "author_id", ""},
	{"discussions", "author_id", "author_name"},
	{"discussion_replies", "author_id", "author_name"},
	{"comments", "author_id", "author_name"},
	{"pull_reviews", "author_id", "author_name"},
	{"pull_line_comments", "author_id", "author_name"},
	{"pull_review_threads", "started_by_id", "started_by_name"},
	{"issue_events", "actor_id", "actor_name"},
	{"pull_events", "actor_id", "actor_name"},
}

func (s *ImportedAuthorStore) Unoffered(ctx context.Context, repoID, after int64, limit int) ([]model.ImportedAuthor, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, host, account_id, login FROM imported_authors
		 WHERE repo_id = $1 AND id > $2 AND account_id <> '0' AND offered_to IS NULL AND claimed_by IS NULL AND dismissed_at IS NULL ORDER BY id LIMIT $3`,
		repoID, after, limit)
	if err != nil {
		return nil, fmt.Errorf("imported authors: %w", err)
	}
	defer rows.Close()
	var out []model.ImportedAuthor
	for rows.Next() {
		a := model.ImportedAuthor{RepoID: repoID}
		if err := rows.Scan(&a.ID, &a.Host, &a.AccountID, &a.Login); err != nil {
			return nil, fmt.Errorf("imported authors: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *ImportedAuthorStore) Offer(ctx context.Context, id, userID int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE imported_authors SET offered_to = $2 WHERE id = $1 AND offered_to IS NULL AND claimed_by IS NULL AND dismissed_at IS NULL
		   AND EXISTS (SELECT 1 FROM users WHERE id = $2 AND suspended_at IS NULL AND `+notBuiltIn+`)`, id, userID)
	if err != nil {
		return fmt.Errorf("imported author offer: %w", err)
	}
	return nil
}

func (s *ImportedAuthorStore) lock(ctx context.Context, tx *sql.Tx, id, userID int64, state string) (model.ImportedAuthor, error) {
	var a model.ImportedAuthor
	err := tx.QueryRowContext(ctx,
		`SELECT ia.id, ia.repo_id, ia.host, ia.account_id, ia.login, r.owner_name || '/' || r.name
		 FROM imported_authors ia JOIN repositories r ON r.id = ia.repo_id
		 WHERE ia.id = $1 AND ia.offered_to = $2 AND ia.dismissed_at IS NULL AND `+state+` AND r.deleted_at IS NULL AND `+readableBy("r", "$2")+`
		 FOR UPDATE OF ia`, id, userID).Scan(&a.ID, &a.RepoID, &a.Host, &a.AccountID, &a.Login, &a.Repository)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrImportedNameNotOffered
	}
	if err != nil {
		return a, fmt.Errorf("imported author lock: %w", err)
	}
	return a, nil
}

func (s *ImportedAuthorStore) change(ctx context.Context, id, userID int64, state string, write func(tx *sql.Tx) error) (model.ImportedAuthor, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.ImportedAuthor{}, fmt.Errorf("imported author: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockRows(ctx, tx, "KEY SHARE", "users", `id = $1`, userID); err != nil {
		return model.ImportedAuthor{}, fmt.Errorf("imported author: %w", err)
	}
	if err := lockRows(ctx, tx, "KEY SHARE", "repositories", `id = (SELECT repo_id FROM imported_authors WHERE id = $1)`, id); err != nil {
		return model.ImportedAuthor{}, fmt.Errorf("imported author: %w", err)
	}
	a, err := s.lock(ctx, tx, id, userID, state)
	if err != nil {
		return a, err
	}
	if err := write(tx); err != nil {
		return a, fmt.Errorf("imported author: %w", err)
	}
	return a, tx.Commit()
}

func lockImportedItems(ctx context.Context, tx *sql.Tx, id int64) error {
	for _, table := range []string{"pull_requests", "issues"} {
		if err := lockRows(ctx, tx, "NO KEY UPDATE", table, `imported_author_id = $1`, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *ImportedAuthorStore) Claim(ctx context.Context, id, userID int64) (model.ImportedAuthor, error) {
	return s.change(ctx, id, userID, `ia.claimed_by IS NULL`, func(tx *sql.Tx) error {
		if err := lockImportedItems(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE imported_authors SET claimed_by = $2, claimed_at = NOW() WHERE id = $1`, id, userID); err != nil {
			return err
		}
		for _, c := range importedAuthorColumns {
			set, where := c.idCol+` = u.id`, ``
			if c.nameCol != "" {
				set += `, ` + c.nameCol + ` = u.username`
			}
			if c.table == "pull_reviews" {
				where = ` AND NOT EXISTS (SELECT 1 FROM pull_reviews mine WHERE mine.pull_id = t.pull_id AND mine.author_id = u.id)`
			}
			if _, err := tx.ExecContext(ctx, `UPDATE `+c.table+` t SET `+set+` FROM users u WHERE u.id = $2 AND t.imported_author_id = $1`+where, id, userID); err != nil {
				return fmt.Errorf("claim %s: %w", c.table, err)
			}
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE pull_reviews rv
SET state = 'dismissed', dismissed_by_name = u.username, dismissed_at = NOW(), updated_at = NOW(),
    dismissed_reason = CASE rv.state WHEN 'approved' THEN $3 ELSE $4 END
FROM pull_requests p, users u
WHERE p.id = rv.pull_id AND p.imported_author_id = $1 AND p.state <> 'merged' AND u.id = $2 AND rv.author_id = u.id
  AND rv.imported_author_id IS NULL AND rv.state IN ('approved', 'changes_requested')`,
			id, userID, model.ClaimedAfterApproving, model.ClaimedAfterRequestingChanges); err != nil {
			return fmt.Errorf("claim: dismiss own verdicts: %w", err)
		}
		return nil
	})
}

func (s *ImportedAuthorStore) Dismiss(ctx context.Context, id, userID int64) (model.ImportedAuthor, error) {
	return s.change(ctx, id, userID, `ia.claimed_by IS NULL`, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE imported_authors SET dismissed_at = NOW() WHERE id = $1`, id)
		return err
	})
}

func (s *ImportedAuthorStore) Undo(ctx context.Context, id, userID int64) (model.ImportedAuthor, error) {
	return s.change(ctx, id, userID, `ia.claimed_by = $2`, func(tx *sql.Tx) error {
		if err := lockImportedItems(ctx, tx, id); err != nil {
			return err
		}
		return giveBackClaims(ctx, tx, userID, id)
	})
}

func giveBackClaims(ctx context.Context, tx *sql.Tx, userID int64, only ...int64) error {
	args, which := []any{userID}, `ia.claimed_by = $1`
	if len(only) > 0 {
		args, which = append(args, only[0]), which+` AND ia.id = $2`
	}
	for _, c := range importedAuthorColumns {
		set := c.idCol + ` = ghost_user_id()`
		if c.nameCol != "" {
			set += `, ` + c.nameCol + ` = ia.login || '@' || ia.host`
		}
		if _, err := tx.ExecContext(ctx, `UPDATE `+c.table+` t SET `+set+` FROM imported_authors ia
			WHERE ia.id = t.imported_author_id AND t.`+c.idCol+` = $1 AND `+which, args...); err != nil {
			return fmt.Errorf("give back %s: %w", c.table, err)
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE imported_authors ia SET claimed_by = NULL, claimed_at = NULL WHERE `+which, args...)
	return err
}

func (s *ImportedAuthorStore) OfferedNames(ctx context.Context, repoID, userID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT login || '@' || host FROM imported_authors WHERE offered_to = $2 AND repo_id = $1 AND claimed_by IS NULL AND dismissed_at IS NULL ORDER BY 1`,
		repoID, userID)
	if err != nil {
		return nil, fmt.Errorf("offered names: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("offered names: %w", err)
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

const importedContributionSamples = 5

func (s *ImportedAuthorStore) Contributions(ctx context.Context, userID int64) ([]model.ImportedContribution, error) {
	count := func(table, more string) string {
		return `(SELECT COUNT(*) FROM ` + table + ` t WHERE t.imported_author_id = ia.id` + more + `)`
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT ia.id, ia.repo_id, ia.host, ia.account_id, ia.login, r.owner_name || '/' || r.name, ia.claimed_by IS NOT NULL, ia.claimed_at, `+
			strings.Join([]string{count("issues", ""), count("pull_requests", ""), count("discussions", ""),
				count("comments", " AND t.deleted_at IS NULL") + ` + ` + count("pull_line_comments", "") + ` + ` + count("discussion_replies", ""), count("pull_reviews", ""), count("releases", "")}, `, `)+`
		 FROM imported_authors ia JOIN repositories r ON r.id = ia.repo_id
		 WHERE ia.offered_to = $1 AND ia.dismissed_at IS NULL AND r.deleted_at IS NULL AND `+readableBy("r", "$1")+`
		 ORDER BY ia.claimed_by IS NOT NULL, 6, ia.login, ia.id`, userID)
	if err != nil {
		return nil, fmt.Errorf("imported contributions: %w", err)
	}
	defer rows.Close()
	var out []model.ImportedContribution
	for rows.Next() {
		var c model.ImportedContribution
		var at sql.NullTime
		if err := rows.Scan(&c.ID, &c.RepoID, &c.Host, &c.AccountID, &c.Login, &c.Repository, &c.Claimed, &at,
			&c.Issues, &c.Pulls, &c.Discussions, &c.Comments, &c.Reviews, &c.Releases); err != nil {
			return nil, fmt.Errorf("imported contributions: %w", err)
		}
		c.ClaimedAt = timePtr(at)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("imported contributions: %w", err)
	}
	for i := range out {
		if out[i].Threads, err = s.threads(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *ImportedAuthorStore) threads(ctx context.Context, id int64) ([]model.ImportedThread, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT 'issue', i.number, i.title, i.created_at FROM issues i WHERE i.visibility = 'public' AND
		        (i.imported_author_id = $1 OR EXISTS (SELECT 1 FROM comments c WHERE c.issue_id = i.id AND c.imported_author_id = $1 AND c.deleted_at IS NULL))
		 UNION ALL
		 SELECT 'pull', p.number, p.title, p.created_at FROM pull_requests p WHERE p.head_list_id IS NULL AND p.base_list_id IS NULL AND
		        (p.imported_author_id = $1 OR EXISTS (SELECT 1 FROM comments c WHERE c.pull_id = p.id AND c.imported_author_id = $1 AND c.deleted_at IS NULL)
		        OR EXISTS (SELECT 1 FROM pull_line_comments l WHERE l.pull_id = p.id AND l.imported_author_id = $1))
		 UNION ALL
		 SELECT 'discussion', d.number, d.title, d.created_at FROM discussions d WHERE
		        d.imported_author_id = $1 OR EXISTS (SELECT 1 FROM discussion_replies dr WHERE dr.discussion_id = d.id AND dr.imported_author_id = $1)
		 ORDER BY 4 DESC, 2 DESC LIMIT $2`, id, importedContributionSamples)
	if err != nil {
		return nil, fmt.Errorf("imported threads: %w", err)
	}
	defer rows.Close()
	var out []model.ImportedThread
	for rows.Next() {
		var t model.ImportedThread
		if err := rows.Scan(&t.Kind, &t.Number, &t.Title, &t.CreatedAt); err != nil {
			return nil, fmt.Errorf("imported threads: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
