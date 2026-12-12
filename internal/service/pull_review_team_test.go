package service_test

// Requires TEST_DATABASE_DSN and skips otherwise.

import (
	"context"
	"errors"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type teamReviewEnv struct {
	*grantEnv
	reviews *service.PullReviewService
	notifs  *service.NotificationService
}

func newTeamReviewEnv(t *testing.T) *teamReviewEnv {
	t.Helper()
	e := &teamReviewEnv{grantEnv: newGrantEnv(t)}
	testutil.Exec(t, e.db, `INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
		VALUES ($1, 1, $2, 'p', 'open', 'feature', 'main')`, e.private.ID, e.ownerID)
	watches := store.NewWatchStore(e.db)
	userStore := store.NewUserStore(e.db)
	userSvc := service.NewUserService(userStore, config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"})
	e.notifs = service.NewNotificationService(store.NewNotificationStore(e.db), watches, e.repos, service.NewEmailService(config.SMTPConfig{}), userSvc)
	e.reviews = service.NewPullReviewService(store.NewPullReviewStore(e.db), store.NewPullStore(e.db), store.NewRepoStore(e.db), nil).
		WithTeams(store.NewTeamStore(e.db)).WithNotifications(e.notifs, nil)
	return e
}

func (e *teamReviewEnv) notified(t *testing.T, userID int64) int {
	t.Helper()
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id=$1 AND type=$2`, userID, string(model.NotifReviewRequested)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRequestTeams_StoresTheRequestAndNotifiesMembersOnce(t *testing.T) {
	e := newTeamReviewEnv(t)
	ctx := context.Background()
	m1, m2 := e.member(t), e.member(t)
	slug := e.team(t, e.private, model.RoleWriter, m1, m2, e.ownerID)

	for range 2 {
		if err := e.reviews.RequestTeams(ctx, e.orgName, e.private.Name, 1, m1, "m1", []string{slug}); err != nil {
			t.Fatal(err)
		}
	}

	if got := e.notified(t, m2); got != 1 {
		t.Errorf("member got %d review_requested notifications, want 1 (a repeat request is not news)", got)
	}
	if got := e.notified(t, m1); got != 0 {
		t.Errorf("the requesting member got %d notifications, want 0", got)
	}
	if got := e.notified(t, e.ownerID); got != 0 {
		t.Errorf("the pull request's author got %d notifications, want 0", got)
	}
	var pullID int64
	if err := e.db.QueryRow(`SELECT id FROM pull_requests WHERE repo_id=$1 AND number=1`, e.private.ID).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	reqs, err := e.reviews.ListTeamRequests(ctx, pullID)
	if err != nil || len(reqs) != 1 || reqs[0].Slug != slug || reqs[0].Reviewed {
		t.Fatalf("requests = %+v, %v; want one unreviewed request for %s", reqs, err, slug)
	}

	if _, err := e.reviews.SubmitReview(ctx, e.orgName, e.private.Name, 1, m2, "m2", "commented", "looks fine", ""); err != nil {
		t.Fatal(err)
	}
	if reqs, _ = e.reviews.ListTeamRequests(ctx, pullID); !reqs[0].Reviewed {
		t.Error("a member's review did not satisfy the team request")
	}

	if err := e.reviews.WithdrawTeam(ctx, e.orgName, e.private.Name, 1, slug); err != nil {
		t.Fatal(err)
	}
	if reqs, _ = e.reviews.ListTeamRequests(ctx, pullID); len(reqs) != 0 {
		t.Errorf("requests after withdrawal = %+v", reqs)
	}
}

func TestRequestTeams_RefusesATeamWithoutWriteAccessToTheRepo(t *testing.T) {
	e := newTeamReviewEnv(t)
	m := e.member(t)
	noAccess := e.team(t, e.private, "", m)
	readOnly := e.team(t, e.private, model.RoleReader, m)
	otherRepo := e.team(t, e.public, model.RoleWriter, m)

	for name, slug := range map[string]string{"no grant": noAccess, "reader": readOnly, "grant on another repo": otherRepo, "unknown": "nope"} {
		err := e.reviews.RequestTeams(context.Background(), e.orgName, e.private.Name, 1, e.ownerID, "owner", []string{slug})
		if !errors.Is(err, service.ErrTeamNotRequestable) {
			t.Errorf("%s: err = %v, want ErrTeamNotRequestable", name, err)
		}
	}
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM pull_review_requested_teams`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d requests stored by refused calls", n)
	}
	if got := e.notified(t, m); got != 0 {
		t.Errorf("member notified %d times by refused calls", got)
	}
}

func TestRequestTeams_AFailingTeamStoresNone(t *testing.T) {
	e := newTeamReviewEnv(t)
	m := e.member(t)
	ok := e.team(t, e.private, model.RoleWriter, m)

	err := e.reviews.RequestTeams(context.Background(), e.orgName, e.private.Name, 1, e.ownerID, "owner", []string{ok, "nope"})
	if !errors.Is(err, service.ErrTeamNotRequestable) {
		t.Fatalf("err = %v", err)
	}
	if got := e.notified(t, m); got != 0 {
		t.Errorf("member notified %d times although the call failed", got)
	}
}

func TestListAssignable_IncludesTeamWritersAndOrgOwnersNotReaders(t *testing.T) {
	e := newGrantEnv(t)
	writer, admin, reader, direct, both := e.member(t), e.member(t), e.member(t), e.member(t), e.member(t)
	e.team(t, e.private, model.RoleWriter, writer, both)
	e.team(t, e.private, model.RoleAdmin, admin)
	e.team(t, e.private, model.RoleReader, reader)
	e.direct(t, e.private, direct, model.RoleReader)
	e.direct(t, e.private, both, model.RoleWriter)

	perms, err := e.repos.ListAssignable(context.Background(), e.private)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]model.Role{}
	for _, p := range perms {
		if _, dup := got[p.UserID]; dup {
			t.Errorf("user %d listed twice", p.UserID)
		}
		got[p.UserID] = model.Role(p.Role)
	}
	for _, id := range []int64{writer, admin, direct, both, e.ownerID} {
		if _, ok := got[id]; !ok {
			t.Errorf("user %d missing from the picker", id)
		}
	}
	if _, ok := got[reader]; ok {
		t.Error("a read-only team member is offered as assignee or reviewer")
	}
	if got[both] != model.RoleWriter {
		t.Errorf("duplicate user's role = %q, want writer", got[both])
	}
	for _, p := range perms {
		if p.Username == "" {
			t.Errorf("user %d has no username", p.UserID)
		}
	}
}

