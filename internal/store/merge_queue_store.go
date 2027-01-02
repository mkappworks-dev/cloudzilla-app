package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// ErrAlreadyQueued is for an entry with a pull request that another entry holds.
var ErrAlreadyQueued = errors.New("the pull request is in a merge queue already")

type MergeQueueStore struct{ db *sql.DB }

func NewMergeQueueStore(db *sql.DB) *MergeQueueStore { return &MergeQueueStore{db: db} }

// Add puts e at the end of the queue of branch, and turns off the auto-merge of its pull requests.
func (s *MergeQueueStore) Add(ctx context.Context, repoID int64, branch string, e *model.MergeQueueEntry) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("merge queue add: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	ids := make([]int64, len(e.Pulls))
	for i, p := range e.Pulls {
		ids[i] = p.PullID
	}
	if err := lockRows(ctx, tx, "KEY SHARE", "users", `id = $1`, e.AddedBy); err != nil {
		return fmt.Errorf("merge queue add: %w", err)
	}
	if err := lockRows(ctx, tx, "KEY SHARE", "repositories", `id = $1`, repoID); err != nil {
		return fmt.Errorf("merge queue add: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO merge_queues (repo_id, branch) VALUES ($1, $2) ON CONFLICT DO NOTHING`, repoID, branch); err != nil {
		return fmt.Errorf("merge queue add: %w", err)
	}
	// The lock makes the ids follow the order of the commits. Otherwise an entry could turn up ahead of one being tested.
	if err := tx.QueryRowContext(ctx, `SELECT id FROM merge_queues WHERE repo_id = $1 AND branch = $2 FOR UPDATE`, repoID, branch).Scan(&e.QueueID); err != nil {
		return fmt.Errorf("merge queue add: %w", err)
	}
	if err := lockRows(ctx, tx, "NO KEY UPDATE", "pull_requests", `id = ANY($1)`, ids); err != nil {
		return fmt.Errorf("merge queue add: %w", err)
	}
	targets := e.Targets
	if targets == nil {
		targets = []string{}
	}
	if err := tx.QueryRowContext(ctx,
		`INSERT INTO merge_queue_entries (queue_id, added_by, strategy, message, auto, targets, publish_to, runs_approved)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id, state, created_at`,
		e.QueueID, e.AddedBy, e.Strategy, e.Message, e.Auto, targets, e.PublishTo, e.RunsApproved).Scan(&e.ID, &e.State, &e.CreatedAt); err != nil {
		return fmt.Errorf("merge queue add: %w", err)
	}
	for i, p := range e.Pulls {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO merge_queue_entry_pulls (pull_id, entry_id, position, head_sha) VALUES ($1, $2, $3, $4) ON CONFLICT (pull_id) DO NOTHING`,
			p.PullID, e.ID, i, p.HeadSHA)
		if err != nil {
			return fmt.Errorf("merge queue add: %w", err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return fmt.Errorf("merge queue add: %w", err)
		} else if n == 0 {
			return ErrAlreadyQueued
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE pull_requests SET auto_merge_enabled = FALSE, auto_merge_strategy = NULL, auto_merge_by = NULL, auto_merge_publish_to = NULL,
		     auto_merge_head_sha = ''
		 WHERE id = ANY($1) AND auto_merge_enabled`, ids); err != nil {
		return fmt.Errorf("merge queue add: %w", err)
	}
	return tx.Commit()
}

// Active lists the queues with entries, of one repository or of all when repoID is 0.
func (s *MergeQueueStore) Active(ctx context.Context, repoID int64) ([]model.MergeQueue, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT q.id, q.repo_id, q.branch FROM merge_queues q JOIN repositories r ON r.id = q.repo_id
		 WHERE ($1 = 0 OR q.repo_id = $1) AND r.deleted_at IS NULL
		   AND EXISTS (SELECT 1 FROM merge_queue_entries e WHERE e.queue_id = q.id) ORDER BY q.id`, repoID)
	if err != nil {
		return nil, fmt.Errorf("merge queues: %w", err)
	}
	defer rows.Close()
	var out []model.MergeQueue
	for rows.Next() {
		var q model.MergeQueue
		if err := rows.Scan(&q.ID, &q.RepoID, &q.Branch); err != nil {
			return nil, fmt.Errorf("merge queues: %w", err)
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

func (s *MergeQueueStore) Entries(ctx context.Context, queueID int64) ([]model.MergeQueueEntry, error) {
	return s.entries(ctx, `e.queue_id = $1`, queueID)
}

func (s *MergeQueueStore) EntriesOf(ctx context.Context, repoID int64, branch string) ([]model.MergeQueueEntry, error) {
	return s.entries(ctx, `e.queue_id = (SELECT id FROM merge_queues WHERE repo_id = $1 AND branch = $2)`, repoID, branch)
}

// EntriesFrom lists the entries with a pull request from or into one of the branches.
func (s *MergeQueueStore) EntriesFrom(ctx context.Context, repoID int64, branches []string) ([]model.MergeQueueEntry, error) {
	return s.entries(ctx, `e.id IN (SELECT m.entry_id FROM merge_queue_entry_pulls m JOIN pull_requests h ON h.id = m.pull_id
		 WHERE h.repo_id = $1 AND (h.base_branch = ANY($2) OR h.head_branch = ANY($2) AND `+headIsHere("h")+`))`, repoID, branches)
}

// EntryOf returns the entry that holds a pull request and its queue, or nil.
func (s *MergeQueueStore) EntryOf(ctx context.Context, pullID int64) (*model.MergeQueueEntry, *model.MergeQueue, error) {
	list, err := s.entries(ctx, `e.id = (SELECT entry_id FROM merge_queue_entry_pulls WHERE pull_id = $1)`, pullID)
	if err != nil || len(list) == 0 {
		return nil, nil, err
	}
	var q model.MergeQueue
	err = s.db.QueryRowContext(ctx, `SELECT id, repo_id, branch FROM merge_queues WHERE id = $1`, list[0].QueueID).Scan(&q.ID, &q.RepoID, &q.Branch)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, fmt.Errorf("merge queue of entry: %w", err)
	}
	return &list[0], &q, nil
}

func (s *MergeQueueStore) entries(ctx context.Context, where string, args ...any) ([]model.MergeQueueEntry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id, e.queue_id, e.added_by, COALESCE(u.username, ''), e.created_at, e.strategy, e.message, e.auto, e.targets, e.publish_to, e.runs_approved,
		        e.state, e.note, e.base_sha, e.commit_sha, e.tested_sha, e.built_at,
		        p.pull_id, pr.number, p.head_sha, p.base_sha, p.result_sha, p.message
		 FROM merge_queue_entries e
		 JOIN merge_queue_entry_pulls p ON p.entry_id = e.id
		 JOIN pull_requests pr ON pr.id = p.pull_id
		 LEFT JOIN users u ON u.id = e.added_by
		 WHERE `+where+` ORDER BY e.id, p.position`, args...)
	if err != nil {
		return nil, fmt.Errorf("merge queue entries: %w", err)
	}
	defer rows.Close()
	var out []model.MergeQueueEntry
	for rows.Next() {
		var e model.MergeQueueEntry
		var p model.MergeQueuePull
		if err := rows.Scan(&e.ID, &e.QueueID, &e.AddedBy, &e.AddedByName, &e.CreatedAt, &e.Strategy, &e.Message, &e.Auto,
			(*model.StringSlice)(&e.Targets), &e.PublishTo, &e.RunsApproved, &e.State, &e.Note, &e.BaseSHA, &e.CommitSHA, &e.TestedSHA, &e.BuiltAt,
			&p.PullID, &p.Number, &p.HeadSHA, &p.BaseSHA, &p.ResultSHA, &p.Message); err != nil {
			return nil, fmt.Errorf("merge queue entries: %w", err)
		}
		if n := len(out); n == 0 || out[n-1].ID != e.ID {
			out = append(out, e)
		}
		last := &out[len(out)-1]
		last.Pulls = append(last.Pulls, p)
	}
	return out, rows.Err()
}

