package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// ImportItemStore writes what an import brings, past the services: an imported record notifies nobody, starts nothing
// and keeps the source's number and dates. Each Add method records its import_items row in the same transaction and
// changes nothing when that row is already done.
type ImportItemStore struct{ db *sql.DB }

func NewImportItemStore(db *sql.DB) *ImportItemStore { return &ImportItemStore{db: db} }

var errImportNoParent = errors.New("its issue or pull request is not here")

// Settled returns the local ID of each key that needs no more work.
func (s *ImportItemStore) Settled(ctx context.Context, repoID int64, kind model.ImportKind, keys []string) (map[string]int64, error) {
	out := map[string]int64{}
	if len(keys) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT source_key, local_id FROM import_items WHERE repo_id = $1 AND kind = $2 AND state <> 'problem' AND source_key = ANY($3)`,
		repoID, kind, keys)
	if err != nil {
		return nil, fmt.Errorf("import items settled: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var id int64
		if err := rows.Scan(&key, &id); err != nil {
			return nil, fmt.Errorf("import items settled: %w", err)
		}
		out[key] = id
	}
	return out, rows.Err()
}

// Note records an item without a local record: a problem, or something left out. It never replaces a done one.
func (s *ImportItemStore) Note(ctx context.Context, repoID int64, it model.ImportItem) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO import_items (repo_id, kind, source_key, state, reason, source_url) VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (repo_id, kind, source_key) DO UPDATE SET state = EXCLUDED.state, reason = EXCLUDED.reason, source_url = EXCLUDED.source_url
		 WHERE import_items.state = 'problem'`,
		repoID, it.Kind, it.Key, it.State, it.Reason, it.SourceURL)
	if err != nil {
		return fmt.Errorf("import item note: %w", err)
	}
	return nil
}

// Forget takes back a problem that no longer exists.
func (s *ImportItemStore) Forget(ctx context.Context, repoID int64, kind model.ImportKind, key string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM import_items WHERE repo_id = $1 AND kind = $2 AND source_key = $3 AND state = 'problem'`,
		repoID, kind, key)
	if err != nil {
		return fmt.Errorf("import item forget: %w", err)
	}
	return nil
}

// Done marks an item finished that another service has written.
func (s *ImportItemStore) Done(ctx context.Context, repoID int64, it model.ImportItem) error {
	return s.add(ctx, repoID, it, func(*sql.Tx) (int64, error) { return it.LocalID, nil })
}

// NextNumbers lists the imported issues or pull requests above after, in order. A deleted one is left out.
func (s *ImportItemStore) NextNumbers(ctx context.Context, repoID int64, kind model.ImportKind, after, limit int) ([]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT t.number FROM `+importTable(kind)+` t JOIN import_items i ON i.repo_id = t.repo_id AND i.kind = $2 AND i.local_id = t.id
		 WHERE t.repo_id = $1 AND i.state = 'done' AND t.number > $3 ORDER BY t.number LIMIT $4`, repoID, kind, after, limit)
	if err != nil {
		return nil, fmt.Errorf("import numbers: %w", err)
	}
	return scanNumbers(rows)
}