func TestTeamRequest_AwaitsMembersUntilOneReviews(t *testing.T) {
	e := newTeamReviewEnv(t)
	ctx := context.Background()
	m1, m2 := e.member(t), e.member(t)
	slug := e.team(t, e.private, model.RoleWriter, m1, m2, e.ownerID)
	if err := e.reviews.RequestTeams(ctx, e.orgName, e.private.Name, 1, e.ownerID, "owner", []string{slug}); err != nil {
		t.Fatal(err)
	}
	rs := store.NewPullReviewStore(e.db)

	ids, err := rs.ListPullIDsAwaitingReviewer(ctx, m1)
	if err != nil || len(ids) != 1 {
		t.Fatalf("awaiting for member = %v, %v; want the one pull", ids, err)
	}
	if ids, _ = rs.ListPullIDsAwaitingReviewer(ctx, e.ownerID); len(ids) != 0 {
		t.Errorf("the pull's author awaits their own pull: %v", ids)
	}
	if _, err := e.reviews.SubmitReview(ctx, e.orgName, e.private.Name, 1, m2, "m2", "commented", "x", ""); err != nil {
		t.Fatal(err)
	}
	if ids, _ = rs.ListPullIDsAwaitingReviewer(ctx, m1); len(ids) != 0 {
		t.Errorf("a colleague's review left the request awaiting: %v", ids)
	}
	if m, err := rs.ListReviewRequestsForReviewer(ctx, m1); err != nil || len(m) != 0 {
		t.Errorf("requests for reviewer = %v, %v; want none", m, err)
	}
}

func TestRequestOwnerTeams_RequestsOnlyTheOrgTeamsThatCanReview(t *testing.T) {
	e := newTeamReviewEnv(t)
	ctx := context.Background()
	m := e.member(t)
	backend := e.team(t, e.private, model.RoleWriter, m)
	readers := e.team(t, e.private, model.RoleReader, m)

	e.reviews.RequestOwnerTeams(ctx, e.orgName, e.private.Name, 1, e.ownerID, "owner",
		[]string{e.orgName + "/" + backend, e.orgName + "/" + readers, "otherorg/" + backend, "alice", e.orgName + "/nope"})

	var pullID int64
	if err := e.db.QueryRow(`SELECT id FROM pull_requests WHERE repo_id=$1 AND number=1`, e.private.ID).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	reqs, err := e.reviews.ListTeamRequests(ctx, pullID)
	if err != nil || len(reqs) != 1 || reqs[0].Slug != backend {
		t.Fatalf("requests = %+v, %v; want only %s", reqs, err, backend)
	}
	if got := e.notified(t, m); got != 1 {
		t.Errorf("member notified %d times, want 1", got)
	}
}
