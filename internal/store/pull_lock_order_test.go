package store_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type pullsFixture struct {
	db                         *sql.DB
	author, actor, owner, repo int64
	milestone, imported, list  int64
	pulls                      []int64
	stack                      int64
	milestones                 *store.MilestoneStore
	lists                      *store.InviteListStore
	stacks                     *store.StackStore
	importedAuthors            *store.ImportedAuthorStore
	users                      *store.UserStore
	pullStore                  *store.PullStore
	addedBranch                []store.PullBefore
}

// Three pull requests from topic into dev, inserted with the highest id first, so that no scan meets them by id.
func newPullsFixture(t *testing.T) *pullsFixture {
	t.Helper()
	db := testutil.OpenTestDB(t)
	f := &pullsFixture{db: db, milestones: store.NewMilestoneStore(db), lists: store.NewInviteListStore(db), stacks: store.NewStackStore(db),
		importedAuthors: store.NewImportedAuthorStore(db), users: store.NewUserStore(db), pullStore: store.NewPullStore(db)}
	suffix := testutil.UniqueSuffix(t)
	f.author, f.actor, f.owner = testutil.SeedUser(t, db, "a"+suffix), testutil.SeedUser(t, db, "c"+suffix), testutil.SeedUser(t, db, "o"+suffix)
	f.repo = testutil.SeedRepo(t, db, f.owner, "testuser_o"+suffix, suffix)
	f.milestone = f.id(t, `INSERT INTO milestones (repo_id, number, title) VALUES ($1, 1, 'm') RETURNING id`, f.repo)
	f.imported = f.id(t, `INSERT INTO imported_authors (repo_id, host, account_id, login, offered_to) VALUES ($1, 'h', '1', 'l', $2) RETURNING id`, f.repo, f.actor)
	f.list = f.id(t, `INSERT INTO invite_lists (repo_id, created_by) VALUES ($1, $2) RETURNING id`, f.repo, f.owner)
	for range 3 {
		f.pulls = append(f.pulls, f.id(t, `SELECT nextval(pg_get_serial_sequence('pull_requests', 'id'))`))
	}
	for i, id := range slices.Backward(f.pulls) {
		testutil.Exec(t, db,
			`INSERT INTO pull_requests (id, repo_id, number, author_id, title, head_branch, base_branch, milestone_id, imported_author_id)
			 OVERRIDING SYSTEM VALUE VALUES ($1, $2, $3, $4, 't', 'topic', 'dev', $5, $6)`, id, f.repo, i+1, f.author, f.milestone, f.imported)
	}
	return f
}

