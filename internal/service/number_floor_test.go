package service_test

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestNumberFloor(t *testing.T) {
	db := testutil.OpenTestDB(t)
	uid, uname := seedImportUser(t, db)
	forker, forkerName := seedImportUser(t, db)
	ctx := context.Background()
	repos := service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil,
		config.GitConfig{ReposRoot: t.TempDir()})
	issues, pulls := store.NewIssueStore(db), store.NewPullStore(db)
	check := func(name string, repoID int64, want ...int) {
		t.Helper()
		for _, n := range want {
			iss := &model.Issue{RepoID: repoID, AuthorID: uid, Title: "t", State: model.IssueStateOpen}
			if err := issues.Create(ctx, iss); err != nil {
				t.Fatal(err)
			}
			pr := &model.PullRequest{RepoID: repoID, AuthorID: uid, Title: "t", State: model.PRStateOpen, HeadBranch: "h", BaseBranch: "main"}
			if err := pulls.Create(ctx, pr); err != nil {
				t.Fatal(err)
			}
			if iss.Number != n || pr.Number != n {
				t.Errorf("%s: issue %d, pull request %d; want %d", name, iss.Number, pr.Number, n)
			}
		}
	}

	src, err := repos.Create(ctx, uid, uname, "src", "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	check("no floor", src.ID, 1, 2)
	testutil.Exec(t, db, `UPDATE repositories SET number_floor = 57, is_template = TRUE WHERE id = $1`, src.ID)
	check("floor", src.ID, 58, 59)

	fork, err := repos.Fork(ctx, uname, "src", forker, forkerName, service.ForkOptions{})
	if err != nil {
		t.Fatal(err)
	}
	check("fork", fork.ID, 1)
	tmpl, err := repos.CreateFromTemplate(ctx, src.ID, uid, uname, "copy", "")
	if err != nil {
		t.Fatal(err)
	}
	check("template copy", tmpl.ID, 1)
}
