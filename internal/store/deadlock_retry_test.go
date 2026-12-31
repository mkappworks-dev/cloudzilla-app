package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestDeadlock_TheTransactionThatPostgresEndsRunsAgain(t *testing.T) {
	t.Parallel()
	const lockPull, lockRepo = `SELECT 1 FROM pull_requests WHERE id = $1 FOR UPDATE`, `SELECT 1 FROM repositories WHERE id = $1 FOR UPDATE`
	offer := func(t *testing.T, f *pullsFixture) int64 {
		return f.id(t, `INSERT INTO repo_transfers (repo_id, requester_id, recipient_id, expires_at) VALUES ($1, $2, $3, NOW() + INTERVAL '1 day') RETURNING id`,
			f.repo, f.owner, f.actor)
	}
	names := func(t *testing.T, f *pullsFixture) (owner, name, recipient string) {
		t.Helper()
		if err := f.db.QueryRow(`SELECT r.owner_name, r.name, u.username FROM repositories r, users u WHERE r.id = $1 AND u.id = $2`, f.repo, f.actor).
			Scan(&owner, &name, &recipient); err != nil {
			t.Fatal(err)
		}
		return owner, name, recipient
	}
	comment := func(t *testing.T, f *pullsFixture) int64 {
		return f.id(t, `INSERT INTO comments (repo_id, pull_id, author_id, author_name, body) VALUES ($1, $2, $3, 'x', 'hello') RETURNING id`, f.repo, f.pulls[0], f.actor)
	}
	const lockComment = `SELECT 1 FROM comments WHERE id = $1 FOR UPDATE`

	for _, tc := range []struct {
		name string
		// The other transaction holds first while op runs, then asks for second, which op holds.
		prepare func(*testing.T, *pullsFixture) (first string, firstID int64, second string, secondID int64, op func(context.Context) error)
		done    string
	}{
		{"deleting an account", func(t *testing.T, f *pullsFixture) (string, int64, string, int64, func(context.Context) error) {
			return lockComment, comment(t, f), `SELECT 1 FROM users WHERE id = $1 FOR KEY SHARE`, f.actor, func(ctx context.Context) error {
				_, err := f.users.DeleteWithOwnedRepos(ctx, f.actor, nil)
				return err
			}
		}, `SELECT COUNT(*) FROM comments c, users u WHERE c.pull_id = $1 AND u.id = c.author_id AND u.id = ghost_user_id()`},
		{"deleting a conversation", func(t *testing.T, f *pullsFixture) (string, int64, string, int64, func(context.Context) error) {
			return lockComment, comment(t, f), lockPull, f.pulls[0], func(ctx context.Context) error {
				_, _, err := store.NewDeletionStore(f.db).Purge(ctx, f.repo, model.ThreadKindPull, 1, f.owner)
				return err
			}
		}, `SELECT 1 - COUNT(*) FROM pull_requests WHERE id = $1`},
		{"submitting a review", func(t *testing.T, f *pullsFixture) (string, int64, string, int64, func(context.Context) error) {
			pending := f.id(t, `INSERT INTO pull_pending_reviews (pull_id, user_id) VALUES ($1, $2) RETURNING id`, f.pulls[0], f.actor)
			return lockPull, f.pulls[0], `SELECT 1 FROM pull_pending_reviews WHERE id = $1 FOR UPDATE`, pending, func(ctx context.Context) error {
				_, _, err := store.NewPullReviewStore(f.db).Submit(ctx, &model.PullReview{PullID: f.pulls[0], RepoID: f.repo, AuthorID: f.actor,
					AuthorName: "x", State: model.PRReviewApproved, Body: "fine"})
				return err
			}
		}, `SELECT COUNT(*) FROM pull_reviews r JOIN comments c ON c.pull_id = r.pull_id WHERE r.pull_id = $1 AND r.state = 'approved' AND c.body = 'fine'`},
		{"deleting a repository", func(t *testing.T, f *pullsFixture) (string, int64, string, int64, func(context.Context) error) {
			testutil.Exec(t, f.db, `UPDATE repositories SET deleted_at = '2000-01-01' WHERE id = $1`, f.repo)
			return lockPull, f.pulls[0], lockRepo, f.repo, func(ctx context.Context) error {
				_, err := store.NewRepoStore(f.db).PurgeExpired(ctx, time.Date(2000, 1, 2, 0, 0, 0, 0, time.UTC))
				return err
			}
		}, `SELECT 1 - COUNT(*) FROM pull_requests WHERE id = $1`},
		{"offering a transfer", func(t *testing.T, f *pullsFixture) (string, int64, string, int64, func(context.Context) error) {
			owner, _, _ := names(t, f)
			return lockRepo, f.repo, `SELECT 1 FROM repo_transfers WHERE id = $1 FOR UPDATE`, offer(t, f), func(ctx context.Context) error {
				return store.NewRepoTransferStore(f.db).Create(ctx,
					&model.RepoTransfer{RepoID: f.repo, RequesterID: f.owner, RecipientID: f.author, ExpiresAt: time.Now().Add(time.Hour)}, owner)
			}
		}, `SELECT COUNT(*) FROM repo_transfers t JOIN pull_requests p ON p.repo_id = t.repo_id AND t.recipient_id = p.author_id WHERE p.id = $1`},
		{"accepting a transfer", func(t *testing.T, f *pullsFixture) (string, int64, string, int64, func(context.Context) error) {
			owner, name, recipient := names(t, f)
			id := offer(t, f)
			moves := 0
			t.Cleanup(func() {
				if moves != 1 {
					t.Errorf("the directories moved %d times", moves)
				}
			})
			return `SELECT 1 FROM repo_transfers WHERE id = $1 FOR UPDATE`, id, lockRepo, f.repo, func(ctx context.Context) error {
				return store.NewRepoTransferStore(f.db).Accept(ctx, id, f.actor, owner, name, recipient, func() error { moves++; return nil })
			}
		}, `SELECT COUNT(*) FROM repositories r JOIN pull_requests p ON p.repo_id = r.id WHERE p.id = $1 AND r.owner_id <> p.author_id AND NOT EXISTS (SELECT 1 FROM repo_transfers t WHERE t.repo_id = r.id)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPullsFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			t.Cleanup(cancel)
			first, firstID, second, secondID, op := tc.prepare(t, f)
			tx, pid := hold(ctx, t, f.db, first, firstID)
			// Postgres ends the transaction that looks for a deadlock first.
			if _, err := tx.ExecContext(ctx, `SET LOCAL deadlock_timeout = '15s'`); err != nil {
				t.Fatal(err)
			}
			done := startBlocked(ctx, t, f.db, pid, 1, op)
			if _, err := tx.ExecContext(ctx, second, secondID); err != nil {
				t.Fatalf("the other transaction: %v", err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if n := f.id(t, tc.done, f.pulls[0]); n != 1 {
				t.Errorf("done %d times", n)
			}
		})
	}
}
