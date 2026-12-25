package handler_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const noChangesMsg = "main already has everything on this branch. Pick a different head branch."

func TestCreatePull_HeadWithNothingNewIs422(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	f := forkWithBranch(t, db, api, reposRoot)

	rr := requestAPIBody(api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls", f.owner.token,
		`{"title":"Nothing","head_branch":"main","base_branch":"main"}`)

	if want := `{"error":"` + noChangesMsg + `"}` + "\n"; rr.Code != http.StatusUnprocessableEntity || rr.Body.String() != want {
		t.Errorf("got %d %q, want 422 %q", rr.Code, rr.Body.String(), want)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM pull_requests WHERE repo_id = $1`, f.id); n != 0 {
		t.Errorf("a zero-commit pull request exists, got %d rows", n)
	}
}

func TestPageNewPullSubmit_HeadWithNothingNewShowsTheCompareSentence(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	f := forkWithBranch(t, db, api, reposRoot)

	rr := postForm(t, api, f.owner.token, f.path+"/pulls/new", url.Values{
		"title": {"Nothing"}, "head_branch": {"main"}, "base_branch": {"main"},
	})

	if rr.Code == http.StatusSeeOther {
		t.Fatal("a pull request was opened from a head with nothing new")
	}
	assertContains(t, rr.Body.String(), noChangesMsg)
	if n := countRows(t, db, `SELECT COUNT(*) FROM pull_requests WHERE repo_id = $1`, f.id); n != 0 {
		t.Errorf("a zero-commit pull request exists, got %d rows", n)
	}
}