func (f *pullsFixture) id(t *testing.T, query string, args ...any) (id int64) {
	t.Helper()
	if err := f.db.QueryRowContext(context.Background(), query, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f *pullsFixture) stackOf(t *testing.T, at ...int) {
	t.Helper()
	id, err := f.stacks.Create(context.Background(), f.repo, f.members(at...))
	if err != nil {
		t.Fatal(err)
	}
	f.stack = id
}

func (f *pullsFixture) members(at ...int) (out []store.StackAppend) {
	for _, n := range at {
		out = append(out, store.StackAppend{PullID: f.pulls[n]})
	}
	return out
}

func hideOnList(t *testing.T, f *pullsFixture) {
	t.Helper()
	before, err := f.lists.AddBranch(context.Background(), f.repo, "dev", f.list, &f.owner)
	if err != nil {
		t.Fatal(err)
	}
	f.addedBranch = before
}

type pullsWriter struct {
	name  string
	setup func(*testing.T, *pullsFixture)
	write func(context.Context, *pullsFixture) error
}

var (
	deleteMilestone = pullsWriter{"deleting a milestone", nil, func(ctx context.Context, f *pullsFixture) error {
		return f.milestones.Delete(ctx, f.repo, 1)
	}}
	makePrivate = pullsWriter{"making a branch private", nil, func(ctx context.Context, f *pullsFixture) error {
		_, _, err := f.lists.MakePrivate(ctx, f.repo, f.list, f.actor, []string{"dev"}, nil)
		return err
	}}
	addBranch = pullsWriter{"creating a private branch", nil, func(ctx context.Context, f *pullsFixture) error {
		_, err := f.lists.AddBranch(ctx, f.repo, "dev", f.list, &f.actor)
		return err
	}}
	removeBranch = pullsWriter{"taking a private branch back", hideOnList, func(ctx context.Context, f *pullsFixture) error {
		return f.lists.RemoveBranch(ctx, f.repo, "dev", f.addedBranch)
	}}
	makeVisible = pullsWriter{"making a list visible", hideOnList, func(ctx context.Context, f *pullsFixture) error {
		_, err := f.lists.MakeVisible(ctx, f.list)
		return err
	}}
	claimName = pullsWriter{"claiming an imported name", nil, func(ctx context.Context, f *pullsFixture) error {
		_, err := f.importedAuthors.Claim(ctx, f.imported, f.actor)
		return err
	}}
	undoClaim = pullsWriter{"undoing a claim", func(t *testing.T, f *pullsFixture) {
		if err := claimName.write(context.Background(), f); err != nil {
			t.Fatal(err)
		}
	}, func(ctx context.Context, f *pullsFixture) error {
		_, err := f.importedAuthors.Undo(ctx, f.imported, f.actor)
		return err
	}}
	pushHead = pullsWriter{"pushing to the head branch", nil, func(ctx context.Context, f *pullsFixture) error {
		return f.pullStore.UpdateHeadSHAByBranch(ctx, f.repo, "topic", "abc")
	}}
	closeFromHead = pullsWriter{"deleting the fork's branch", func(t *testing.T, f *pullsFixture) {
		suffix := testutil.UniqueSuffix(t)
		fork := testutil.SeedRepo(t, f.db, f.author, "testuser_a"+suffix, suffix)
		testutil.Exec(t, f.db, `UPDATE pull_requests SET head_repo_id = $2 WHERE repo_id = $1`, f.repo, fork)
	}, func(ctx context.Context, f *pullsFixture) error {
		var fork int64
		if err := f.db.QueryRowContext(ctx, `SELECT head_repo_id FROM pull_requests WHERE id = $1`, f.pulls[0]).Scan(&fork); err != nil {
			return err
		}
		_, err := f.pullStore.CloseFromHead(ctx, fork, "topic", "gone", f.author, []int64{})
		return err
	}}
	deleteAuthor = pullsWriter{"deleting the author", nil, func(ctx context.Context, f *pullsFixture) error {
		_, err := f.users.DeleteWithOwnedRepos(ctx, f.author, nil)
		return err
	}}
	createStack = pullsWriter{"creating a stack", nil, func(ctx context.Context, f *pullsFixture) error {
		_, err := f.stacks.Create(ctx, f.repo, f.members(2, 1, 0))
		return err
	}}
	leaveStack = pullsWriter{"leaving a stack", func(t *testing.T, f *pullsFixture) { f.stackOf(t, 2, 1, 0) }, func(ctx context.Context, f *pullsFixture) error {
		_, err := f.stacks.Leave(ctx, f.stack, f.pulls[2:], f.pulls[1], "main")
		return err
	}}
)

func prepared(t *testing.T, w pullsWriter) (*pullsFixture, context.Context) {
	t.Helper()
	f := newPullsFixture(t)
	if w.setup != nil {
		w.setup(t, f)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return f, ctx
}

func TestPullLocks_AreTakenByID(t *testing.T) {
	t.Parallel()
	for _, w := range []pullsWriter{deleteMilestone, makePrivate, addBranch, removeBranch, makeVisible, claimName, undoClaim, pushHead, closeFromHead,
		deleteAuthor, createStack, leaveStack} {
		t.Run(w.name, func(t *testing.T) {
			f, ctx := prepared(t, w)
			tx, pid := hold(ctx, t, f.db, `SELECT 1 FROM pull_requests WHERE id = $1 FOR UPDATE`, f.pulls[0])
			done := startBlocked(ctx, t, f.db, pid, 1, func(ctx context.Context) error { return w.write(ctx, f) })
			if _, err := tx.ExecContext(ctx, `SELECT 1 FROM pull_requests WHERE id = ANY($1) FOR UPDATE NOWAIT`, f.pulls[1:]); err != nil {
				t.Errorf("waits for the first pull request and holds a later one: %v", err)
			}
			_ = tx.Rollback()
			if err := <-done; err != nil {
				t.Error(err)
			}
		})
	}
}

func TestPullWriters_DuringAStackChange(t *testing.T) {
	t.Parallel()
	for _, w := range []pullsWriter{deleteMilestone, makePrivate, addBranch, makeVisible, claimName, pushHead, closeFromHead} {
		t.Run(w.name, func(t *testing.T) {
			f, ctx := prepared(t, w)
			f.stackOf(t, 0, 1, 2)
			// Joining the Stack rewrote the rows by id. A new title changes an index, so this puts the highest first again.
			for _, id := range slices.Backward(f.pulls) {
				testutil.Exec(t, f.db, `UPDATE pull_requests SET title = 'again' WHERE id = $1`, id)
			}
			middle, pid := hold(ctx, t, f.db, `SELECT 1 FROM pull_requests WHERE id = $1 FOR UPDATE`, f.pulls[1])
			left := startBlocked(ctx, t, f.db, pid, 1, func(ctx context.Context) error {
				_, err := f.stacks.Leave(ctx, f.stack, f.pulls[:1], f.pulls[1], "main")
				return err
			})
			wrote := startBlocked(ctx, t, f.db, pid, 2, func(ctx context.Context) error { return w.write(ctx, f) })
			_ = middle.Rollback()
			if err := <-left; err != nil {
				t.Errorf("leave: %v", err)
			}
			if err := <-wrote; err != nil {
				t.Errorf("%s: %v", w.name, err)
			}
		})
	}
}

func TestPullWriters_WaitHoldingNothingThatComesLater(t *testing.T) {
	t.Parallel()
	const (
		user           = `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`
		repository     = `SELECT 1 FROM repositories WHERE id = $1 FOR UPDATE`
		repositoryFree = `SELECT 1 FROM repositories WHERE id = $1 FOR UPDATE NOWAIT`
		pullsFree      = `SELECT 1 FROM pull_requests WHERE repo_id = $1 FOR UPDATE NOWAIT`
		branchesFree   = `SELECT 1 FROM private_branches WHERE repo_id = $1 FOR UPDATE NOWAIT`
		listsFree      = `SELECT 1 FROM invite_lists WHERE repo_id = $1 FOR UPDATE NOWAIT`
		milestonesFree = `SELECT 1 FROM milestones WHERE repo_id = $1 FOR UPDATE NOWAIT`
		importedFree   = `SELECT 1 FROM imported_authors WHERE repo_id = $1 FOR UPDATE NOWAIT`
	)
	arm := pullsWriter{"arming auto-merge", nil, func(ctx context.Context, f *pullsFixture) error {
		return f.pullStore.SetAutoMerge(ctx, f.pulls[0], true, "squash", &f.actor, nil, "")
	}}
	for _, c := range []struct {
		pullsWriter
		held string
		free []string
	}{
		{arm, user, []string{pullsFree}},
		{claimName, user, []string{repositoryFree, importedFree, pullsFree}},
		{undoClaim, user, []string{repositoryFree, importedFree, pullsFree}},
		{makePrivate, user, []string{repositoryFree, listsFree, pullsFree}},
		{addBranch, user, []string{repositoryFree, listsFree, pullsFree}},
		{claimName, repository, []string{importedFree, pullsFree}},
		{makePrivate, repository, []string{listsFree, pullsFree}},
		{addBranch, repository, []string{listsFree, pullsFree}},
		{removeBranch, repository, []string{branchesFree, pullsFree}},
		{makeVisible, repository, []string{branchesFree, pullsFree}},
		{deleteMilestone, repository, []string{milestonesFree, pullsFree}},
	} {
		what := map[string]string{user: "the user", repository: "the repository"}[c.held]
		t.Run(c.name+" waits for "+what, func(t *testing.T) {
			f, ctx := prepared(t, c.pullsWriter)
			tx, pid := hold(ctx, t, f.db, c.held, map[string]int64{user: f.actor, repository: f.repo}[c.held])
			done := startBlocked(ctx, t, f.db, pid, 1, func(ctx context.Context) error { return c.write(ctx, f) })
			for _, q := range c.free {
				if _, err := tx.ExecContext(ctx, q, f.repo); err != nil {
					t.Errorf("%s: %v", q, err)
					break
				}
			}
			_ = tx.Rollback()
			if err := <-done; err != nil {
				t.Error(err)
			}
		})
	}
}

func TestAccountDeletion_DuringAChangeByTheUser(t *testing.T) {
	t.Parallel()
	claimedEvent := func(t *testing.T, f *pullsFixture) string {
		testutil.Exec(t, f.db, `INSERT INTO pull_events (pull_id, actor_id, actor_name, event_type, imported_author_id) VALUES ($1, $2, 'x', 'closed', $3)`,
			f.pulls[0], f.actor, f.imported)
		return `SELECT 1 FROM pull_events WHERE actor_id = $1 FOR UPDATE`
	}
	requestedReview := func(t *testing.T, f *pullsFixture) string {
		testutil.Exec(t, f.db, `INSERT INTO pull_reviews (repo_id, pull_id, author_id, author_name, state) VALUES ($3, $1, $2, 'x', 'requested')`, f.pulls[0], f.actor, f.repo)
		return `SELECT 1 FROM pull_reviews WHERE author_id = $1 FOR UPDATE`
	}
	arm := func(ctx context.Context, f *pullsFixture) error {
		return f.pullStore.SetAutoMerge(ctx, f.pulls[0], true, "squash", &f.actor, nil, "")
	}
	for _, c := range []struct {
		name  string
		setup func(*testing.T, *pullsFixture)
		// What the deletion stops at, holding the user.
		stop   func(*testing.T, *pullsFixture) string
		write  func(context.Context, *pullsFixture) error
		expect func(error) bool
	}{
		{"arming auto-merge on their own pull request", func(t *testing.T, f *pullsFixture) {
			testutil.Exec(t, f.db, `UPDATE pull_requests SET author_id = $2 WHERE id = $1`, f.pulls[0], f.actor)
		}, requestedReview, arm, func(err error) bool {
			var pg *pgconn.PgError
			return errors.As(err, &pg) && pg.Code == "23503"
		}},
		{claimName.name, nil, requestedReview, claimName.write, func(err error) bool { return errors.Is(err, store.ErrImportedNameNotOffered) }},
		{undoClaim.name, undoClaim.setup, claimedEvent, undoClaim.write, func(err error) bool { return errors.Is(err, store.ErrImportedNameNotOffered) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, ctx := prepared(t, pullsWriter{setup: c.setup})
			stop, pid := hold(ctx, t, f.db, c.stop(t, f), f.actor)
			deleted := startBlocked(ctx, t, f.db, pid, 1, func(ctx context.Context) error {
				_, err := f.users.DeleteWithOwnedRepos(ctx, f.actor, nil)
				return err
			})
			wrote := startBlocked(ctx, t, f.db, pid, 2, func(ctx context.Context) error { return c.write(ctx, f) })
			_ = stop.Rollback()
			if err := <-deleted; err != nil {
				t.Errorf("delete: %v", err)
			}
			if err := <-wrote; !c.expect(err) {
				t.Errorf("%s = %v", c.name, err)
			}
		})
	}
}

func TestPrivacyChange_SeesAPullRequestAsItIsOnceUnlocked(t *testing.T) {
	t.Parallel()
	listsOf := func(t *testing.T, f *pullsFixture, id int64) (head, base int64) {
		t.Helper()
		if err := f.db.QueryRow(`SELECT COALESCE(head_list_id, 0), COALESCE(base_list_id, 0) FROM pull_requests WHERE id = $1`, id).Scan(&head, &base); err != nil {
			t.Fatal(err)
		}
		return head, base
	}
	for _, c := range []struct {
		pullsWriter
		meanwhile string
		// The base list of the changed pull request and of the others, where 1 is the list and 2 another one.
		changed, others int
	}{
		{makePrivate, `UPDATE pull_requests SET base_branch = 'elsewhere' WHERE id = $1 AND $2 > 0`, 0, 1},
		{makePrivate, `UPDATE pull_requests SET base_list_id = $2 WHERE id = $1`, 2, 1},
		{makeVisible, `UPDATE pull_requests SET state = 'closed' WHERE id = $1 AND $2 > 0`, 1, 0},
		{makeVisible, `UPDATE pull_requests SET base_list_id = $2 WHERE id = $1`, 2, 0},
	} {
		t.Run(c.name+" during "+c.meanwhile, func(t *testing.T) {
			f, ctx := prepared(t, c.pullsWriter)
			other := f.id(t, `INSERT INTO invite_lists (repo_id, created_by) VALUES ($1, $2) RETURNING id`, f.repo, f.owner)
			tx, pid := hold(ctx, t, f.db, c.meanwhile, f.pulls[1], other)
			done := startBlocked(ctx, t, f.db, pid, 1, func(ctx context.Context) error { return c.write(ctx, f) })
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			want := []int64{0, f.list, other}
			for i, id := range f.pulls {
				n := c.others
				if i == 1 {
					n = c.changed
				}
				if head, base := listsOf(t, f, id); head != 0 || base != want[n] {
					t.Errorf("pull request %d is on lists %d and %d, want 0 and %d", i, head, base, want[n])
				}
			}
		})
	}
}
