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

// LostImages maps each record that has images left at the source to the keys of their problems. A record is named by its
// kind and key, as the image's key begins.
func (s *ImportItemStore) LostImages(ctx context.Context, repoID int64) (map[string]map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT source_key FROM import_items WHERE repo_id = $1 AND kind = 'image' AND state = 'problem'`, repoID)
	if err != nil {
		return nil, fmt.Errorf("import lost images: %w", err)
	}
	defer rows.Close()
	out := map[string]map[string]bool{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("import lost images: %w", err)
		}
		record := key[:max(strings.LastIndex(key, ":"), 0)]
		if out[record] == nil {
			out[record] = map[string]bool{}
		}
		out[record][key] = true
	}
	return out, rows.Err()
}

var importTexts = map[model.ImportKind]struct{ table, column string }{
	model.ImportMilestone: {"milestones", "description"},
	model.ImportIssue:     {"issues", "body"},
	model.ImportPull:      {"pull_requests", "body"},
	model.ImportComment:   {"comments", "body"},
	model.ImportReview:    {"comments", "body"},
	model.ImportRelease:   {"releases", "body"},
}

func importText(it model.ImportItem) (table, column string) {
	if it.Kind == model.ImportComment && strings.HasPrefix(it.Key, "line:") {
		return "pull_line_comments", "body"
	}
	t := importTexts[it.Kind]
	return t.table, t.column
}

// Text reads an imported record's text as it is here now, "" when the record is gone.
func (s *ImportItemStore) Text(ctx context.Context, repoID int64, it model.ImportItem) (string, error) {
	table, column := importText(it)
	if table == "" {
		return "", nil
	}
	var text string
	err := s.db.QueryRowContext(ctx,
		`SELECT t.`+column+` FROM import_items i JOIN `+table+` t ON t.id = i.local_id AND t.repo_id = i.repo_id
		 WHERE i.repo_id = $1 AND i.kind = $2 AND i.source_key = $3 AND i.state = 'done'`, repoID, it.Kind, it.Key).Scan(&text)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("import text: %w", err)
	}
	return text, nil
}

// SetText replaces an imported record's text unless somebody has changed it from old meanwhile.
func (s *ImportItemStore) SetText(ctx context.Context, repoID int64, it model.ImportItem, old, text string) (bool, error) {
	table, column := importText(it)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("import set text: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	id, err := scanID(tx.QueryRowContext(ctx,
		`UPDATE `+table+` t SET `+column+` = $5 FROM import_items i
		 WHERE t.id = i.local_id AND t.repo_id = i.repo_id AND i.repo_id = $1 AND i.kind = $2 AND i.source_key = $3 AND i.state = 'done' AND t.`+column+` = $4
		 RETURNING t.id`, repoID, it.Kind, it.Key, old, text))
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("import set text: %w", err)
	}
	if it.Kind == model.ImportReview {
		// A review keeps a copy of its last summary.
		if _, err := tx.ExecContext(ctx, `UPDATE pull_reviews SET body = $3 WHERE id = (SELECT review_id FROM comments WHERE id = $1) AND body = $2`, id, old, text); err != nil {
			return false, fmt.Errorf("import set text: %w", err)
		}
	}
	return true, tx.Commit()
}

func (s *ImportItemStore) Report(ctx context.Context, repoID int64, limit int) (model.ImportReport, error) {
	var out model.ImportReport
	// The kinds left out here hold only problems, or marks of the import itself.
	rows, err := s.db.QueryContext(ctx,
		`SELECT kind, COUNT(*) FILTER (WHERE state = 'done'), COUNT(*) FILTER (WHERE state = 'problem'), COUNT(*) FILTER (WHERE state = 'left_out')
		 FROM import_items WHERE repo_id = $1 AND source_key <> '*' AND kind NOT IN ('image', 'lfs', 'limit', 'talk') GROUP BY kind`, repoID)
	if err != nil {
		return out, fmt.Errorf("import report: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var c model.ImportCount
		if err := rows.Scan(&c.Kind, &c.Done, &c.Problems, &c.LeftOut); err != nil {
			return out, fmt.Errorf("import report: %w", err)
		}
		out.Counts = append(out.Counts, c)
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("import report: %w", err)
	}

	problems, err := s.db.QueryContext(ctx,
		`SELECT kind, source_key, reason, source_url, created_at, COUNT(*) OVER () FROM import_items
		 WHERE repo_id = $1 AND state = 'problem' ORDER BY created_at, kind, source_key LIMIT $2`, repoID, limit)
	if err != nil {
		return out, fmt.Errorf("import problems: %w", err)
	}
	defer problems.Close()
	for problems.Next() {
		it := model.ImportItem{State: model.ImportItemProblem}
		if err := problems.Scan(&it.Kind, &it.Key, &it.Reason, &it.SourceURL, &it.CreatedAt, &out.TotalProblems); err != nil {
			return out, fmt.Errorf("import problems: %w", err)
		}
		out.Problems = append(out.Problems, it)
	}
	if err := problems.Err(); err != nil {
		return out, fmt.Errorf("import problems: %w", err)
	}

	left, err := s.db.QueryContext(ctx,
		`SELECT kind, reason, COUNT(*) FROM import_items WHERE repo_id = $1 AND state = 'left_out' GROUP BY kind, reason ORDER BY kind, reason`, repoID)
	if err != nil {
		return out, fmt.Errorf("import left out: %w", err)
	}
	defer left.Close()
	for left.Next() {
		var l model.ImportLeftOut
		if err := left.Scan(&l.Kind, &l.Reason, &l.Count); err != nil {
			return out, fmt.Errorf("import left out: %w", err)
		}
		out.LeftOut = append(out.LeftOut, l)
	}
	return out, left.Err()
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
	name, handle  string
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
	out.handle = model.ImportedName(out.name, p.Host)
	if out.name = out.handle; claimer != "" {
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

func (s *ImportItemStore) AddComment(ctx context.Context, repoID int64, it model.ImportItem, c ImportedComment) error {
	kind, column := model.ImportIssue, "issue_id"
	if c.OnPull {
		kind, column = model.ImportPull, "pull_id"
	}
	return s.addTo(ctx, repoID, it, kind, c.Number, func(tx *sql.Tx, parent int64) (int64, error) {
		author, err := importPerson(ctx, tx, repoID, c.Author)
		if err != nil {
			return 0, err
		}
		return scanID(tx.QueryRowContext(ctx,
			`INSERT INTO comments (repo_id, `+column+`, author_id, author_name, imported_author_id, body, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			repoID, parent, author.userID, author.name, author.rowID, c.Body, c.Created, c.Updated))
	})
}

