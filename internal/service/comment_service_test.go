package service_test

// Integration tests for CommentService. All tests require TEST_DATABASE_DSN and skip otherwise.

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// newCommentSvc builds a CommentService backed by the test database and seeds an issue
// for use in comment tests. Returns the service, the repo model, and the seeded issue.
func newCommentSvc(t *testing.T) (*service.CommentService, model.Repository, model.Issue) {
	t.Helper()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, ownerID, ownerName, suffix)

	userSvc := service.NewUserService(store.NewUserStore(db), config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"})
	emailSvc := service.NewEmailService(config.SMTPConfig{})
	repoSvc := service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{})
	notifSvc := service.NewNotificationService(
		store.NewNotificationStore(db),
		store.NewWatchStore(db),
		repoSvc,
		emailSvc,
		userSvc,
	)
	svc := service.NewCommentService(
		store.NewCommentStore(db),
		store.NewMentionStore(db),
		store.NewIssueStore(db),
		store.NewPullStore(db),
		userSvc,
		notifSvc,
		repoSvc,
	)

	repo := model.Repository{
		ID:        repoID,
		Name:      "testrepo_" + suffix,
		OwnerName: ownerName,
	}

	// Seed an issue row directly for use as the comment parent.
	issueStore := store.NewIssueStore(db)
	issue := &model.Issue{
		RepoID:     repoID,
		AuthorID:   ownerID,
		Title:      "Comment test issue",
		Body:       "body",
		State:      model.IssueStateOpen,
		Visibility: "public",
	}
	if err := issueStore.Create(context.Background(), issue); err != nil {
		t.Fatalf("seed issue: %v", err)
	}

	return svc, repo, *issue
}

// TestCommentService_CreateForIssue_AssignsID verifies that CreateForIssue inserts a
// comment and returns it with a non-zero ID.
func TestCommentService_CreateForIssue_AssignsID(t *testing.T) {
	svc, repo, issue := newCommentSvc(t)
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	authorID := testutil.SeedUser(t, db, suffix)

	c, err := svc.CreateForIssue(context.Background(), repo, issue.ID, issue.Number, authorID, "testuser_"+suffix, "great issue!")
	if err != nil {
		t.Fatalf("CreateForIssue: %v", err)
	}
	if c.ID == 0 {
		t.Error("CreateForIssue must return a comment with non-zero ID")
	}
	if c.Body != "great issue!" {
		t.Errorf("want body %q, got %q", "great issue!", c.Body)
	}
}

