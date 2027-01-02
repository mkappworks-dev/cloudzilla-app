package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type openedPull struct {
	Number     int
	Title      string
	Body       string
	HeadBranch string `json:"head_branch"`
	BaseBranch string `json:"base_branch"`
	IsDraft    bool   `json:"is_draft"`
	Error      string
	Conflicts  []string
}

func (r editRepo) apply(t *testing.T, path, token, body string) (int, openedPull) {
	t.Helper()
	rr := requestAPIBody(r.api, http.MethodPost, "/api/v1/repos"+r.path+path, token, body)
	var out openedPull
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: %d %s", path, rr.Code, rr.Body)
	}
	return rr.Code, out
}

func (r editRepo) count(t *testing.T, query string, args ...any) (n int) {
	t.Helper()
	if err := r.db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (r editRepo) branches(t *testing.T) string {
	t.Helper()
	refs, err := r.git.Branches()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	_ = refs.ForEach(func(ref *plumbing.Reference) error { out = append(out, ref.Name().Short()); return nil })
	return strings.Join(out, " ")
}

// unchanged runs do and fails when it leaves a branch or a pull request.
func (r editRepo) unchanged(t *testing.T, what string, do func()) {
	t.Helper()
	pulls := func() int { return r.count(t, `SELECT COUNT(*) FROM pull_requests WHERE repo_id = $1`, r.id) }
	branches, before := r.branches(t), pulls()
	do()
	if got := r.branches(t); got != branches || pulls() != before {
		t.Errorf("%s left something: branches %s, were %s; %d pull requests, were %d", what, got, branches, pulls(), before)
	}
}

func (r editRepo) commitAs(t *testing.T, branch, path, content, message string) string {
	t.Helper()
	upd, err := r.code.CommitFile(context.Background(), service.FullViewOf(r.owner.name, r.name), branch, path, []byte(content), raceAuthor, message)
	if err != nil {
		t.Fatal(err)
	}
	return upd.New.String()
}

func TestRevertPull_OpensAPullRequestAndLeavesATrace(t *testing.T) {
	for _, strategy := range []string{"merge", "squash", "rebase"} {
		t.Run(strategy, func(t *testing.T) {
			r := seedEditRepo(t)
			seedOpenPull(t, r.db, r.seededRepo)
			r.pullSettings(t, "allow_rebase_merge = TRUE")
			before, err := r.git.CommitObject(branchHash(t, r.git, "main"))
			if err != nil {
				t.Fatal(err)
			}
			if code, pr := r.apply(t, "/pulls/1/revert", r.owner.token, `{}`); code != http.StatusUnprocessableEntity || !strings.Contains(pr.Error, "merged") {
				t.Errorf("an open pull request = %d %+v", code, pr)
			}
			if code, body := r.mergeVia(t, strategy); code != http.StatusOK {
				t.Fatalf("merge = %d %s", code, body)
			}

			code, pr := r.apply(t, "/pulls/1/revert", r.owner.token, `{}`)
			if code != http.StatusCreated {
				t.Fatalf("revert = %d %+v", code, pr)
			}
			if pr.Title != `Revert "change"` || pr.Body != "Reverts #1" || pr.HeadBranch != "revert-pull-1" || pr.BaseBranch != "main" {
				t.Errorf("pull request = %+v", pr)
			}
			got, err := r.git.CommitObject(branchHash(t, r.git, "revert-pull-1"))
			if err != nil {
				t.Fatal(err)
			}
			if got.TreeHash != before.TreeHash {
				t.Error("the revert doesn't restore the files from before the merge")
			}
			if got.Author.Name != r.owner.name || got.Committer.Name != "Cloudzilla" {
				t.Errorf("author %s, committer %s", got.Author.Name, got.Committer.Name)
			}
			if n := r.count(t, `SELECT COUNT(*) FROM pull_events e JOIN pull_requests p ON p.id = e.pull_id WHERE p.repo_id = $1 AND p.number = 1 AND e.event_type = 'reverted' AND e.detail = $2`, r.id, fmt.Sprint(pr.Number)); n != 1 {
				t.Errorf("%d reverted events, want 1", n)
			}
			page := requestAPI(r.api, http.MethodGet, r.path+"/pulls/1", r.owner.token).Body.String()
			assertContains(t, page, "to revert this")

			code, second := r.apply(t, "/pulls/1/revert", r.owner.token, `{"title":"Undo it","body":"","is_draft":true}`)
			if code != http.StatusCreated || second.HeadBranch != "revert-pull-1-2" || second.Title != "Undo it" || second.Body != "" || !second.IsDraft {
				t.Errorf("second revert = %d %+v", code, second)
			}
		})
	}
}

func TestCommitActions_RevertAndCherryPick(t *testing.T) {
	r := seedEditRepo(t)
	gone := r.commitAs(t, "main", "extra.txt", "x\n", "Add extra\n\nFixes #9")

	code, pr := r.apply(t, "/commits/"+gone+"/revert", r.owner.token, `{}`)
	if code != http.StatusCreated || pr.Title != `Revert "Add extra"` || pr.Body != "Reverts commit "+gone || pr.HeadBranch != "revert-"+gone[:7] || pr.BaseBranch != "main" {
		t.Fatalf("revert = %d %+v", code, pr)
	}
	code, pr = r.apply(t, "/commits/"+gone+"/cherry-pick", r.owner.token, `{"base_branch":"feature","branch":"backport"}`)
	if code != http.StatusCreated || pr.Title != "Add extra" || pr.HeadBranch != "backport" || pr.BaseBranch != "feature" {
		t.Fatalf("cherry-pick = %d %+v", code, pr)
	}
	picked, err := r.git.CommitObject(branchHash(t, r.git, "backport"))
	if err != nil {
		t.Fatal(err)
	}
	if picked.Author.Name != raceAuthor.Name || !strings.HasSuffix(picked.Message, "(cherry picked from commit "+gone+")\n") {
		t.Errorf("picked commit = %s, %q", picked.Author.Name, picked.Message)
	}

	root := r.seedRoot(t)
	for name, tc := range map[string]struct {
		path, body string
		code       int
		says       string
	}{
		"missing commit":     {"/commits/" + strings.Repeat("1", 40) + "/revert", `{}`, http.StatusNotFound, "commit not found"},
		"no target":          {"/commits/" + gone + "/cherry-pick", `{}`, http.StatusUnprocessableEntity, "base_branch"},
		"missing target":     {"/commits/" + gone + "/cherry-pick", `{"base_branch":"nowhere"}`, http.StatusUnprocessableEntity, "target branch"},
		"already there":      {"/commits/" + gone + "/cherry-pick", `{"base_branch":"main"}`, http.StatusUnprocessableEntity, "already holds"},
		"not there":          {"/commits/" + gone + "/revert", `{"base_branch":"feature"}`, http.StatusUnprocessableEntity, "doesn't hold"},
		"first commit":       {"/commits/" + root + "/revert", `{}`, http.StatusUnprocessableEntity, "first commit"},
		"nothing left to do": {"/commits/" + gone + "/revert", `{"base_branch":"revert-` + gone[:7] + `"}`, http.StatusUnprocessableEntity, "no longer has"},
		"taken name":         {"/commits/" + gone + "/revert", `{"branch":"feature"}`, http.StatusConflict, "already exists"},
		"name under another": {"/commits/" + gone + "/revert", `{"branch":"feature/x"}`, http.StatusConflict, "already exists"},
		"invalid name":       {"/commits/" + gone + "/revert", `{"branch":"a..b"}`, http.StatusUnprocessableEntity, "invalid ref name"},
		"long title":         {"/commits/" + gone + "/revert", `{"title":"` + strings.Repeat("x", 300) + `"}`, http.StatusUnprocessableEntity, "too long"},
		"bad body":           {"/commits/" + gone + "/revert", `{`, http.StatusBadRequest, "invalid request body"},
	} {
		r.unchanged(t, name, func() {
			if code, out := r.apply(t, tc.path, r.owner.token, tc.body); code != tc.code || !strings.Contains(out.Error, tc.says) {
				t.Errorf("%s = %d %q, want %d with %q", name, code, out.Error, tc.code, tc.says)
			}
		})
	}
}

func (r editRepo) seedRoot(t *testing.T) string {
	t.Helper()
	c, err := r.git.CommitObject(branchHash(t, r.git, "main"))
	for err == nil && len(c.ParentHashes) > 0 {
		c, err = r.git.CommitObject(c.ParentHashes[0])
	}
	if err != nil {
		t.Fatal(err)
	}
	return c.Hash.String()
}

func TestCommitActions_AConflictNamesEveryFile(t *testing.T) {
	r := seedEditRepo(t)
	r.commitAs(t, "main", "one.txt", "1\n", "one")
	change := r.commitAs(t, "main", "one.txt", "2\n", "change")
	r.commitAs(t, "main", "one.txt", "3\n", "later")
	r.unchanged(t, "a conflict", func() {
		code, out := r.apply(t, "/commits/"+change+"/revert", r.owner.token, `{}`)
		if code != http.StatusUnprocessableEntity || len(out.Conflicts) != 1 || out.Conflicts[0] != "one.txt" || !strings.Contains(out.Error, "1 file conflicts") {
			t.Errorf("conflict = %d %+v", code, out)
		}
	})
}

func TestCommitActions_WhoMay(t *testing.T) {
	r := seedEditRepo(t)
	sha := r.commitAs(t, "main", "one.txt", "1\n", "one")
	reader := seedSignedInUser(t, r.db)
	writer := seedWriter(t, r.db, r.id)
	try := func(what, token string, want int) {
		t.Helper()
		code, out := r.apply(t, "/commits/"+sha+"/revert", token, `{"branch":"by-`+strings.ReplaceAll(what, " ", "-")+`"}`)
		if code != want {
			t.Errorf("%s = %d %+v, want %d", what, code, out, want)
		}
	}
	try("a reader", reader.token, http.StatusForbidden)
	try("a writer", writer.token, http.StatusCreated)
	testutil.Exec(t, r.db, `UPDATE repositories SET is_archived = TRUE WHERE id = $1`, r.id)
	try("an archived repository", r.owner.token, http.StatusForbidden)
}

func TestCommitActions_ObeyTheRules(t *testing.T) {
	r := seedEditRepo(t)
	writer := seedWriter(t, r.db, r.id)
	guide := r.commitAs(t, "main", "docs/guide.md", "changed\n", "wip")
	setPushRules(t, r.db, r.id, model.PushRules{ProtectedPaths: []string{"docs/**"}})
	r.unchanged(t, "a protected path", func() {
		code, out := r.apply(t, "/commits/"+guide+"/revert", writer.token, `{}`)
		assertRefused(t, "a protected path", code, out.Error, "protected path: docs/guide.md")
	})

	setPushRules(t, r.db, r.id, model.PushRules{CommitMessagePattern: "^fix: "})
	r.unchanged(t, "a picked message", func() {
		code, out := r.apply(t, "/commits/"+guide+"/cherry-pick", writer.token, `{"base_branch":"feature"}`)
		if code == http.StatusCreated {
			t.Errorf("a picked message that breaks the pattern = %d %+v", code, out)
		}
	})
	if code, out := r.apply(t, "/commits/"+guide+"/revert", writer.token, `{}`); code != http.StatusCreated {
		t.Errorf("a revert, whose message the server words = %d %+v", code, out)
	}

	setPushRules(t, r.db, r.id, model.PushRules{})
	testutil.Exec(t, r.db, `INSERT INTO branch_protections (repo_id, pattern, require_pull_request) VALUES ($1, 'release/*', TRUE)`, r.id)
	r.unchanged(t, "a branch rule", func() {
		code, out := r.apply(t, "/commits/"+guide+"/revert", writer.token, `{"branch":"release/undo"}`)
		if code != http.StatusUnprocessableEntity {
			t.Errorf("a name a branch rule covers = %d %+v", code, out)
		}
	})
}

func TestCommitActions_TheDialogFollowsToThePullRequest(t *testing.T) {
	r := seedEditRepo(t)
	sha := r.commitAs(t, "main", "one.txt", "1\n", "one")
	send := func(form url.Values) *httptest.ResponseRecorder {
		return send(t, r.api, http.MethodPost, r.owner.token, "/api/v1/repos"+r.path+"/commits/"+sha+"/revert", form, true)
	}
	rr := send(url.Values{"base_branch": {"main"}, "branch": {"undo"}, "title": {"Undo"}, "body": {""}})
	if rr.Code != http.StatusNoContent || rr.Header().Get("HX-Redirect") != r.path+"/pulls/1" {
		t.Errorf("dialog = %d, redirect %q", rr.Code, rr.Header().Get("HX-Redirect"))
	}
}

func TestCommitActions_APullRequestThatCannotBeSavedTakesItsBranchAlong(t *testing.T) {
	r := seedEditRepo(t)
	sha := r.commitAs(t, "main", "one.txt", "1\n", "one")
	r.unchanged(t, "a body the database refuses", func() {
		nul := string([]byte{92}) + "u0000"
		if code, out := r.apply(t, "/commits/"+sha+"/revert", r.owner.token, `{"body":"`+nul+`"}`); code != http.StatusInternalServerError {
			t.Errorf("revert = %d %+v", code, out)
		}
	})
}

func assertNoBranch(t *testing.T, r raceRepo, name string) {
	t.Helper()
	if _, err := r.git.Reference(plumbing.NewBranchReferenceName(name), true); !errors.Is(err, plumbing.ErrReferenceNotFound) {
		t.Errorf("branch %s: %v", name, err)
	}
}

func TestCommitActions_ASecretOrAFullQuotaLeavesNothing(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)
	pc := testutil.NewPushClient(t, e.r.git)
	leak := pc.Commit(e.r.mainTip, map[string]string{"config/deploy.env": "k=" + awsKey + "\n"}, "leak")
	gone := pc.Commit(leak, map[string]string{"config/deploy.env": "k=\n"}, "remove the key")
	testutil.Exec(t, db, `UPDATE repositories SET default_branch = 'main' WHERE id = $1`, e.r.id)
	e.svcs.PushScan.WithScanner(func(*secretscan.Ruleset, string, []byte, int) ([]secretscan.Finding, error) { return nil, nil })
	e.push(t, pc, &packp.Command{Name: mainRef, Old: e.r.mainTip, New: gone})
	e.waitPostReceive(t, 1)
	e.svcs.PushScan.WithScanner(func(rules *secretscan.Ruleset, path string, content []byte, max int) ([]secretscan.Finding, error) {
		return rules.Scan(path, content, max), nil
	})
	rr := requestAPIBody(e.h, http.MethodPost, "/api/v1/repos"+e.r.path+"/commits/"+gone.String()+"/revert", e.r.owner.token, `{"branch":"undo"}`)
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "secret detected") {
		t.Errorf("a revert that brings a secret back = %d %s", rr.Code, rr.Body)
	}
	assertNoBranch(t, e.r, "undo")

	root := t.TempDir()
	h := newAPIRouterWithQuota(t, db, root, userStorageQuota)
	r := seedRaceRepo(t, db, root)
	testutil.Exec(t, db, `UPDATE repositories SET size_bytes = $2 WHERE id = $1`, r.id, httpQuotaBytes)
	rr = requestAPIBody(h, http.MethodPost, "/api/v1/repos"+r.path+"/commits/"+r.featureTip.String()+"/cherry-pick", r.owner.token, `{"base_branch":"main","branch":"undo"}`)
	if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "storage quota reached") {
		t.Errorf("a full quota = %d %s", rr.Code, rr.Body)
	}
	assertNoBranch(t, r, "undo")

	var pulls int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pull_requests WHERE repo_id IN ($1, $2)`, e.r.id, r.id).Scan(&pulls); err != nil || pulls != 0 {
		t.Errorf("%d pull requests, %v", pulls, err)
	}
}

func TestCommitActions_BansAndContributionLevels(t *testing.T) {
	r := seedEditRepo(t)
	sha := r.commitAs(t, "main", "one.txt", "1\n", "one")
	writer := seedWriter(t, r.db, r.id)
	testutil.Exec(t, r.db, `INSERT INTO repo_bans (repo_id, user_id) VALUES ($1, $2)`, r.id, writer.id)
	r.unchanged(t, "a banned writer", func() {
		if code, out := r.apply(t, "/commits/"+sha+"/revert", writer.token, `{}`); code != http.StatusForbidden {
			t.Errorf("a banned writer = %d %+v", code, out)
		}
	})
}

func TestCommitActions_AreClosedToAWorkflowToken(t *testing.T) {
	e := newCIPushEnv(t)
	bot, _ := testutil.SeedWorkflowToken(t, e.db, testutil.WorkflowJobSeed{
		RepoID: e.r.id, SHA: e.r.mainTip.String(), Permissions: map[string]string{"contents": "write", "pull-requests": "write"},
	})
	for _, path := range []string{"/commits/" + e.r.mainTip.String() + "/revert", "/commits/" + e.r.featureTip.String() + "/cherry-pick", "/pulls/1/revert"} {
		rr := requestAPIBody(e.h, http.MethodPost, "/api/v1/repos"+e.r.path+path, bot, `{"base_branch":"main"}`)
		if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "a workflow token can't use this route") {
			t.Errorf("%s = %d %s", path, rr.Code, rr.Body)
		}
	}
}

func TestCommitActions_SendOpenedAndNoSynchronize(t *testing.T) {
	e, c := newWebhookEventsEnv(t)
	rr := requestAPIBody(e.h, http.MethodPost, "/api/v1/repos"+e.r.path+"/commits/"+e.r.featureTip.String()+"/cherry-pick", e.r.owner.token, `{"base_branch":"main"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("cherry-pick = %d %s", rr.Code, rr.Body)
	}
	eventually(t, "the deliveries", func() bool {
		return len(c.payloads("create")) == 1 && len(c.payloads("pull_request")) >= 1
	})
	testutil.WaitForBackground(t)
	if got := c.payloads("pull_request"); len(got) != 1 || got[0]["action"] != "opened" {
		t.Errorf("pull_request deliveries = %v", got)
	}
}