// PublishTo reads the stored answer when the landing asks, since it may have been taken back by then.
func (s *MergeQueueStore) PublishTo(ctx context.Context, entryID int64) (*int64, error) {
	var to *int64
	err := s.db.QueryRowContext(ctx, `SELECT publish_to FROM merge_queue_entries WHERE id = $1`, entryID).Scan(&to)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return to, err
}

// Built stores the queue commit of e, and reports whether e is still in the queue.
func (s *MergeQueueStore) Built(ctx context.Context, e *model.MergeQueueEntry) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("merge queue built: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	err = tx.QueryRowContext(ctx,
		`UPDATE merge_queue_entries SET state = 'testing', note = '', base_sha = $2, commit_sha = $3, tested_sha = $4, built_at = NOW()
		 WHERE id = $1 RETURNING state, note, built_at`, e.ID, e.BaseSHA, e.CommitSHA, e.TestedSHA).Scan(&e.State, &e.Note, &e.BuiltAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("merge queue built: %w", err)
	}
	for _, p := range e.Pulls {
		if _, err := tx.ExecContext(ctx,
			`UPDATE merge_queue_entry_pulls SET base_sha = $2, result_sha = $3, message = $4 WHERE pull_id = $1`,
			p.PullID, p.BaseSHA, p.ResultSHA, p.Message); err != nil {
			return false, fmt.Errorf("merge queue built: %w", err)
		}
	}
	return true, tx.Commit()
}

