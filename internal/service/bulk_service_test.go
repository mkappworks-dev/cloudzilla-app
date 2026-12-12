package service_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type bulkEnv struct {
	db                      *sql.DB
	svc                     *service.BulkService
	repo, otherRepo         *model.Repository
	owner, reader, assignee model.User
	ownerUN                 string
}

func newBulkEnv(t *testing.T) bulkEnv {
	t.Helper()
	db := testutil.OpenTestDB(t)
	sfx := testutil.UniqueSuffix(t)
	e := bulkEnv{db: db, ownerUN: "testuser_" + sfx}
	ownerID := testutil.SeedUser(t, db, sfx)
	readerID := testutil.SeedUser(t, db, "reader_"+sfx)
	assigneeID := testutil.SeedUser(t, db, "assignee_"+sfx)
	repoStore := store.NewRepoStore(db)
	repoID := testutil.SeedRepo(t, db, ownerID, e.ownerUN, sfx)
	otherID := testutil.SeedRepo(t, db, ownerID, e.ownerUN, "o"+sfx)
	var err error
	if e.repo, err = repoStore.GetByID(t.Context(), repoID); err != nil {
		t.Fatal(err)
	}
	if e.otherRepo, err = repoStore.GetByID(t.Context(), otherID); err != nil {
		t.Fatal(err)
	}
	users := store.NewUserStore(db)
	for id, dst := range map[int64]*model.User{ownerID: &e.owner, readerID: &e.reader, assigneeID: &e.assignee} {
		u, err := users.GetByID(t.Context(), id)
		if err != nil {
			t.Fatal(err)
		}
		*dst = *u
	}
	testutil.Exec(t, db, `INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'reader')`, repoID, readerID)

	repoSvc := service.NewRepoService(repoStore, users, store.NewOrgStore(db), nil, nil, config.GitConfig{})
	issueStore, pullStore := store.NewIssueStore(db), store.NewPullStore(db)
	e.svc = service.NewBulkService(repoSvc, issueStore, pullStore,
		service.NewIssueService(issueStore, repoStore, pullStore, repoSvc).WithEventStore(store.NewIssueEventStore(db)),
		service.NewPullService(pullStore, repoStore, repoSvc),
		service.NewLabelService(store.NewLabelStore(db), repoStore, issueStore, pullStore, store.NewDiscussionStore(db)),
		service.NewAssigneeService(store.NewAssigneeStore(db), repoStore, issueStore, pullStore, users),
		service.NewMilestoneService(store.NewMilestoneStore(db), repoStore),
		service.NewPullEventService(store.NewPullEventStore(db)))
	return e
}

func (e bulkEnv) issue(t *testing.T, repoID int64, number int, state string) int64 {
	t.Helper()
	var id int64
	if err := e.db.QueryRow(`INSERT INTO issues (repo_id, number, author_id, title, state) VALUES ($1, $2, $3, 'i', $4) RETURNING id`, repoID, number, e.owner.ID, state).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e bulkEnv) pull(t *testing.T, repoID int64, number int, state string) int64 {
	t.Helper()
	var id int64
	if err := e.db.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch) VALUES ($1, $2, $3, 'p', $4, 'f', 'main') RETURNING id`, repoID, number, e.owner.ID, state).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e bulkEnv) state(t *testing.T, table string, id int64) string {
	t.Helper()
	var s string
	if err := e.db.QueryRow(`SELECT state FROM `+table+` WHERE id = $1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (e bulkEnv) actor(u model.User) service.BulkActor {
	return service.BulkActor{UserID: u.ID, Username: u.Username}
}