func scanNumbers(rows *sql.Rows) ([]int, error) {
	defer rows.Close()
	var out []int
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("import numbers: %w", err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func importTable(kind model.ImportKind) string {
	if kind == model.ImportPull {
		return "pull_requests"
	}
	return "issues"
}

// add writes the item first: its primary key is what keeps two workers from importing the same thing.
func (s *ImportItemStore) add(ctx context.Context, repoID int64, it model.ImportItem, write func(tx *sql.Tx) (int64, error)) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("import %s: %w", it.Kind, err)
	}
	defer func() { _ = tx.Rollback() }()
	var claimed int
	err = tx.QueryRowContext(ctx,
		`INSERT INTO import_items (repo_id, kind, source_key, state, source_url) VALUES ($1, $2, $3, 'done', $4)
		 ON CONFLICT (repo_id, kind, source_key) DO UPDATE SET state = 'done', reason = '', source_url = EXCLUDED.source_url
		 WHERE import_items.state = 'problem' RETURNING 1`,
		repoID, it.Kind, it.Key, it.SourceURL).Scan(&claimed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("import %s: %w", it.Kind, err)
	}
	id, err := write(tx)
	if err != nil {
		return fmt.Errorf("import %s %s: %w", it.Kind, it.Key, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE import_items SET local_id = $4 WHERE repo_id = $1 AND kind = $2 AND source_key = $3`,
		repoID, it.Kind, it.Key, id); err != nil {
		return fmt.Errorf("import %s: %w", it.Kind, err)
	}
	return tx.Commit()
}

func scanID(row *sql.Row) (int64, error) {
	var id int64
	err := row.Scan(&id)
	return id, err
}

type importedPerson struct {
	rowID, userID int64
	name          string
}

// importPerson locks the row, so a claim or an undo running at the same time covers the record being written.
func importPerson(ctx context.Context, tx *sql.Tx, repoID int64, p model.SourcePerson) (importedPerson, error) {
	var out importedPerson
	var claimer string
	err := tx.QueryRowContext(ctx,
		`WITH person AS (
		     INSERT INTO imported_authors (repo_id, host, account_id, login) VALUES ($1, $2, $3, $4)
		     ON CONFLICT (repo_id, host, account_id) DO UPDATE SET login = imported_authors.login
		     RETURNING id, login, claimed_by)
		 SELECT p.id, p.login, COALESCE(u.id, ghost_user_id()), COALESCE(u.username, '')
		 FROM person p LEFT JOIN users u ON u.id = p.claimed_by`,
		repoID, p.Host, p.AccountID, p.Login).Scan(&out.rowID, &out.name, &out.userID, &claimer)
	if err != nil {
		return out, fmt.Errorf("outside author: %w", err)
	}
	if out.name = model.ImportedName(out.name, p.Host); claimer != "" {
		out.name = claimer
	}
	return out, nil
}

func (s *ImportItemStore) AddLabel(ctx context.Context, repoID int64, it model.ImportItem, l model.Label) error {
	return s.add(ctx, repoID, it, func(tx *sql.Tx) (int64, error) {
		return scanID(tx.QueryRowContext(ctx,
			`INSERT INTO labels (repo_id, name, color, description) VALUES ($1, $2, $3, $4)
			 ON CONFLICT (repo_id, name) DO UPDATE SET name = EXCLUDED.name RETURNING id`,
			repoID, l.Name, l.Color, l.Description))
	})
}

// AddMilestone takes the next free number when m has none or someone here has used it meanwhile.
func (s *ImportItemStore) AddMilestone(ctx context.Context, repoID int64, it model.ImportItem, m model.Milestone) error {
	return s.add(ctx, repoID, it, func(tx *sql.Tx) (int64, error) {
		return scanID(tx.QueryRowContext(ctx,
			`INSERT INTO milestones (repo_id, number, title, description, state, due_date, closed_at, created_at, updated_at)
			 VALUES ($1, CASE WHEN $2 > 0 AND NOT EXISTS (SELECT 1 FROM milestones WHERE repo_id = $1 AND number = $2) THEN $2
			                  ELSE (SELECT COALESCE(MAX(number), 0) + 1 FROM milestones WHERE repo_id = $1) END,
			         $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
			repoID, m.Number, m.Title, m.Description, m.State, m.DueDate, m.ClosedAt, m.CreatedAt, m.UpdatedAt))
	})
}

// ImportedThing is what an issue and a pull request have in common at the source.
type ImportedThing struct {
	Author   model.SourcePerson
	ClosedBy model.SourcePerson
	Labels   []string
	// The milestone's key at the source.
	Milestone string
}

const importMilestoneID = `(SELECT m.id FROM import_items i JOIN milestones m ON m.id = i.local_id
	WHERE i.repo_id = $1 AND i.kind = 'milestone' AND i.source_key = $2)`