// Wait takes the queue commit from an entry. baseSHA is the commit that it conflicts with, if any.
func (s *MergeQueueStore) Wait(ctx context.Context, entryID int64, note, baseSHA string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE merge_queue_entries SET state = 'waiting', note = $2, base_sha = $3, commit_sha = '', tested_sha = '', built_at = NULL WHERE id = $1`,
		entryID, note, baseSHA); err != nil {
		return fmt.Errorf("merge queue wait: %w", err)
	}
	return nil
}

// Landing marks an entry before the branch moves, and reports false when it has left the queue meanwhile.
func (s *MergeQueueStore) Landing(ctx context.Context, entryID int64) (bool, error) {
	return s.changed(ctx, `UPDATE merge_queue_entries SET state = 'landing' WHERE id = $1`, entryID)
}

func (s *MergeQueueStore) NotLanded(ctx context.Context, entryID int64) error {
	_, err := s.changed(ctx, `UPDATE merge_queue_entries SET state = 'testing' WHERE id = $1`, entryID)
	return err
}

// Remove reports false for an entry that is gone, or whose branch is moving.
func (s *MergeQueueStore) Remove(ctx context.Context, entryID int64) (bool, error) {
	return s.changed(ctx, `DELETE FROM merge_queue_entries WHERE id = $1 AND state <> 'landing'`, entryID)
}

func (s *MergeQueueStore) Landed(ctx context.Context, entryID int64) error {
	_, err := s.changed(ctx, `DELETE FROM merge_queue_entries WHERE id = $1`, entryID)
	return err
}

func (s *MergeQueueStore) changed(ctx context.Context, q string, entryID int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, q, entryID)
	if err != nil {
		return false, fmt.Errorf("merge queue entry: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// MergeQueueLock keeps every other worker away from one queue until Release.
type MergeQueueLock struct {
	conn    *sql.Conn
	queueID int64
}

const mergeQueueLockKey = `hashtextextended('cloudzilla.merge_queue.' || $1::bigint, 0)`

// Lock returns nil when another worker has the queue. The lock belongs to the connection and not to a row, because
// deleting the repository would wait for a row that the worker holds while the worker waits for the repository.
func (s *MergeQueueStore) Lock(ctx context.Context, queueID int64) (*MergeQueueLock, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("merge queue lock: %w", err)
	}
	var got bool
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock(`+mergeQueueLockKey+`)`, queueID).Scan(&got); err != nil {
		// Without an answer the connection may hold the lock.
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		return nil, fmt.Errorf("merge queue lock: %w", err)
	}
	if !got {
		return nil, conn.Close()
	}
	return &MergeQueueLock{conn: conn, queueID: queueID}, nil
}

