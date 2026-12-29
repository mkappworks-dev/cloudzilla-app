package store_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type lockFixture struct {
	db                         *sql.DB
	author, armer, owner, repo int64
	pulls                      []int64
	stack, milestone           int64
}

// Three stacked pull requests and two loose ones, in a repository that isn't their author's.
func newLockFixture(t *testing.T) *lockFixture {
	db := testutil.OpenTestDB(t)
	f := &lockFixture{db: db}
	suffix := testutil.UniqueSuffix(t)
	f.author, f.armer, f.owner = testutil.SeedUser(t, db, "a"+suffix), testutil.SeedUser(t, db, "m"+suffix), testutil.SeedUser(t, db, "o"+suffix)
	f.repo = testutil.SeedRepo(t, db, f.owner, "testuser_o"+suffix, suffix)
	f.milestone = f.insert(t, `INSERT INTO milestones (repo_id, number, title) VALUES ($1, 1, 'm') RETURNING id`, f.repo)
	base := "main"
	for i, head := range []string{"a", "b", "c", "d", "e"} {
		f.pulls = append(f.pulls, f.insert(t,
			`INSERT INTO pull_requests (repo_id, number, author_id, title, head_branch, base_branch, milestone_id, auto_merge_by)
			 VALUES ($1, $2, $3, $4, $4, $5, $6, $7) RETURNING id`, f.repo, i+1, f.author, head, base, f.milestone, f.armer))
		base = head
	}
	id, err := store.NewStackStore(db).Create(context.Background(), f.repo, f.appends(0, 1, 2))
	if err != nil {
		t.Fatal(err)
	}
	f.stack = id
	testutil.Exec(t, db, `UPDATE pull_requests SET auto_merge_by = $2 WHERE repo_id = $1`, f.repo, f.armer)
	return f
}

func (f *lockFixture) insert(t *testing.T, query string, args ...any) (id int64) {
	t.Helper()
	if err := f.db.QueryRowContext(context.Background(), query, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f *lockFixture) appends(at ...int) []store.StackAppend {
	out := make([]store.StackAppend, len(at))
	for i, n := range at {
		out[i] = store.StackAppend{PullID: f.pulls[n]}
	}
	return out
}

func (f *lockFixture) leaveBottom(ctx context.Context) error {
	_, err := store.NewStackStore(f.db).Leave(ctx, f.stack, f.pulls[:1], f.pulls[1], "main")
	return err
}

func hold(ctx context.Context, t *testing.T, db *sql.DB, query string, args ...any) (tx *sql.Tx, pid int) {
	t.Helper()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	if err := tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		t.Fatal(err)
	}
	return tx, pid
}

