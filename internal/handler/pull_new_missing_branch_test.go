package handler_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPageNewPull_MissingHeadNamesTheBranchAndBlocksSubmit(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)

	page := requestAPI(api, http.MethodGet, r.path+"/pulls/new?base=main&head=chore/apply-session", r.owner.token).Body.String()

	assertContains(t, page, `There's no branch <span class="font-mono">chore/apply-session</span> in this repository.`)
	assertContains(t, page, `<option value="chore/apply-session" selected>`)
	assertContains(t, page, "{ reason: &#34;There&#39;s no branch chore/apply-session in this repository.")
	if strings.Contains(page, "The comparison couldn&#39;t be loaded") {
		t.Error("a missing branch reads as a transient load failure")
	}
	if strings.Contains(page, `id="compare-commits-title"`) {
		t.Error("a comparison was rendered for a branch that doesn't exist")
	}
}

func TestPageNewPull_MissingBaseNamesTheBranch(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)

	page := requestAPI(api, http.MethodGet, r.path+"/pulls/new?base=gone&head=feature", r.owner.token).Body.String()

	assertContains(t, page, `<option value="gone" selected>`)
	assertContains(t, page, `There's no branch <span class="font-mono">gone</span>`)
}

func TestPageNewPull_ExistingBranchesCarryNoMissingState(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)

	page := requestAPI(api, http.MethodGet, r.path+"/pulls/new?base=main&head=feature", r.owner.token).Body.String()

	if strings.Contains(page, "There's no branch") {
		t.Error("an existing head is reported missing")
	}
}

func TestPageNewPullCompare_MissingHeadIsNamedNotAFailure(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)

	q := url.Values{"base_branch": {"main"}, "head_branch": {"nope"}}
	page := requestAPI(api, http.MethodGet, r.path+"/pulls/new/compare?"+q.Encode(), r.owner.token).Body.String()

	assertContains(t, page, `There's no branch <span class="font-mono">nope</span>`)
	assertContains(t, page, "reason = ")
}

func TestPageNewPullSubmit_MissingHeadReRendersTheNamedState(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)

	rr := postForm(t, api, r.owner.token, r.path+"/pulls/new", url.Values{
		"title": {"x"}, "head_branch": {"nope"}, "base_branch": {"main"},
	})

	if rr.Code == http.StatusSeeOther {
		t.Fatal("a pull request was opened from a branch that doesn't exist")
	}
	assertContains(t, rr.Body.String(), `There's no branch <span class="font-mono">nope</span>`)
	if n := countRows(t, db, `SELECT COUNT(*) FROM pull_requests WHERE repo_id = $1`, r.id); n != 0 {
		t.Errorf("want no pull request, got %d", n)
	}
}