// Held fails once the connection is lost, and the lock with it.
func (l *MergeQueueLock) Held(ctx context.Context) error {
	if _, err := l.conn.ExecContext(ctx, `SELECT 1`); err != nil {
		return fmt.Errorf("merge queue lock lost: %w", err)
	}
	return nil
}

func (l *MergeQueueLock) Release(ctx context.Context) {
	if _, err := l.conn.ExecContext(ctx, `SELECT pg_advisory_unlock(`+mergeQueueLockKey+`)`, l.queueID); err != nil {
		_ = l.conn.Raw(func(any) error { return driver.ErrBadConn })
		return
	}
	_ = l.conn.Close()
}

// RunApproved reports whether a runner took a Job of a Run without secrets on the commit, which it can't before somebody
// who can write approves the Run. The Run's own state says less: a Run that can't be read fails without an approval.
func (s *MergeQueueStore) RunApproved(ctx context.Context, pullID int64, sha string) (bool, error) {
	var found bool
	if err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM workflow_runs r JOIN workflow_jobs j ON j.run_id = r.id
		 WHERE r.pull_request_id = $1 AND r.sha = $2 AND r.no_secrets AND r.event = 'pull_request' AND j.started_at IS NOT NULL)`,
		pullID, sha).Scan(&found); err != nil {
		return false, fmt.Errorf("merge queue: approved run: %w", err)
	}
	return found, nil
}

// Queued returns which of the pull requests are in a queue.
func (s *MergeQueueStore) Queued(ctx context.Context, pullIDs []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(pullIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT pull_id FROM merge_queue_entry_pulls WHERE pull_id = ANY($1)`, pullIDs)
	if err != nil {
		return nil, fmt.Errorf("queued pull requests: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("queued pull requests: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (s *MergeQueueStore) Count(ctx context.Context, repoID int64, branches []string) (int, error) {
	if len(branches) == 0 {
		return 0, nil
	}
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM merge_queue_entries e JOIN merge_queues q ON q.id = e.queue_id WHERE q.repo_id = $1 AND q.branch = ANY($2)`,
		repoID, branches).Scan(&n); err != nil {
		return 0, fmt.Errorf("merge queue count: %w", err)
	}
	return n, nil
}

// Places leaves out the queues of branches that viewer can't see, and the number for an entry that also holds a pull request which viewer can't see.
func (s *MergeQueueStore) Places(ctx context.Context, pullIDs []int64, viewer *int64) (map[int64]model.MergeQueuePlace, error) {
	out := map[int64]model.MergeQueuePlace{}
	if len(pullIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT p.pull_id, q.branch,
		        CASE WHEN EXISTS (SELECT 1 FROM merge_queue_entry_pulls o JOIN pull_requests x ON x.id = o.pull_id
		                          WHERE o.entry_id = e.id AND NOT (`+pullVisibleTo("x", "$2")+`)) THEN 0
		             ELSE (SELECT COUNT(*) FROM merge_queue_entries a WHERE a.queue_id = e.queue_id AND a.id <= e.id) END
		 FROM merge_queue_entry_pulls p
		 JOIN merge_queue_entries e ON e.id = p.entry_id
		 JOIN merge_queues q ON q.id = e.queue_id
		 WHERE p.pull_id = ANY($1) AND `+listsOpenTo("q.repo_id", "$2", liveListOf("q.repo_id", "q.branch")), pullIDs, viewerID(viewer))
	if err != nil {
		return nil, fmt.Errorf("merge queue places: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var p model.MergeQueuePlace
		if err := rows.Scan(&id, &p.Branch, &p.Place); err != nil {
			return nil, fmt.Errorf("merge queue places: %w", err)
		}
		out[id] = p
	}
	return out, rows.Err()
}