func TestCommitActions_AnOlderPullRequestOfTheSameBranchHearsOfTheCommit(t *testing.T) {
	e, c := newWebhookEventsEnv(t)
	pick := func(base string) int {
		t.Helper()
		rr := requestAPIBody(e.h, http.MethodPost, "/api/v1/repos"+e.r.path+"/commits/"+e.r.featureTip.String()+"/cherry-pick", e.r.owner.token, `{"base_branch":"`+base+`","branch":"again"}`)
		var pr openedPull
		if rr.Code != http.StatusCreated || json.Unmarshal(rr.Body.Bytes(), &pr) != nil {
			t.Fatalf("cherry-pick = %d %s", rr.Code, rr.Body)
		}
		return pr.Number
	}
	pc := testutil.NewPushClient(t, e.r.git)
	older := pc.Commit(e.r.mainTip, map[string]string{"other.txt": "x"}, "other")
	e.push(t, pc, &packp.Command{Name: plumbing.NewBranchReferenceName("other"), New: older})
	first := pick("main")
	testutil.WaitForBackground(t)
	if err := e.r.git.Storer.RemoveReference(plumbing.NewBranchReferenceName("again")); err != nil {
		t.Fatal(err)
	}
	second := pick("other")
	heard := func(action string) (numbers []int) {
		for _, p := range c.payloads("pull_request") {
			if p["action"] == action {
				numbers = append(numbers, int(p["pull_request"].(map[string]any)["number"].(float64)))
			}
		}
		return numbers
	}
	eventually(t, "the older one's synchronize", func() bool { return len(heard("synchronize")) > 0 })
	testutil.WaitForBackground(t)
	if got := heard("synchronize"); len(got) != 1 || got[0] != first {
		t.Errorf("synchronize for %v, want only #%d and not #%d", got, first, second)
	}
}