func (s *ImportItemStore) AddIssue(ctx context.Context, repoID int64, it model.ImportItem, i model.Issue, t ImportedThing, maxPinned int) error {
	return s.add(ctx, repoID, it, func(tx *sql.Tx) (int64, error) {
		author, err := importPerson(ctx, tx, repoID, t.Author)
		if err != nil {
			return 0, err
		}
		id, err := scanID(tx.QueryRowContext(ctx,
			`INSERT INTO issues (repo_id, milestone_id, number, author_id, imported_author_id, title, body, state, close_reason,
			                     visibility, created_at, updated_at, closed_at, is_locked, locked_at, is_pinned)
			 VALUES ($1, `+importMilestoneID+`, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), $10, $11, $12, $13, $14, $15,
			         $16 AND (SELECT COUNT(*) FROM issues WHERE repo_id = $1 AND is_pinned) < $17) RETURNING id`,
			repoID, t.Milestone, i.Number, author.userID, author.rowID, i.Title, i.Body, string(i.State), i.CloseReason,
			i.Visibility, i.CreatedAt, i.UpdatedAt, i.ClosedAt, i.IsLocked, i.LockedAt, i.IsPinned, maxPinned))
		if err != nil {
			return 0, err
		}
		if err := addImportedLabels(ctx, tx, "issue", repoID, id, t.Labels); err != nil {
			return 0, err
		}
		if i.State != model.IssueStateClosed {
			return id, nil
		}
		closer, err := importPerson(ctx, tx, repoID, t.ClosedBy)
		if err != nil {
			return 0, err
		}
		reason := ""
		if i.CloseReason == model.IssueCloseNotPlanned {
			reason = i.CloseReason
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO issue_events (issue_id, actor_id, actor_name, imported_author_id, event_type, reason, created_at)
			 VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7)`,
			id, closer.userID, closer.name, closer.rowID, model.IssueEventClosed, reason, i.ClosedAt)
		return id, err
	})
}

// AddPull takes the head from the repository's own branch when p.HeadRepoID is set, and from refs/pull/<number>/head
// when it is nil and p.HeadRepo names where the head was. commits is how many a merged one brought, "" if unknown.
func (s *ImportItemStore) AddPull(ctx context.Context, repoID int64, it model.ImportItem, p model.PullRequest, t ImportedThing, commits string) error {
	return s.add(ctx, repoID, it, func(tx *sql.Tx) (int64, error) {
		author, err := importPerson(ctx, tx, repoID, t.Author)
		if err != nil {
			return 0, err
		}
		id, err := scanID(tx.QueryRowContext(ctx,
			`INSERT INTO pull_requests (repo_id, milestone_id, number, author_id, imported_author_id, title, body, state, head_branch,
			                            base_branch, created_at, updated_at, merged_at, closed_at, is_draft, draft_at, head_sha, head_repo_id,
			                            head_repo_label, merged_base_sha, merged_head_sha, merged_commit_sha)
			 VALUES ($1, `+importMilestoneID+`, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, NULLIF($17, ''), $18, $19,
			         CASE WHEN $8 = 'merged' THEN $20 END, CASE WHEN $8 = 'merged' THEN $21 END, NULLIF($22, '')) RETURNING id`,
			repoID, t.Milestone, p.Number, author.userID, author.rowID, p.Title, p.Body, string(p.State), p.HeadBranch,
			p.BaseBranch, p.CreatedAt, p.UpdatedAt, p.MergedAt, p.ClosedAt, p.IsDraft, p.DraftAt, p.HeadSHA, p.HeadRepoID,
			p.HeadRepo, p.MergedBaseSHA, p.MergedHeadSHA, p.MergedCommitSHA))
		if err != nil {
			return 0, err
		}
		if err := addImportedLabels(ctx, tx, "pull", repoID, id, t.Labels); err != nil {
			return 0, err
		}
		event, at := model.PullEventClosed, p.ClosedAt
		switch p.State {
		case model.PRStateOpen:
			return id, nil
		case model.PRStateMerged:
			event, at = model.PullEventMerged, p.MergedAt
		}
		closer, err := importPerson(ctx, tx, repoID, t.ClosedBy)
		if err != nil {
			return 0, err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO pull_events (pull_id, actor_id, actor_name, imported_author_id, event_type, detail, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			id, closer.userID, closer.name, closer.rowID, event, commits, at)
		return id, err
	})
}

// OpenPullsWithoutBranch lists the imported open pull requests whose head is only in refs/pull/<number>/head.
func (s *ImportItemStore) OpenPullsWithoutBranch(ctx context.Context, repoID int64) ([]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT number FROM pull_requests WHERE repo_id = $1 AND state = 'open' AND head_repo_id IS NULL AND imported_author_id IS NOT NULL`, repoID)
	if err != nil {
		return nil, fmt.Errorf("import open pulls: %w", err)
	}
	return scanNumbers(rows)
}

func addImportedLabels(ctx context.Context, tx *sql.Tx, thing string, repoID, id int64, names []string) error {
	if len(names) == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO `+thing+`_labels (`+thing+`_id, label_id) SELECT $1, id FROM labels WHERE repo_id = $2 AND name = ANY($3)
		 ON CONFLICT DO NOTHING`, id, repoID, names)
	return err
}

// ImportedComment belongs to the issue or pull request that was imported as Number.
type ImportedComment struct {
	Number           int
	OnPull           bool
	Author           model.SourcePerson
	Body             string
	Created, Updated time.Time
}

// AddComment skips a comment whose issue or pull request was not imported or has been deleted here.
func (s *ImportItemStore) AddComment(ctx context.Context, repoID int64, it model.ImportItem, c ImportedComment) error {
	kind, column := model.ImportIssue, "issue_id"
	if c.OnPull {
		kind, column = model.ImportPull, "pull_id"
	}
	err := s.add(ctx, repoID, it, func(tx *sql.Tx) (int64, error) {
		var parent int64
		err := tx.QueryRowContext(ctx,
			`SELECT t.id FROM `+importTable(kind)+` t JOIN import_items i ON i.repo_id = t.repo_id AND i.kind = $2 AND i.local_id = t.id
			 WHERE t.repo_id = $1 AND t.number = $3 AND i.state = 'done'`, repoID, kind, c.Number).Scan(&parent)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, errImportNoParent
		}
		if err != nil {
			return 0, err
		}
		author, err := importPerson(ctx, tx, repoID, c.Author)
		if err != nil {
			return 0, err
		}
		return scanID(tx.QueryRowContext(ctx,
			`INSERT INTO comments (repo_id, `+column+`, author_id, author_name, imported_author_id, body, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			repoID, parent, author.userID, author.name, author.rowID, c.Body, c.Created, c.Updated))
	})
	if errors.Is(err, errImportNoParent) {
		return nil
	}
	return err
}

// ImportRecordRefused reports whether the database refused the record itself, so that the next one may still work.
func ImportRecordRefused(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	code := pgErr.Code
	return strings.HasPrefix(code, "22") || strings.HasPrefix(code, "23") || strings.HasPrefix(code, "54")
}
