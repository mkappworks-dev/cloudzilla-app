package handler_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// conflictedBox is boxFixture with a.txt edited differently on main and feature, so the pull request conflicts there.
func conflictedBox(t *testing.T, db *sql.DB) (boxFixture, string) {
	t.Helper()
	f := newBoxFixture(t, db)
	testutil.Exec(t, db, `DELETE FROM pull_reviews WHERE id = $1`, f.reviewID)
	code := service.NewCodeService(config.GitConfig{ReposRoot: f.reposRoot})
	for branch, content := range map[string]string{"main": "main edit\n", "feature": "feature edit\n"} {
		if _, err := code.CommitFile(context.Background(), f.owner.name, f.name, branch, "a.txt", []byte(content), raceAuthor, "Edit a.txt"); err != nil {
			t.Fatalf("commit on %s: %v", branch, err)
		}
	}
	return f, "/api/repos" + f.path + "/pulls/1/resolve-conflicts"
}

func (f boxFixture) resolveBody(t *testing.T, content string) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"base_sha": branchHash(t, f.git, "main").String(),
		"head_sha": branchHash(t, f.git, "feature").String(),
		"message":  "",
		"resolutions": []map[string]string{
			{"path": "a.txt", "choice": "content", "content": content},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func TestResolveConflicts_WriterCommitsAMergeOnHead(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f, path := conflictedBox(t, db)
	oldHead := branchHash(t, f.git, "feature")

	if rr := requestAPIBody(f.app, http.MethodPost, path, seedSignedInUser(t, db).token, f.resolveBody(t, "both\n")); rr.Code != http.StatusForbidden && rr.Code != http.StatusNotFound {
		t.Errorf("stranger: want 403 or 404, got %d", rr.Code)
	}
	if rr := requestAPIBody(f.app, http.MethodPost, path, "", f.resolveBody(t, "both\n")); rr.Code != http.StatusUnauthorized && rr.Code != http.StatusForbidden {
		t.Errorf("anonymous: want 401 or 403, got %d", rr.Code)
	}
	if got := branchHash(t, f.git, "feature"); got != oldHead {
		t.Fatalf("a refused request moved feature to %s", got)
	}

	rr := requestAPIBody(f.app, http.MethodPost, path, f.writer.token, f.resolveBody(t, "both\n"))
	if rr.Code != http.StatusOK {
		t.Fatalf("writer: want 200, got %d: %s", rr.Code, rr.Body.String())
	}
	tip := branchHash(t, f.git, "feature")
	var out struct {
		HeadSHA string `json:"head_sha"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || out.HeadSHA != tip.String() {
		t.Errorf("body %s, want head_sha %s", rr.Body.String(), tip)
	}
	commit, err := f.git.CommitObject(tip)
	if err != nil {
		t.Fatal(err)
	}
	if len(commit.ParentHashes) != 2 || commit.ParentHashes[0] != oldHead || commit.ParentHashes[1] != branchHash(t, f.git, "main") {
		t.Errorf("parents = %v", commit.ParentHashes)
	}

	body := requestAPI(f.app, http.MethodGet, f.path+"/pulls/1", f.writer.token).Body.String()
	if strings.Contains(body, "Resolve the conflicts on your machine") {
		t.Error("the pull request still reports conflicts after resolving them")
	}
}

func postHTMXJSON(h http.Handler, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestResolveConflicts_HTMXAnswers204(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f, path := conflictedBox(t, db)
	req := f.resolveBody(t, "both\n")
	rr := postHTMXJSON(f.app, path, f.writer.token, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("want 204, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestResolveConflicts_Refusals(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f, path := conflictedBox(t, db)
	oldHead := branchHash(t, f.git, "feature")

	moved := strings.Replace(f.resolveBody(t, "x\n"), oldHead.String(), "1111111111111111111111111111111111111111", 1)
	if rr := requestAPIBody(f.app, http.MethodPost, path, f.writer.token, moved); rr.Code != http.StatusConflict {
		t.Errorf("stale head: want 409, got %d: %s", rr.Code, rr.Body.String())
	}
	movedBase := strings.Replace(f.resolveBody(t, "x\n"), branchHash(t, f.git, "main").String(), "2222222222222222222222222222222222222222", 1)
	if rr := requestAPIBody(f.app, http.MethodPost, path, f.writer.token, movedBase); rr.Code != http.StatusConflict {
		t.Errorf("stale base: want 409, got %d: %s", rr.Code, rr.Body.String())
	}
	wrongPaths := strings.Replace(f.resolveBody(t, "x\n"), `"a.txt"`, `"other.txt"`, 1)
	if rr := requestAPIBody(f.app, http.MethodPost, path, f.writer.token, wrongPaths); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("wrong path set: want 422, got %d: %s", rr.Code, rr.Body.String())
	}
	if rr := requestAPIBody(f.app, http.MethodPost, path, f.writer.token, `{`); rr.Code != http.StatusBadRequest {
		t.Errorf("bad JSON: want 400, got %d", rr.Code)
	}
	if got := branchHash(t, f.git, "feature"); got != oldHead {
		t.Fatalf("a refused request moved feature to %s", got)
	}

	testutil.Exec(t, db, `UPDATE pull_requests SET state = 'closed' WHERE id = $1`, f.pullID)
	if rr := requestAPIBody(f.app, http.MethodPost, path, f.writer.token, f.resolveBody(t, "x\n")); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("closed pull request: want 422, got %d", rr.Code)
	}
}

func TestResolveConflicts_AllowedOnADraft(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f, path := conflictedBox(t, db)
	testutil.Exec(t, db, `UPDATE pull_requests SET is_draft = TRUE WHERE id = $1`, f.pullID)
	if rr := requestAPIBody(f.app, http.MethodPost, path, f.writer.token, f.resolveBody(t, "x\n")); rr.Code != http.StatusOK {
		t.Errorf("draft: want 200, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestPullDetail_OffersTheResolverToWritersOnly(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f, _ := conflictedBox(t, db)
	page := func(token string) string {
		return requestAPI(f.app, http.MethodGet, f.path+"/pulls/1", token).Body.String()
	}

	writer := page(f.writer.token)
	assertContains(t, writer, `href="`+f.path+`/pulls/1/resolve-conflicts"`)
	assertContains(t, writer, "git merge origin/main")
	if reader := page(seedSignedInUser(t, db).token); strings.Contains(reader, "resolve-conflicts") {
		t.Error("a reader is offered the resolver")
	}
}

func TestPageResolveConflicts_WritersOnly(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f, _ := conflictedBox(t, db)
	path := f.path + "/pulls/1/resolve-conflicts"

	rr := requestAPI(f.app, http.MethodGet, path, f.writer.token)
	if rr.Code != http.StatusOK {
		t.Fatalf("writer: want 200, got %d: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	assertContains(t, body, "Resolve conflicts")
	assertContains(t, body, `id="resolver-data"`)
	assertContains(t, body, "a.txt")
	assertContains(t, body, branchHash(t, f.git, "feature").String())
	assertContains(t, body, branchHash(t, f.git, "main").String())

	for name, token := range map[string]string{"reader": seedSignedInUser(t, db).token, "anonymous": ""} {
		rr := requestAPI(f.app, http.MethodGet, path, token)
		if rr.Code == http.StatusOK {
			t.Errorf("%s was served the resolver", name)
		}
	}
}

func TestPageResolveConflicts_SendsOthersBackToThePullRequest(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f, _ := conflictedBox(t, db)
	path := f.path + "/pulls/1/resolve-conflicts"

	testutil.Exec(t, db, `UPDATE pull_requests SET state = 'closed' WHERE id = $1`, f.pullID)
	rr := requestAPI(f.app, http.MethodGet, path, f.writer.token)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != f.path+"/pulls/1" {
		t.Errorf("closed pull request: want 303 to the pull request, got %d %q", rr.Code, rr.Header().Get("Location"))
	}
}

func TestPageResolveConflicts_NothingToResolveGoesBack(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newBoxFixture(t, db) // main and feature touch different files: no conflicts
	rr := requestAPI(f.app, http.MethodGet, f.path+"/pulls/1/resolve-conflicts", f.writer.token)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("want 303, got %d", rr.Code)
	}
}
