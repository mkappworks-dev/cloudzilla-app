package handler_test

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func setBranch(t *testing.T, r raceRepo, name string, hash plumbing.Hash) {
	t.Helper()
	if err := r.git.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(name), hash)); err != nil {
		t.Fatalf("set %s: %v", name, err)
	}
}

// newestOrphan stores a commit without parents, dated after every other one.
func newestOrphan(t *testing.T, r raceRepo) plumbing.Hash {
	t.Helper()
	main, err := r.git.CommitObject(r.mainTip)
	if err != nil {
		t.Fatal(err)
	}
	sig := object.Signature{Name: "docs", Email: "docs@example.test", When: time.Now().Add(time.Hour)}
	obj := r.git.Storer.NewEncodedObject()
	if err := (&object.Commit{Author: sig, Committer: sig, Message: "site\n", TreeHash: main.TreeHash}).Encode(obj); err != nil {
		t.Fatal(err)
	}
	hash, err := r.git.Storer.SetEncodedObject(obj)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestPageNewPull_OpensOnTheBranchAheadOfTheBase(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)
	// Sorts before "feature" and adds nothing to main.
	setBranch(t, r, "a-merged", r.mainTip)
	setBranch(t, r, "gh-pages", newestOrphan(t, r))

	page := requestAPI(api, http.MethodGet, r.path+"/pulls/new", r.owner.token).Body.String()

	assertContains(t, page, `<option value="feature" selected>`)
	assertContains(t, page, `id="compare-commits-title"`)
}

func TestPageNewPull_PicksNoHeadWhenNothingIsAhead(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)
	setBranch(t, r, "feature", r.mainTip)

	page := requestAPI(api, http.MethodGet, r.path+"/pulls/new", r.owner.token).Body.String()

	assertContains(t, page, `Choose a branch</option>`)
	assertContains(t, page, "{ reason: &#34;Choose a head branch&#34; }")
	if strings.Contains(page, `<option value="feature" selected>`) {
		t.Error("a branch with nothing to merge is preselected")
	}
}

func TestPageNewPull_CrossForkNamesBothRepositories(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	f := forkWithBranch(t, db, api, reposRoot)

	page := requestAPI(api, http.MethodGet, f.path+"/pulls/new?head=fix-x", f.forker.token).Body.String()

	base := strings.TrimPrefix(f.path, "/")
	assertContains(t, page, "Base repository")
	assertContains(t, page, ">"+f.forkRepo+":fix-x</span>")
	assertContains(t, page, ">"+base+":main</span>")
}

func TestPageNewPull_FailedListingIsNotAnEmptyRepository(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)
	if err := os.RemoveAll(r.gitDir); err != nil {
		t.Fatal(err)
	}

	page := requestAPI(api, http.MethodGet, r.path+"/pulls/new?head=feature", r.owner.token).Body.String()

	assertContains(t, page, "Try again")
	assertContains(t, page, r.path+"/pulls/new?base=main&amp;head=feature")
	for _, wrong := range []string{"has no branches yet", "Choose a base and head branch"} {
		if strings.Contains(page, wrong) {
			t.Errorf("a failed listing says %q", wrong)
		}
	}
}

func TestPageNewPullSubmit_RefusesAnEmptyHead(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)

	rr := postForm(t, api, r.owner.token, r.path+"/pulls/new", url.Values{"title": {"x"}, "base_branch": {"main"}})

	if rr.Code == http.StatusSeeOther {
		t.Fatal("a pull request was opened without a head branch")
	}
	assertContains(t, rr.Body.String(), "Choose a head branch.")
}