// startBlocked runs work until n sessions wait for pid, directly or behind one another.
func startBlocked(ctx context.Context, t *testing.T, db *sql.DB, pid, n int, work func(context.Context) error) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- work(ctx) }()
	for {
		var waiting int
		if err := db.QueryRowContext(ctx,
			`WITH RECURSIVE w(pid) AS (SELECT $1::int UNION SELECT a.pid FROM pg_stat_activity a JOIN w ON w.pid = ANY(pg_blocking_pids(a.pid)))
			 SELECT COUNT(*) - 1 FROM w`, pid).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting >= n {
			return done
		}
		select {
		case err := <-done:
			t.Fatalf("finished without waiting: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestStackLeave_DuringADeletion(t *testing.T) {
	t.Parallel()
	for name, remove := range map[string]func(context.Context, *lockFixture) error{
		"of the author": func(ctx context.Context, f *lockFixture) error {
			_, err := store.NewUserStore(f.db).DeleteWithOwnedRepos(ctx, f.author, nil)
			return err
		},
		"of who armed auto-merge": func(ctx context.Context, f *lockFixture) error {
			_, err := store.NewUserStore(f.db).DeleteWithOwnedRepos(ctx, f.armer, nil)
			return err
		},
		"of the repository": func(ctx context.Context, f *lockFixture) error {
			return store.NewRepoStore(f.db).DeleteByID(ctx, f.repo)
		},
		"of the milestone": func(ctx context.Context, f *lockFixture) error {
			return store.NewMilestoneStore(f.db).Delete(ctx, f.repo, 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLockFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			top, pid := hold(ctx, t, f.db, `SELECT 1 FROM pull_requests WHERE id = $1 FOR UPDATE`, f.pulls[2])
			left := startBlocked(ctx, t, f.db, pid, 1, f.leaveBottom)
			removed := startBlocked(ctx, t, f.db, pid, 2, func(ctx context.Context) error { return remove(ctx, f) })
			_ = top.Rollback()
			if err := <-left; err != nil {
				t.Errorf("leave: %v", err)
			}
			if err := <-removed; err != nil {
				t.Errorf("delete: %v", err)
			}
		})
	}
}

func TestLockOrder_WaitsHoldingNothingThatComesLater(t *testing.T) {
	t.Parallel()
	const (
		user       = `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`
		repository = `SELECT 1 FROM repositories WHERE id = $1 FOR UPDATE`
		// What making a branch private holds.
		changedRepository = `UPDATE repositories SET private_refs_since = NOW() WHERE id = $1`
		repositoryFree    = `SELECT 1 FROM repositories WHERE id = $1 FOR UPDATE NOWAIT`
		stackFree         = `SELECT 1 FROM pull_stacks WHERE repo_id = $1 FOR UPDATE NOWAIT`
		pullsFree         = `SELECT 1 FROM pull_requests WHERE repo_id = $1 FOR UPDATE NOWAIT`
		transferFree      = `SELECT 1 FROM repo_transfers WHERE repo_id = $1 FOR UPDATE NOWAIT`
	)
	noMove := func() error { return nil }
	stackWriters := map[string]func(context.Context, *lockFixture) error{
		"create": func(ctx context.Context, f *lockFixture) error {
			_, err := store.NewStackStore(f.db).Create(ctx, f.repo, f.appends(3, 4))
			return err
		},
		"append": func(ctx context.Context, f *lockFixture) error {
			return store.NewStackStore(f.db).Append(ctx, f.stack, f.pulls[2], f.appends(3))
		},
		"leave": func(ctx context.Context, f *lockFixture) error { return f.leaveBottom(ctx) },
	}
	type check struct {
		name  string
		write func(context.Context, *lockFixture) error
		held  string
		id    func(*lockFixture) int64
		free  []string
	}
	author := func(f *lockFixture) int64 { return f.author }
	repo := func(f *lockFixture) int64 { return f.repo }
	var checks []check
	for name, write := range stackWriters {
		checks = append(checks,
			check{name + " waits for the author", write, user, author, []string{repositoryFree, stackFree, pullsFree}},
			check{name + " waits for the repository", write, repository, repo, []string{stackFree, pullsFree}})
	}
	accept := func(ctx context.Context, f *lockFixture) error {
		var id int64
		var from, name, to string
		if err := f.db.QueryRowContext(ctx,
			`SELECT t.id, r.owner_name, r.name, u.username FROM repo_transfers t JOIN repositories r ON r.id = t.repo_id JOIN users u ON u.id = t.recipient_id
			 WHERE t.repo_id = $1`, f.repo).Scan(&id, &from, &name, &to); err != nil {
			return err
		}
		return store.NewRepoTransferStore(f.db).Accept(ctx, id, f.author, from, name, to, noMove)
	}
	checks = append(checks,
		check{"moving a repository to the trash waits for who does it", func(ctx context.Context, f *lockFixture) error {
			r, err := store.NewRepoStore(f.db).GetByID(ctx, f.repo)
			if err != nil {
				return err
			}
			return store.NewRepoStore(f.db).Delete(ctx, f.repo, r.OwnerName, f.author, time.Now(), noMove)
		}, user, author, []string{repositoryFree}},
		check{"accepting a transfer waits for the recipient", accept, user, author, []string{repositoryFree, transferFree}},
		check{"accepting a transfer waits for the repository", accept, repository, repo, []string{transferFree}},
		check{"deleting a pull request waits for the repository", func(ctx context.Context, f *lockFixture) error {
			_, _, err := store.NewDeletionStore(f.db).Purge(ctx, f.repo, model.ThreadKindPull, 5, f.owner)
			return err
		}, changedRepository, repo, []string{pullsFree}},
	)
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			f := newLockFixture(t)
			f.insert(t, `INSERT INTO repo_transfers (repo_id, recipient_id, requester_id, expires_at) VALUES ($1, $2, $3, NOW() + INTERVAL '1 day') RETURNING id`,
				f.repo, f.author, f.owner)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			tx, pid := hold(ctx, t, f.db, c.held, c.id(f))
			done := startBlocked(ctx, t, f.db, pid, 1, func(ctx context.Context) error { return c.write(ctx, f) })
			for _, q := range c.free {
				if _, err := tx.ExecContext(ctx, q, f.repo); err != nil {
					t.Errorf("%s: %v", q, err)
					break
				}
			}
			_ = tx.Rollback()
			if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		})
	}
}
