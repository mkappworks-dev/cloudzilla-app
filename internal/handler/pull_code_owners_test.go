package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// endedRequest ends the request as soon as it is answered, before the work it started is likely to be done.
type endedRequest struct {
	*httptest.ResponseRecorder
	end context.CancelFunc
}

func (r endedRequest) WriteHeader(code int) {
	r.end()
	r.ResponseRecorder.WriteHeader(code)
}

func TestCreatePull_AssignsCodeOwnersAfterTheRequestEnded(t *testing.T) {
	db := testutil.OpenTestDB(t)
	root := t.TempDir()
	r, owner := seedOwnedRepo(t, db, false), seedSignedInUser(t, db)
	if _, err := gogit.PlainInit(filepath.Join(root, r.owner.name, r.name+".git"), true); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'writer')`, r.id, owner.id)
	code, view := service.NewCodeService(config.GitConfig{ReposRoot: root}), service.FullViewOf(r.owner.name, r.name)
	commit := func(branch, path, content string) {
		t.Helper()
		if _, err := code.CommitFile(t.Context(), view, branch, path, []byte(content), raceAuthor, "Add "+path); err != nil {
			t.Fatal(err)
		}
	}
	commit("main", "CODEOWNERS", "docs/ @"+owner.name+"\n")
	if err := code.CreateBranch(t.Context(), view, "feature", "main"); err != nil {
		t.Fatal(err)
	}
	commit("feature", "docs/a.md", "a\n")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/repos"+r.path+"/pulls", strings.NewReader(`{"title":"Docs","head_branch":"feature","base_branch":"main"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+r.owner.token)
	rr := endedRequest{httptest.NewRecorder(), cancel}
	newAPIRouterAt(t, db, root).ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rr.Code, rr.Body)
	}
	assigned := 0
	for deadline := time.Now().Add(5 * time.Second); assigned == 0 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if err := db.QueryRow(`SELECT COUNT(*) FROM pull_assignees a JOIN pull_requests p ON p.id = a.pull_id WHERE p.repo_id = $1 AND a.user_id = $2`, r.id, owner.id).Scan(&assigned); err != nil {
			t.Fatal(err)
		}
	}
	if assigned != 1 {
		t.Error("the code owner was not assigned")
	}
}
