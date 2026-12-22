package store_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// notifAccess is one private repository, offered to no one, and a user with no access to it yet.
type notifAccess struct {
	t                *testing.T
	db               *sql.DB
	ns               *store.NotificationStore
	ownerID, userID  int64
	repoID, otherID  int64
	owner, repo, sfx string
}

func newNotifAccess(t *testing.T) *notifAccess {
	t.Helper()
	db := testutil.OpenTestDB(t)
	sfx := testutil.UniqueSuffix(t)
	e := &notifAccess{t: t, db: db, ns: store.NewNotificationStore(db), sfx: sfx, owner: "testuser_" + sfx, repo: "testrepo_" + sfx}
	e.ownerID = testutil.SeedUser(t, db, sfx)
	e.userID = testutil.SeedUser(t, db, "reader_"+sfx)
	e.repoID = testutil.SeedRepo(t, db, e.ownerID, e.owner, sfx)
	e.otherID = testutil.SeedRepo(t, db, e.ownerID, e.owner, "other_"+sfx)
	e.exec(`UPDATE repositories SET private = true WHERE id = $1`, e.repoID)
	return e
}

func (e *notifAccess) exec(q string, args ...any) {
	e.t.Helper()
	testutil.Exec(e.t, e.db, q, args...)
}

// org moves the repository to a new organization and returns its id.
func (e *notifAccess) org() int64 {
	e.t.Helper()
	var id int64
	if err := e.db.QueryRow(`INSERT INTO organizations (name) VALUES ($1) RETURNING id`, "org_"+e.sfx).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	testutil.DeleteOrgOnCleanup(e.t, e.db, id)
	e.exec(`UPDATE repositories SET org_id = $1, owner_id = NULL WHERE id = $2`, id, e.repoID)
	return id
}

func (e *notifAccess) notify(typ model.NotificationType, kind string, subject int64) int64 {
	e.t.Helper()
	n := makeNotif(e.userID, e.ownerID, e.repoID, e.owner, e.repo)
	n.Type, n.SubjectKind, n.SubjectID, n.SubjectTitle = typ, kind, subject, "Rotate the access key"
	if err := e.ns.Create(context.Background(), n); err != nil {
		e.t.Fatalf("Create: %v", err)
	}
	return n.ID
}

// check asserts that every inbox read shows exactly the unread rows in want, and that the Repository menu lists the
// repository only when repoListed.
func (e *notifAccess) check(when string, repoListed bool, want ...int64) {
	e.t.Helper()
	ctx := context.Background()
	slices.Sort(want)
	same := func(read string, got []int64, err error) {
		e.t.Helper()
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			e.t.Errorf("%s: %s = %v, %v; want %v", when, read, got, err, want)
		}
	}
	var ids []int64
	list, err := e.ns.ListByUser(ctx, e.userID)
	for _, n := range list {
		ids = append(ids, n.ID)
	}
	same("ListByUser", ids, err)

	ids = nil
	page, err := e.ns.ListThreadPage(ctx, e.userID, store.NotifFilter{}, 50, 0)
	for _, g := range page {
		ids = append(ids, g.ID)
	}
	same("ListThreadPage", ids, err)

	ids, err = e.ns.ThreadHeadIDs(ctx, e.userID, store.NotifFilter{})
	same("ThreadHeadIDs", ids, err)

	for _, state := range []string{store.NotifFilterInbox, store.NotifFilterUnread} {
		if n, err := e.ns.CountThreads(ctx, e.userID, store.NotifFilter{State: state}); err != nil || n != len(want) {
			e.t.Errorf("%s: CountThreads(%s) = %d, %v; want %d", when, state, n, err, len(want))
		}
	}
	if n, err := e.ns.CountUnread(ctx, e.userID); err != nil || n != len(want) {
		e.t.Errorf("%s: CountUnread = %d, %v; want %d", when, n, err, len(want))
	}
	repos, err := e.ns.Repos(ctx, e.userID, 10)
	if err != nil || slices.Contains(repos, e.owner+"/"+e.repo) != repoListed {
		e.t.Errorf("%s: Repos = %v, %v; want the repository listed: %v", when, repos, err, repoListed)
	}
}