// TestCommentService_GetByID_ReturnsCorrectComment verifies that GetByID retrieves the
// previously created comment by its database ID.
func TestCommentService_GetByID_ReturnsCorrectComment(t *testing.T) {
	svc, repo, issue := newCommentSvc(t)
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	authorID := testutil.SeedUser(t, db, suffix)

	c, err := svc.CreateForIssue(context.Background(), repo, issue.ID, issue.Number, authorID, "testuser_"+suffix, "findable comment")
	if err != nil {
		t.Fatalf("CreateForIssue: %v", err)
	}

	found, err := svc.GetByID(context.Background(), c.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if found.Body != "findable comment" {
		t.Errorf("want body %q, got %q", "findable comment", found.Body)
	}
}

// TestCommentService_Update_ChangesBody verifies that Update replaces the comment body
// and the change is visible via GetByID.
func TestCommentService_Update_ChangesBody(t *testing.T) {
	svc, repo, issue := newCommentSvc(t)
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	authorID := testutil.SeedUser(t, db, suffix)

	c, err := svc.CreateForIssue(context.Background(), repo, issue.ID, issue.Number, authorID, "testuser_"+suffix, "original body")
	if err != nil {
		t.Fatalf("CreateForIssue: %v", err)
	}

	updated, err := svc.Update(context.Background(), c.ID, authorID, "updated body")
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Body != "updated body" {
		t.Errorf("want updated body, got %q", updated.Body)
	}
}

// TestCommentService_ListByIssue_ReturnsComments verifies that ListByIssue returns all
// comments created for a given issue, including the one just created.
func TestCommentService_ListByIssue_ReturnsComments(t *testing.T) {
	svc, repo, issue := newCommentSvc(t)
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	authorID := testutil.SeedUser(t, db, suffix)

	if _, err := svc.CreateForIssue(context.Background(), repo, issue.ID, issue.Number, authorID, "testuser_"+suffix, "listed comment"); err != nil {
		t.Fatalf("CreateForIssue: %v", err)
	}

	comments, err := svc.ListByIssue(context.Background(), issue.ID)
	if err != nil {
		t.Fatalf("ListByIssue: %v", err)
	}
	if len(comments) == 0 {
		t.Error("ListByIssue must return at least the comment we created")
	}
}

// TestCommentService_Delete_RemovesComment verifies that Delete removes a comment so
// that GetByID returns an error afterward.
func TestCommentService_Delete_RemovesComment(t *testing.T) {
	svc, repo, issue := newCommentSvc(t)
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	authorID := testutil.SeedUser(t, db, suffix)

	c, err := svc.CreateForIssue(context.Background(), repo, issue.ID, issue.Number, authorID, "testuser_"+suffix, "to be deleted")
	if err != nil {
		t.Fatalf("CreateForIssue: %v", err)
	}

	if err := svc.Delete(context.Background(), c.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	_, err = svc.GetByID(context.Background(), c.ID)
	if err == nil {
		t.Error("GetByID must return an error after the comment is deleted")
	}
}

func TestCommentService_CreateForIssue_MentionsNotifyOnlyUsersWhoCanReadRepo(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	readerID := testutil.SeedUser(t, db, "reader_"+suffix)
	outsiderID := testutil.SeedUser(t, db, "outsider_"+suffix)
	ctx := context.Background()

	if _, err := db.ExecContext(ctx, `UPDATE repositories SET private = true WHERE id = $1`, repoID); err != nil {
		t.Fatalf("make repo private: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO permissions (user_id, repo_id, role) VALUES ($1, $2, 'reader')`, readerID, repoID); err != nil {
		t.Fatalf("grant reader: %v", err)
	}

	userSvc := service.NewUserService(store.NewUserStore(db), config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"})
	repoSvc := service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{})
	notifSvc := service.NewNotificationService(store.NewNotificationStore(db), store.NewWatchStore(db), repoSvc, service.NewEmailService(config.SMTPConfig{}), userSvc)
	svc := service.NewCommentService(store.NewCommentStore(db), store.NewMentionStore(db), store.NewIssueStore(db), store.NewPullStore(db), userSvc, notifSvc, repoSvc)
	mentions := store.NewMentionStore(db)

	issue := &model.Issue{RepoID: repoID, AuthorID: ownerID, Title: "Mention test", State: model.IssueStateOpen, Visibility: "public"}
	if err := store.NewIssueStore(db).Create(ctx, issue); err != nil {
		t.Fatalf("seed issue: %v", err)
	}
	repo := model.Repository{ID: repoID, OwnerID: ownerID, Name: "testrepo_" + suffix, OwnerName: ownerName, Private: true}

	body := "cc @testuser_reader_" + suffix + " @testuser_outsider_" + suffix
	if _, err := svc.CreateForIssue(ctx, repo, issue.ID, issue.Number, ownerID, ownerName, body); err != nil {
		t.Fatalf("CreateForIssue: %v", err)
	}

	readerNotifs, err := notifSvc.List(ctx, readerID)
	if err != nil {
		t.Fatalf("List reader: %v", err)
	}
	if len(readerNotifs) != 1 || readerNotifs[0].Type != model.NotifMention {
		t.Fatalf("reader notifications = %+v, want one mention", readerNotifs)
	}
	if readerNotifs[0].SubjectID != int64(issue.Number) {
		t.Errorf("mention SubjectID = %d, want issue number %d", readerNotifs[0].SubjectID, issue.Number)
	}
	if ids, err := mentions.ListIssueIDsMentioning(ctx, readerID); err != nil || len(ids) != 1 {
		t.Errorf("reader mention rows = %v (err %v), want the issue", ids, err)
	}

	outsiderNotifs, err := notifSvc.List(ctx, outsiderID)
	if err != nil {
		t.Fatalf("List outsider: %v", err)
	}
	if len(outsiderNotifs) != 0 {
		t.Errorf("user without read access got notifications: %+v", outsiderNotifs)
	}
	if ids, err := mentions.ListIssueIDsMentioning(ctx, outsiderID); err != nil || len(ids) != 0 {
		t.Errorf("outsider mention rows = %v (err %v), want none", ids, err)
	}
}

func TestCommentService_TeamMentionNotifiesReadableMembersOnce(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ctx := context.Background()
	authorID := testutil.SeedUser(t, db, "author_"+suffix)
	authorName := "testuser_author_" + suffix
	coreID := testutil.SeedUser(t, db, "core_"+suffix)
	opsID := testutil.SeedUser(t, db, "ops_"+suffix)
	strangerID := testutil.SeedUser(t, db, "stranger_"+suffix)

	org := "org" + suffix
	var orgID, coreTeam, opsTeam int64
	if err := db.QueryRow(`INSERT INTO organizations (name) VALUES ($1) RETURNING id`, org).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	testutil.DeleteOrgOnCleanup(t, db, orgID)
	testutil.Exec(t, db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'owner'), ($1, $3, 'member'), ($1, $4, 'member')`, orgID, authorID, coreID, opsID)
	repoID := testutil.SeedRepo(t, db, authorID, authorName, suffix)
	testutil.Exec(t, db, `UPDATE repositories SET org_id = $1, owner_id = NULL, owner_name = $2, private = true WHERE id = $3`, orgID, org, repoID)
	if err := db.QueryRow(`INSERT INTO teams (org_id, name, slug) VALUES ($1, 'Core', 'core') RETURNING id`, orgID).Scan(&coreTeam); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`INSERT INTO teams (org_id, name, slug) VALUES ($1, 'Ops', 'ops') RETURNING id`, orgID).Scan(&opsTeam); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `INSERT INTO team_members (team_id, user_id) VALUES ($1, $2), ($1, $3), ($4, $5)`, coreTeam, authorID, coreID, opsTeam, opsID)
	testutil.Exec(t, db, `INSERT INTO team_repos (team_id, repo_id, role) VALUES ($1, $2, 'reader')`, coreTeam, repoID)

	userSvc := service.NewUserService(store.NewUserStore(db), config.AuthConfig{JWTSecret: "test-secret-32bytes-minimum-len!"})
	repoSvc := service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{})
	orgSvc := service.NewOrgService(store.NewOrgStore(db), store.NewRepoStore(db), store.NewUserStore(db), config.GitConfig{})
	notifSvc := service.NewNotificationService(store.NewNotificationStore(db), store.NewWatchStore(db), repoSvc, service.NewEmailService(config.SMTPConfig{}), userSvc)
	svc := service.NewCommentService(store.NewCommentStore(db), store.NewMentionStore(db), store.NewIssueStore(db), store.NewPullStore(db), userSvc, notifSvc, repoSvc).
		WithTeamMentions(service.NewTeamService(store.NewTeamStore(db), orgSvc))

	issue := &model.Issue{RepoID: repoID, AuthorID: authorID, Title: "Team mention", State: model.IssueStateOpen, Visibility: "public"}
	if err := store.NewIssueStore(db).Create(ctx, issue); err != nil {
		t.Fatal(err)
	}
	repo := model.Repository{ID: repoID, OrgID: orgID, Name: "testrepo_" + suffix, OwnerName: org, Private: true}
	mentions := func(userID int64) int {
		ns, err := notifSvc.List(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, x := range ns {
			if x.Type == model.NotifMention {
				n++
			}
		}
		return n
	}

	body := "cc @" + org + "/Core and @testuser_core_" + suffix + ", also @" + org + "/ops"
	if _, err := svc.CreateForIssue(ctx, repo, issue.ID, issue.Number, authorID, authorName, body); err != nil {
		t.Fatal(err)
	}
	if n := mentions(coreID); n != 1 {
		t.Errorf("core member got %d mentions, want 1 for the team and the name together", n)
	}
	if n := mentions(opsID); n != 0 {
		t.Errorf("ops member, who can't read the repo, got %d mentions", n)
	}
	if n := mentions(authorID); n != 0 {
		t.Errorf("author got %d mentions of their own team", n)
	}
	if ids, err := store.NewMentionStore(db).ListIssueIDsMentioning(ctx, coreID); err != nil || len(ids) != 1 {
		t.Errorf("core member mention rows = %v (err %v), want the issue", ids, err)
	}

	testutil.Exec(t, db, `INSERT INTO permissions (user_id, repo_id, role) VALUES ($1, $2, 'reader')`, strangerID, repoID)
	if _, err := svc.CreateForIssue(ctx, repo, issue.ID, issue.Number, strangerID, "testuser_stranger_"+suffix, "@"+org+"/core"); err != nil {
		t.Fatal(err)
	}
	if n := mentions(coreID); n != 1 {
		t.Errorf("an author outside the org reached the team: core member has %d mentions", n)
	}
}
