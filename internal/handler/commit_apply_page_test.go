package handler_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestCommitPage_OffersARevertAndAPickToWriters(t *testing.T) {
	r := seedEditRepo(t)
	sha := r.commitAs(t, "main", "one.txt", "1\n", "one")
	reader, writer := seedSignedInUser(t, r.db), seedWriter(t, r.db, r.id)
	offered := func(what, sha, token string, want bool) {
		t.Helper()
		body := requestAPI(r.api, http.MethodGet, r.path+"/commit/"+sha, token).Body.String()
		for _, action := range []string{"revert", "cherry-pick"} {
			if got := strings.Contains(body, `hx-get="/fragments`+r.path+"/commits/"+sha+"/"+action+`"`); got != want {
				t.Errorf("%s: %s offered = %t", what, action, got)
			}
		}
	}
	offered("a writer", sha, writer.token, true)
	offered("a reader", sha, reader.token, false)
	offered("signed out", sha, "", false)
	offered("the first commit", r.seedRoot(t), writer.token, false)
	dialog := "/fragments" + r.path + "/commits/" + sha + "/revert"
	if rr := requestAPI(r.api, http.MethodGet, dialog, reader.token); rr.Code != http.StatusForbidden {
		t.Errorf("a reader's dialog = %d", rr.Code)
	}
	testutil.Exec(t, r.db, `UPDATE repositories SET is_archived = TRUE WHERE id = $1`, r.id)
	offered("an archived repository", sha, writer.token, false)
	if rr := requestAPI(r.api, http.MethodGet, dialog, writer.token); rr.Code != http.StatusForbidden {
		t.Errorf("the dialog of an archived repository = %d", rr.Code)
	}
}

func TestCommitDialogs_AreFilledIn(t *testing.T) {
	r := seedEditRepo(t)
	sha := r.commitAs(t, "main", "one.txt", "1\n", "Add one")
	get := func(path string) string {
		t.Helper()
		rr := requestAPI(r.api, http.MethodGet, "/fragments"+r.path+path, r.owner.token)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", path, rr.Code, rr.Body)
		}
		return rr.Body.String()
	}
	revert := get("/commits/" + sha + "/revert")
	for _, want := range []string{"Revert commit " + sha[:7], `value="Revert &#34;Add one&#34;"`, "Reverts commit " + sha, `value="revert-` + sha[:7] + `"`, `<option value="main" selected>`} {
		assertContains(t, revert, want)
	}
	pick := get("/commits/" + sha + "/cherry-pick")
	for _, want := range []string{"Cherry-pick commit " + sha[:7], `value="Add one"`, `<option value="">Choose a branch</option>`, raceAuthor.Name + " stays its author"} {
		assertContains(t, pick, want)
	}
	if strings.Contains(revert, "failed sanitization") {
		t.Error("templ blanked an attribute of the dialog")
	}
	if strings.Contains(revert+pick, "is private") || strings.Contains(revert+pick, "merge commit") {
		t.Error("a plain public commit gets a note")
	}

	seedOpenPull(t, r.db, r.seededRepo)
	page := func() string {
		return requestAPI(r.api, http.MethodGet, r.path+"/pulls/1", r.owner.token).Body.String()
	}
	if strings.Contains(page(), "/pulls/1/revert") {
		t.Error("an open pull request offers a revert")
	}
	if code, body := r.mergeVia(t, "merge"); code != http.StatusOK {
		t.Fatalf("merge = %d %s", code, body)
	}
	assertContains(t, page(), `hx-get="/fragments`+r.path+`/pulls/1/revert"`)
	dialog := get("/pulls/1/revert")
	for _, want := range []string{"Revert #1", "undoes #1 on", "Reverts #1", `value="revert-pull-1"`} {
		assertContains(t, dialog, want)
	}
	assertContains(t, get("/commits/"+branchHash(t, r.git, "main").String()+"/revert"), "This is a merge commit")

	testutil.Exec(t, r.db, `UPDATE pull_requests SET merged_base_sha = '' WHERE repo_id = $1`, r.id)
	if strings.Contains(page(), "/pulls/1/revert") {
		t.Error("a merge that wasn't recorded offers a revert")
	}
}

func TestCommitDialog_ShowsARefusalInPlace(t *testing.T) {
	r := seedEditRepo(t)
	r.commitAs(t, "main", "one.txt", "1\n", "one")
	change := r.commitAs(t, "main", "one.txt", "2\n", "change")
	r.commitAs(t, "main", "one.txt", "3\n", "later")
	refused := func(branch string, want ...string) {
		t.Helper()
		form := url.Values{"base_branch": {"main"}, "branch": {branch}, "title": {"Undo"}, "body": {""}}
		rr := send(t, r.api, http.MethodPost, r.owner.token, "/api/v1/repos"+r.path+"/commits/"+change+"/revert", form, true)
		if rr.Code != http.StatusOK || rr.Header().Get("HX-Retarget") != "#apply-commit-error" {
			t.Fatalf("%s = %d into %q: %s", branch, rr.Code, rr.Header().Get("HX-Retarget"), rr.Body)
		}
		for _, w := range want {
			assertContains(t, rr.Body.String(), w)
		}
	}
	refused("feature", "A branch with this name already exists")
	refused("undo", "1 file conflicts with newer changes on main", "one.txt", "git switch -c undo origin/main\ngit revert "+change[:12])
}