func TestNotificationStore_InboxFollowsRepoAccess(t *testing.T) {
	for _, tc := range []struct {
		name string
		// setup returns the statements, each taking no arguments, that give the user access and take it away.
		setup func(e *notifAccess) (grant, revoke func())
	}{
		{"collaborator", func(e *notifAccess) (func(), func()) {
			return func() {
					e.exec(`INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'reader')`, e.repoID, e.userID)
				}, func() {
					e.exec(`DELETE FROM permissions WHERE repo_id = $1 AND user_id = $2`, e.repoID, e.userID)
				}
		}},
		{"team member", func(e *notifAccess) (func(), func()) {
			teamID := e.team(e.org())
			e.exec(`INSERT INTO team_repos (team_id, repo_id, role) VALUES ($1, $2, 'reader')`, teamID, e.repoID)
			return func() { e.exec(`INSERT INTO team_members (team_id, user_id) VALUES ($1, $2)`, teamID, e.userID) },
				func() { e.exec(`DELETE FROM team_members WHERE team_id = $1 AND user_id = $2`, teamID, e.userID) }
		}},
		{"team grant", func(e *notifAccess) (func(), func()) {
			teamID := e.team(e.org())
			e.exec(`INSERT INTO team_members (team_id, user_id) VALUES ($1, $2)`, teamID, e.userID)
			return func() {
					e.exec(`INSERT INTO team_repos (team_id, repo_id, role) VALUES ($1, $2, 'reader')`, teamID, e.repoID)
				}, func() {
					e.exec(`DELETE FROM team_repos WHERE team_id = $1`, teamID)
				}
		}},
		{"org owner removed", func(e *notifAccess) (func(), func()) {
			orgID := e.org()
			return func() {
					e.exec(`INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'owner')`, orgID, e.userID)
				}, func() {
					e.exec(`DELETE FROM org_members WHERE org_id = $1 AND user_id = $2`, orgID, e.userID)
				}
		}},
		{"org owner demoted", func(e *notifAccess) (func(), func()) {
			orgID := e.org()
			e.exec(`INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'member')`, orgID, e.userID)
			return func() {
					e.exec(`UPDATE org_members SET role = 'owner' WHERE org_id = $1 AND user_id = $2`, orgID, e.userID)
				},
				func() {
					e.exec(`UPDATE org_members SET role = 'member' WHERE org_id = $1 AND user_id = $2`, orgID, e.userID)
				}
		}},
		{"repository made private", func(e *notifAccess) (func(), func()) {
			return func() { e.exec(`UPDATE repositories SET private = false WHERE id = $1`, e.repoID) },
				func() { e.exec(`UPDATE repositories SET private = true WHERE id = $1`, e.repoID) }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newNotifAccess(t)
			grant, revoke := tc.setup(e)
			grant()
			issue := e.notify(model.NotifIssueComment, model.ThreadKindIssue, 1)
			pull := e.notify(model.NotifPRComment, model.ThreadKindPull, 2)
			failed := e.notify(model.NotifRunFailed, "", 3)
			e.check("with access", true, issue, pull, failed)
			revoke()
			e.check("after losing access", false)
			grant()
			e.check("after getting access back", true, issue, pull, failed)
		})
	}
}