// addTo skips a record whose issue or pull request was not imported or has been deleted here.
func (s *ImportItemStore) addTo(ctx context.Context, repoID int64, it model.ImportItem, kind model.ImportKind, number int,
	write func(tx *sql.Tx, parent int64) (int64, error)) error {
	err := s.add(ctx, repoID, it, func(tx *sql.Tx) (int64, error) {
		var parent int64
		err := tx.QueryRowContext(ctx,
			`SELECT t.id FROM `+importTable(kind)+` t JOIN import_items i ON i.repo_id = t.repo_id AND i.kind = $2 AND i.local_id = t.id
			 WHERE t.repo_id = $1 AND t.number = $3 AND i.state = 'done'`, repoID, kind, number).Scan(&parent)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, errImportNoParent
		}
		if err != nil {
			return 0, err
		}
		return write(tx, parent)
	})
	if errors.Is(err, errImportNoParent) {
		return nil
	}
	return err
}

type ImportedReview struct {
	Number int
	Author model.SourcePerson
	State  model.PRReviewState
	Body   string
	// Nil when the source doesn't say.
	Submitted *time.Time
	Commit    string
}

// AddReview keeps one pull_reviews row per outside reviewer, with their last verdict, and adds the summary as a comment,
// whose ID becomes the item's.
// A pull request's author gets no row, since answering a thread is a review at GitHub.
func (s *ImportItemStore) AddReview(ctx context.Context, repoID int64, it model.ImportItem, r ImportedReview) error {
	return s.addTo(ctx, repoID, it, model.ImportPull, r.Number, func(tx *sql.Tx, pull int64) (int64, error) {
		author, err := importPerson(ctx, tx, repoID, r.Author)
		if err != nil {
			return 0, err
		}
		var own bool
		var at time.Time
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(imported_author_id = $2, FALSE), COALESCE($3, updated_at) FROM pull_requests WHERE id = $1`,
			pull, author.rowID, r.Submitted).Scan(&own, &at); err != nil {
			return 0, err
		}
		var review sql.NullInt64
		if !own {
			if review.Int64, err = upsertImportedReview(ctx, tx, repoID, pull, author, r, at); err != nil {
				return 0, err
			}
			review.Valid = true
		}
		if strings.TrimSpace(r.Body) == "" {
			return 0, nil
		}
		return scanID(tx.QueryRowContext(ctx,
			`INSERT INTO comments (repo_id, pull_id, author_id, author_name, imported_author_id, body, review_id, review_state, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9) RETURNING id`,
			repoID, pull, author.userID, author.name, author.rowID, r.Body, review, string(r.State), at))
	})
}

func upsertImportedReview(ctx context.Context, tx *sql.Tx, repoID, pull int64, author importedPerson, r ImportedReview, at time.Time) (int64, error) {
	id, err := scanID(tx.QueryRowContext(ctx, `SELECT id FROM pull_reviews WHERE pull_id = $1 AND imported_author_id = $2 ORDER BY id LIMIT 1 FOR UPDATE`,
		pull, author.rowID))
	if errors.Is(err, sql.ErrNoRows) {
		// Whoever claimed the name may have reviewed the pull request here. That review stays theirs.
		return scanID(tx.QueryRowContext(ctx,
			`WITH mine AS (SELECT EXISTS (SELECT 1 FROM pull_reviews WHERE pull_id = $1 AND author_id = $3 AND author_id <> ghost_user_id()) AS taken)
			 INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, imported_author_id, state, body, submitted_at, commit_sha, created_at, updated_at)
			 SELECT $1, $2, CASE WHEN taken THEN ghost_user_id() ELSE $3 END, CASE WHEN taken THEN $5 ELSE $4 END, $6, $7, $8, $9, $10, $9, $9 FROM mine
			 RETURNING id`,
			pull, repoID, author.userID, author.name, author.handle, author.rowID, string(r.State), r.Body, at, r.Commit))
	}
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx,
		`UPDATE pull_reviews SET state = $2, body = $3, submitted_at = $4, commit_sha = $5, updated_at = $4
		 WHERE id = $1 AND submitted_at <= $4 AND ($2 <> 'commented' OR state = 'commented')`,
		id, string(r.State), r.Body, at, r.Commit)
	return id, err
}

type ImportedThread struct {
	Number          int
	Path, Side      string
	StartLine, Line int
	AnchorBlob      string
	Outdated        bool
	ResolvedBy      string
	ResolvedAt      *time.Time
	Comments        []ImportedLineComment
}

type ImportedLineComment struct {
	Item             model.ImportItem
	Author           model.SourcePerson
	Body             string
	Created, Updated time.Time
	// Whether it came with a review.
	InReview bool
}

// AddThread writes a thread and its comments together. A suggestion stays text: its is_suggestion is never set.
func (s *ImportItemStore) AddThread(ctx context.Context, repoID int64, it model.ImportItem, t ImportedThread) error {
	return s.addTo(ctx, repoID, it, model.ImportPull, t.Number, func(tx *sql.Tx, pull int64) (int64, error) {
		var thread int64
		for i, c := range t.Comments {
			author, err := importPerson(ctx, tx, repoID, c.Author)
			if err != nil {
				return 0, err
			}
			if i == 0 {
				var outdated *time.Time
				if t.Outdated {
					outdated = &t.Comments[len(t.Comments)-1].Updated
				}
				if thread, err = scanID(tx.QueryRowContext(ctx,
					`INSERT INTO pull_review_threads (pull_id, repo_id, path, diff_side, start_line, line, anchor_blob, started_by_id, started_by_name,
					                                  imported_author_id, outdated_at, resolved_by_name, resolved_at, created_at)
					 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING id`,
					pull, repoID, t.Path, t.Side, t.StartLine, t.Line, t.AnchorBlob, author.userID, author.name,
					author.rowID, outdated, t.ResolvedBy, t.ResolvedAt, c.Created)); err != nil {
					return 0, err
				}
			}
			id, err := scanID(tx.QueryRowContext(ctx,
				`INSERT INTO pull_line_comments (pull_id, repo_id, author_id, author_name, imported_author_id, body, thread_id, review_id, created_at, updated_at)
				 VALUES ($1, $2, $3, $4, $5, $6, $7,
				         CASE WHEN $8 THEN (SELECT id FROM pull_reviews WHERE pull_id = $1 AND imported_author_id = $5 ORDER BY id LIMIT 1) END, $9, $10)
				 RETURNING id`,
				pull, repoID, author.userID, author.name, author.rowID, c.Body, thread, c.InReview, c.Created, c.Updated))
			if err != nil {
				return 0, err
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO import_items (repo_id, kind, source_key, local_id, state, source_url) VALUES ($1, $2, $3, $4, 'done', $5)
				 ON CONFLICT (repo_id, kind, source_key) DO UPDATE SET state = 'done', reason = '', local_id = EXCLUDED.local_id`,
				repoID, c.Item.Kind, c.Item.Key, id, c.Item.SourceURL); err != nil {
				return 0, err
			}
		}
		return thread, nil
	})
}

