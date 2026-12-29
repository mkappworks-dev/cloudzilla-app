package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type DeletionStore struct{ db *sql.DB }

func NewDeletionStore(db *sql.DB) *DeletionStore { return &DeletionStore{db: db} }

// Get returns sql.ErrNoRows for an item that wasn't deleted.
func (s *DeletionStore) Get(ctx context.Context, repoID int64, kind string, number int) (*model.DeletedConversation, error) {
	d := &model.DeletedConversation{RepoID: repoID, Kind: kind, Number: number}
	err := s.db.QueryRowContext(ctx,
		`SELECT d.was_hidden, COALESCE(u.username, ''), d.deleted_at
		 FROM deleted_conversations d LEFT JOIN users u ON u.id = d.deleted_by
		 WHERE d.repo_id = $1 AND d.kind = $2 AND d.number = $3`, repoID, kind, number,
	).Scan(&d.WasHidden, &d.DeletedBy, &d.DeletedAt)
	if err != nil {
		return nil, fmt.Errorf("deleted conversation: %w", err)
	}
	return d, nil
}

func (s *DeletionStore) Has(ctx context.Context, owner, repo, kind string, number int) (bool, error) {
	var has bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM deleted_conversations d JOIN repositories r ON r.id = d.repo_id
		 WHERE r.owner_name = $1 AND r.name = $2 AND r.deleted_at IS NULL AND d.kind = $3 AND d.number = $4)`,
		owner, repo, kind, number).Scan(&has)
	if err != nil {
		return false, fmt.Errorf("has deleted conversation: %w", err)
	}
	return has, nil
}

// lastDeleted is the highest number of a kind that was deleted, so that numbering never gives it out again.
func lastDeleted(repo, kind string) string {
	return `(SELECT COALESCE(MAX(number), 0) FROM deleted_conversations WHERE repo_id = ` + repo + ` AND kind = '` + kind + `')`
}

// notDeleted is false for an item that was deleted. Its lock makes a writer that runs during a deletion wait for the
// outcome: the snapshot of its statement alone would still show the item. Of two reads, only the locking one sees that.
// The locks are taken in the order that deleting an account and deleting a repository take them, since any other is a
// deadlock: users, the repository, the item. So users has to name everyone the new row refers to.
func notDeleted(repo, kind, number string, users ...string) string {
	first := ""
	if len(users) > 0 {
		first = `WHEN (SELECT COUNT(*) FROM (SELECT 1 FROM users WHERE id IN (` + strings.Join(users, ", ") + `) FOR KEY SHARE) held) = 0 THEN TRUE
		`
	}
	alive := func(k, table string) string {
		from := `SELECT 1 FROM ` + table + ` WHERE repo_id = ` + repo + ` AND number = ` + number
		return `WHEN '` + k + `' THEN (NOT EXISTS (` + from + `) OR EXISTS (` + from + ` FOR KEY SHARE))`
	}
	return `(CASE ` + first + `WHEN NOT EXISTS (SELECT 1 FROM repositories WHERE id = ` + repo + ` FOR KEY SHARE) THEN TRUE
		WHEN EXISTS (SELECT 1 FROM deleted_conversations gone
			WHERE gone.repo_id = ` + repo + ` AND gone.kind = ` + kind + ` AND gone.number = ` + number + `) THEN FALSE
		ELSE CASE ` + kind + ` ` + alive(model.ThreadKindIssue, "issues") + ` ` + alive(model.ThreadKindPull, "pull_requests") + ` ` + alive(model.ThreadKindDiscussion, "discussions") + ` ELSE TRUE END END)`
}