func (e *notifAccess) team(orgID int64) int64 {
	e.t.Helper()
	var id int64
	if err := e.db.QueryRow(`INSERT INTO teams (org_id, name, slug) VALUES ($1, 'core', 'core') RETURNING id`, orgID).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func TestNotificationStore_InboxHidesOnlyTheLostRepository(t *testing.T) {
	e := newNotifAccess(t)
	ctx := context.Background()
	e.notify(model.NotifIssueComment, model.ThreadKindIssue, 1)
	other := makeNotif(e.userID, e.ownerID, e.otherID, e.owner, "testrepo_other_"+e.sfx)
	followed := &model.Notification{UserID: e.userID, ActorID: e.ownerID, ActorName: "fan", Type: model.NotifFollowed, SubjectID: e.ownerID}
	for _, n := range []*model.Notification{other, followed} {
		if err := e.ns.Create(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	e.check("one unreadable repository", false, other.ID, followed.ID)
	repos, err := e.ns.Repos(ctx, e.userID, 1)
	if err != nil || !slices.Equal(repos, []string{e.owner + "/testrepo_other_" + e.sfx}) {
		t.Errorf("Repos limited to 1 = %v, %v; want the readable repository, not a slot spent on the hidden one", repos, err)
	}
}

func TestNotificationStore_InboxShowsATransferWhileItIsOffered(t *testing.T) {
	e := newNotifAccess(t)
	var transferID int64
	if err := e.db.QueryRow(
		`INSERT INTO repo_transfers (repo_id, requester_id, recipient_id, expires_at) VALUES ($1, $2, $3, NOW() + INTERVAL '1 day') RETURNING id`,
		e.repoID, e.ownerID, e.userID).Scan(&transferID); err != nil {
		t.Fatal(err)
	}
	offer := e.notify(model.NotifRepoTransfer, "", transferID)
	e.notify(model.NotifRepoTransfer, "", transferID+1_000_000)
	e.check("offered", true, offer)

	e.exec(`UPDATE repo_transfers SET expires_at = NOW() - INTERVAL '1 hour' WHERE id = $1`, transferID)
	e.check("expired", false)

	e.exec(`DELETE FROM repo_transfers WHERE id = $1`, transferID)
	e.exec(`UPDATE repositories SET owner_id = $1 WHERE id = $2`, e.userID, e.repoID)
	if n, err := e.ns.CountUnread(context.Background(), e.userID); err != nil || n != 2 {
		t.Errorf("accepted: CountUnread = %d, %v; want both, since the recipient now owns the repository", n, err)
	}
}

func TestNotificationStore_InboxKeepsARevokedTokenAfterAccessIsLost(t *testing.T) {
	e := newNotifAccess(t)
	revoked := e.notify(model.NotifTokenRevoked, "", 7)
	e.notify(model.NotifSecretAlert, "", 1)
	e.check("no access", true, revoked)
	digest, err := e.ns.ListUnreadReadable(context.Background(), e.userID)
	if err != nil || len(digest) != 0 {
		t.Errorf("ListUnreadReadable = %d rows, %v; want the digest to leave it out", len(digest), err)
	}
}

// A stale page can still send the ids of rows hidden since it loaded.
func TestNotificationStore_BulkActionsSkipHiddenRows(t *testing.T) {
	ctx := context.Background()
	e := newNotifAccess(t)
	grant := func() {
		e.exec(`INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'reader')`, e.repoID, e.userID)
	}
	revoke := func() { e.exec(`DELETE FROM permissions WHERE repo_id = $1`, e.repoID) }
	unread := e.notify(model.NotifIssueComment, model.ThreadKindIssue, 1)
	read := e.notify(model.NotifIssueComment, model.ThreadKindIssue, 2)
	saved := e.notify(model.NotifPRComment, model.ThreadKindPull, 3)
	grant()
	if err := e.ns.MarkRead(ctx, read, e.userID); err != nil {
		t.Fatal(err)
	}
	if err := e.ns.SaveThreads(ctx, e.userID, []int64{saved}); err != nil {
		t.Fatal(err)
	}
	revoke()

	ids := []int64{unread, read, saved}
	if threads, err := e.ns.ThreadsOf(ctx, e.userID, ids); err != nil || len(threads) != 0 {
		t.Errorf("ThreadsOf = %v, %v; want none", threads, err)
	}
	for name, act := range map[string]func() error{
		"MarkRead":        func() error { return e.ns.MarkRead(ctx, unread, e.userID) },
		"MarkAllRead":     func() error { return e.ns.MarkAllRead(ctx, e.userID) },
		"MarkDone":        func() error { return e.ns.MarkDone(ctx, e.userID, ids) },
		"MarkUnread":      func() error { return e.ns.MarkUnread(ctx, e.userID, ids) },
		"MarkThreadsRead": func() error { return e.ns.MarkThreadsRead(ctx, e.userID, ids) },
		"SaveThreads":     func() error { return e.ns.SaveThreads(ctx, e.userID, ids) },
		"UnsaveThreads":   func() error { return e.ns.UnsaveThreads(ctx, e.userID, ids) },
	} {
		if err := act(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		grant()
		for state, want := range map[string][]int64{
			store.NotifFilterUnread: {unread, saved}, store.NotifFilterRead: {read}, store.NotifFilterSaved: {saved},
		} {
			got, err := e.ns.ThreadHeadIDs(ctx, e.userID, store.NotifFilter{State: state})
			slices.Sort(got)
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("after %s on hidden rows, %s = %v, %v; want %v", name, state, got, err, want)
			}
		}
		revoke()
	}
}