// PullEnds names the two commits or refs an imported pull request's diff is between, "" when they aren't known.
func (s *ImportItemStore) PullEnds(ctx context.Context, repoID int64, number int) (base, head string, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT CASE WHEN state = 'merged' THEN COALESCE(merged_base_sha, '') ELSE base_branch END,
		        CASE WHEN state = 'merged' THEN COALESCE(merged_head_sha, '')
		             WHEN head_repo_id IS NULL THEN 'refs/pull/' || number || '/head' ELSE head_branch END
		 FROM pull_requests WHERE repo_id = $1 AND number = $2`, repoID, number).Scan(&base, &head)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("import pull ends: %w", err)
	}
	return base, head, nil
}

func (s *ImportItemStore) AddRelease(ctx context.Context, repoID int64, it model.ImportItem, author model.SourcePerson, r model.Release) error {
	return s.add(ctx, repoID, it, func(tx *sql.Tx) (int64, error) {
		person, err := importPerson(ctx, tx, repoID, author)
		if err != nil {
			return 0, err
		}
		return scanID(tx.QueryRowContext(ctx,
			`INSERT INTO releases (repo_id, tag_name, name, body, is_prerelease, is_draft, author_id, imported_author_id, created_at, updated_at, published_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9, $10) RETURNING id`,
			repoID, r.TagName, r.Name, r.Body, r.IsPrerelease, r.IsDraft, person.userID, person.rowID, r.CreatedAt, r.PublishedAt))
	})
}

// ImportedRelease returns 0 for one that was not imported or has been deleted here.
func (s *ImportItemStore) ImportedRelease(ctx context.Context, repoID int64, key string) (int64, error) {
	id, err := scanID(s.db.QueryRowContext(ctx,
		`SELECT r.id FROM import_items i JOIN releases r ON r.id = i.local_id AND r.repo_id = i.repo_id
		 WHERE i.repo_id = $1 AND i.kind = 'release' AND i.source_key = $2 AND i.state = 'done'`, repoID, key))
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("imported release: %w", err)
	}
	return id, nil
}

// UnrecordedFile finds the file of a release that a stopped worker stored without recording it, 0 if there is none.
func (s *ImportItemStore) UnrecordedFile(ctx context.Context, repoID, releaseID, uploaderID int64, name string) (int64, error) {
	id, err := scanID(s.db.QueryRowContext(ctx,
		`SELECT a.id FROM release_assets a WHERE a.release_id = $2 AND a.name = $4 AND a.uploader_id = $3
		   AND NOT EXISTS (SELECT 1 FROM import_items i WHERE i.repo_id = $1 AND i.kind = 'file' AND i.local_id = a.id)`,
		repoID, releaseID, uploaderID, name))
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("unrecorded release file: %w", err)
	}
	return id, nil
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