func TestBulkApply_ClosesIssuesAndSkipsForeignAndRedundantItems(t *testing.T) {
	e := newBulkEnv(t)
	ctx := context.Background()
	open1, open2 := e.issue(t, e.repo.ID, 1, "open"), e.issue(t, e.repo.ID, 2, "open")
	already := e.issue(t, e.repo.ID, 3, "closed")
	foreign := e.issue(t, e.otherRepo.ID, 1, "open")

	res, err := e.svc.Apply(ctx, e.repo, e.actor(e.owner), service.BulkRequest{
		Kind: service.BulkIssues, Action: service.BulkClose, IDs: []int64{open1, open2, already, foreign, open1, 999999999},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Updated != 2 || res.Skipped != 3 {
		t.Errorf("updated/skipped = %d/%d, want 2/3", res.Updated, res.Skipped)
	}
	for _, id := range []int64{open1, open2} {
		if got := e.state(t, "issues", id); got != "closed" {
			t.Errorf("issue %d state = %s, want closed", id, got)
		}
	}
	if got := e.state(t, "issues", foreign); got != "open" {
		t.Errorf("an issue of another repository was changed: %s", got)
	}

	res, err = e.svc.Apply(ctx, e.repo, e.actor(e.owner), service.BulkRequest{Kind: service.BulkIssues, Action: service.BulkReopen, IDs: []int64{open1}})
	if err != nil || res.Updated != 1 || e.state(t, "issues", open1) != "open" {
		t.Errorf("reopen: res=%+v err=%v", res, err)
	}
}

func TestBulkApply_RefusesAReaderWithoutTouchingAnything(t *testing.T) {
	e := newBulkEnv(t)
	id := e.issue(t, e.repo.ID, 1, "open")
	_, err := e.svc.Apply(context.Background(), e.repo, e.actor(e.reader), service.BulkRequest{Kind: service.BulkIssues, Action: service.BulkClose, IDs: []int64{id}})
	if !errors.Is(err, service.ErrBulkForbidden) {
		t.Fatalf("err = %v, want ErrBulkForbidden", err)
	}
	if got := e.state(t, "issues", id); got != "open" {
		t.Errorf("state = %s after a refused request", got)
	}
}

func TestBulkApply_CapsTheBatchAndRejectsEmptyOrUnknown(t *testing.T) {
	e := newBulkEnv(t)
	ctx := context.Background()
	many := make([]int64, service.MaxBulkItems+1)
	for i := range many {
		many[i] = int64(i + 1)
	}
	for name, req := range map[string]struct {
		req  service.BulkRequest
		want error
	}{
		"too many":       {service.BulkRequest{Kind: service.BulkIssues, Action: service.BulkClose, IDs: many}, service.ErrBulkTooMany},
		"none":           {service.BulkRequest{Kind: service.BulkIssues, Action: service.BulkClose}, service.ErrBulkNoItems},
		"unknown action": {service.BulkRequest{Kind: service.BulkIssues, Action: "merge", IDs: []int64{1}}, service.ErrBulkInvalid},
		"unknown label":  {service.BulkRequest{Kind: service.BulkIssues, Action: service.BulkAddLabel, IDs: []int64{1}, LabelID: 42}, service.ErrBulkInvalid},
		"no username":    {service.BulkRequest{Kind: service.BulkPulls, Action: service.BulkAssign, IDs: []int64{1}}, service.ErrBulkInvalid},
	} {
		if _, err := e.svc.Apply(ctx, e.repo, e.actor(e.owner), req.req); !errors.Is(err, req.want) {
			t.Errorf("%s: err = %v, want %v", name, err, req.want)
		}
	}
}

func TestBulkApply_LabelAssigneeAndMilestoneOnIssues(t *testing.T) {
	e := newBulkEnv(t)
	ctx := context.Background()
	a, b := e.issue(t, e.repo.ID, 1, "open"), e.issue(t, e.repo.ID, 2, "open")
	var labelID, otherLabel, msID, otherMS int64
	if err := e.db.QueryRow(`INSERT INTO labels (repo_id, name, color) VALUES ($1, 'bug', '#ff0000') RETURNING id`, e.repo.ID).Scan(&labelID); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow(`INSERT INTO labels (repo_id, name, color) VALUES ($1, 'bug', '#ff0000') RETURNING id`, e.otherRepo.ID).Scan(&otherLabel); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow(`INSERT INTO milestones (repo_id, number, title) VALUES ($1, 1, 'v1') RETURNING id`, e.repo.ID).Scan(&msID); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow(`INSERT INTO milestones (repo_id, number, title) VALUES ($1, 1, 'v1') RETURNING id`, e.otherRepo.ID).Scan(&otherMS); err != nil {
		t.Fatal(err)
	}
	count := func(q string, args ...any) int {
		var n int
		if err := e.db.QueryRow(q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	apply := func(r service.BulkRequest) service.BulkResult {
		r.Kind = service.BulkIssues
		r.IDs = []int64{a, b}
		res, err := e.svc.Apply(ctx, e.repo, e.actor(e.owner), r)
		if err != nil {
			t.Fatalf("%s: %v", r.Action, err)
		}
		return res
	}

	if res := apply(service.BulkRequest{Action: service.BulkAddLabel, LabelID: labelID}); res.Updated != 2 {
		t.Errorf("add label: %+v", res)
	}
	if n := count(`SELECT count(*) FROM issue_labels WHERE label_id = $1`, labelID); n != 2 {
		t.Errorf("labelled issues = %d, want 2", n)
	}
	if _, err := e.svc.Apply(ctx, e.repo, e.actor(e.owner), service.BulkRequest{Kind: service.BulkIssues, Action: service.BulkAddLabel, IDs: []int64{a}, LabelID: otherLabel}); !errors.Is(err, service.ErrBulkInvalid) {
		t.Errorf("another repo's label: err = %v, want ErrBulkInvalid", err)
	}
	if res := apply(service.BulkRequest{Action: service.BulkRemoveLabel, LabelID: labelID}); res.Updated != 2 || count(`SELECT count(*) FROM issue_labels WHERE label_id = $1`, labelID) != 0 {
		t.Errorf("remove label: %+v", res)
	}

	if res := apply(service.BulkRequest{Action: service.BulkAssign, Username: e.assignee.Username}); res.Updated != 2 {
		t.Errorf("assign: %+v", res)
	}
	if n := count(`SELECT count(*) FROM issue_assignees WHERE user_id = $1`, e.assignee.ID); n != 2 {
		t.Errorf("assigned issues = %d, want 2", n)
	}
	if res := apply(service.BulkRequest{Action: service.BulkAssign, Username: "nobody_here"}); res.Skipped != 2 {
		t.Errorf("assigning an unknown user: %+v", res)
	}
	if res := apply(service.BulkRequest{Action: service.BulkUnassign, Username: e.assignee.Username}); res.Updated != 2 || count(`SELECT count(*) FROM issue_assignees WHERE user_id = $1`, e.assignee.ID) != 0 {
		t.Errorf("unassign: %+v", res)
	}

	if res := apply(service.BulkRequest{Action: service.BulkMilestone, MilestoneID: &msID}); res.Updated != 2 {
		t.Errorf("set milestone: %+v", res)
	}
	if res := apply(service.BulkRequest{Action: service.BulkMilestone, MilestoneID: &otherMS}); res.Skipped != 2 {
		t.Errorf("another repo's milestone should skip every item: %+v", res)
	}
	if res := apply(service.BulkRequest{Action: service.BulkMilestone}); res.Updated != 2 {
		t.Errorf("clear milestone: %+v", res)
	}
}

func TestBulkApply_PullsCloseWithTimelineEventsAndNeverTouchMerged(t *testing.T) {
	e := newBulkEnv(t)
	ctx := context.Background()
	open, merged := e.pull(t, e.repo.ID, 1, "open"), e.pull(t, e.repo.ID, 2, "merged")
	res, err := e.svc.Apply(ctx, e.repo, e.actor(e.owner), service.BulkRequest{Kind: service.BulkPulls, Action: service.BulkClose, IDs: []int64{open, merged}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Updated != 1 || res.Skipped != 1 {
		t.Errorf("updated/skipped = %d/%d, want 1/1", res.Updated, res.Skipped)
	}
	if e.state(t, "pull_requests", open) != "closed" || e.state(t, "pull_requests", merged) != "merged" {
		t.Errorf("states: open=%s merged=%s", e.state(t, "pull_requests", open), e.state(t, "pull_requests", merged))
	}
	var events int
	if err := e.db.QueryRow(`SELECT count(*) FROM pull_events WHERE pull_id = $1 AND event_type = 'closed'`, open).Scan(&events); err != nil || events != 1 {
		t.Errorf("closed timeline events = %d, %v; want 1", events, err)
	}
	if _, err := e.svc.Apply(ctx, e.repo, e.actor(e.owner), service.BulkRequest{Kind: service.BulkPulls, Action: "merge", IDs: []int64{open}}); !errors.Is(err, service.ErrBulkInvalid) {
		t.Errorf("merge action: err = %v, want ErrBulkInvalid", err)
	}
}
