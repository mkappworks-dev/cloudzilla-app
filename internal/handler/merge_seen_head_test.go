package handler_test

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const headMovedMsg = "has new commits: reload the page and look at them first"

var (
	mergeValsRE     = regexp.MustCompile(`state: 'merged',[^}]*head_sha: "([0-9a-f]*)", stack_head_shas: "([0-9a-f,]*)"`)
	queueValsRE     = regexp.MustCompile(`stringify\(\{ merge_strategy: strategy,[^}]*head_sha: "([0-9a-f]*)", stack_head_shas: "([0-9a-f,]*)"`)
	autoMergeValsRE = regexp.MustCompile(`auto_merge: 'enable',[^}]*head_sha: "([0-9a-f]*)"`)
)

func shownHeads(t *testing.T, api http.Handler, token, path string) url.Values {
	t.Helper()
	page := requestAPI(api, http.MethodGet, path, token).Body.String()
	assertContains(t, page, `hx-on::response:error="if(ctx.response.status===409)`)
	m := mergeValsRE.FindStringSubmatch(html.UnescapeString(page))
	if m == nil {
		t.Fatalf("no merge button that names its commits on %s", path)
	}
	return url.Values{"head_sha": {m[1]}, "stack_head_shas": {m[2]}}
}

func pageMerge(api http.Handler, token, path, strategy string, heads url.Values) *httptest.ResponseRecorder {
	form := url.Values{"state": {"merged"}, "merge_strategy": {strategy}}
	for k, v := range heads {
		form[k] = v
	}
	return pageRequest(api, http.MethodPatch, token, path, form)
}

func pageQueue(api http.Handler, token, path string, heads url.Values) *httptest.ResponseRecorder {
	form := url.Values{"merge_strategy": {"squash"}}
	for k, v := range heads {
		form[k] = v
	}
	return pageRequest(api, http.MethodPost, token, path+"/queue", form)
}

func shownQueueHeads(t *testing.T, api http.Handler, token, path string) url.Values {
	t.Helper()
	page := requestAPI(api, http.MethodGet, path, token).Body.String()
	m := queueValsRE.FindStringSubmatch(html.UnescapeString(page))
	if m == nil {
		t.Fatalf("no queue button that names its commits on %s", path)
	}
	return url.Values{"head_sha": {m[1]}, "stack_head_shas": {m[2]}}
}

func pageRequest(api http.Handler, method, token, path string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1/repos"+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	return rr
}

func pullHash(t *testing.T, git *gogit.Repository, number int) string {
	t.Helper()
	ref, err := git.Reference(service.PullHeadRef(number), true)
	if err != nil {
		t.Fatal(err)
	}
	return ref.Hash().String()
}

func wantHeadMoved(t *testing.T, rr *httptest.ResponseRecorder) {
	t.Helper()
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), headMovedMsg) {
		t.Errorf("got %d %s, want 409 that says new commits arrived", rr.Code, rr.Body)
	}
}

func TestMergePull_FromThePageMergesOnlyTheHeadItShows(t *testing.T) {
	for _, strategy := range []string{"merge", "squash", "rebase", "ff"} {
		t.Run(strategy, func(t *testing.T) {
			f := newStackFixture(t)
			if strategy != "ff" {
				f.commit(t, "main", "later.txt", "later\n")
			}
			path := f.path + "/pulls/1"
			shown := shownHeads(t, f.api, f.owner.token, path)
			f.commit(t, "a", "pushed.txt", "pushed\n")
			before := branchHash(t, f.git, "main")

			wantHeadMoved(t, pageMerge(f.api, f.owner.token, path, strategy, shown))
			if got := branchHash(t, f.git, "main"); got != before || f.pull(t, 1).State != model.PRStateOpen {
				t.Errorf("main = %s, state = %s; want nothing merged", got, f.pull(t, 1).State)
			}

			if rr := pageMerge(f.api, f.owner.token, path, strategy, shownHeads(t, f.api, f.owner.token, path)); rr.Code != http.StatusNoContent {
				t.Errorf("after a reload: %d %s", rr.Code, rr.Body)
			}
		})
	}
}

func TestMergePull_FromThePageNeedsTheHead(t *testing.T) {
	f := newStackFixture(t)
	wantHeadMoved(t, pageMerge(f.api, f.owner.token, f.path+"/pulls/1", "squash", nil))
}

func TestMergePull_FromAForkMergesOnlyTheHeadThatThePageShows(t *testing.T) {
	db := testutil.OpenTestDB(t)
	root := t.TempDir()
	api := newAPIRouterAt(t, db, root)
	f := forkWithBranch(t, db, api, root)
	openForkPullViaAPI(t, api, f)
	path := f.path + "/pulls/1"
	shown := shownHeads(t, api, f.owner.token, path)

	if err := f.git.Storer.SetReference(plumbing.NewHashReference("refs/pull/1/head", f.featureTip)); err != nil {
		t.Fatal(err)
	}
	wantHeadMoved(t, pageMerge(api, f.owner.token, path, "merge", shown))
	if got := branchHash(t, f.git, "main"); got != f.mainTip {
		t.Errorf("main moved to %s", got)
	}
}

func TestMergeStack_FromThePageMergesOnlyTheHeadsItShows(t *testing.T) {
	for _, branch := range []string{"a", "b", "c"} {
		t.Run(branch, func(t *testing.T) {
			f := newStackFixture(t)
			path := f.path + "/pulls/3"
			shown := shownHeads(t, f.api, f.owner.token, path)
			if want := branchHash(t, f.git, "a").String() + "," + branchHash(t, f.git, "b").String(); shown.Get("stack_head_shas") != want {
				t.Fatalf("stack_head_shas = %q, want %q", shown.Get("stack_head_shas"), want)
			}
			f.commit(t, branch, "pushed.txt", "pushed\n")
			before := branchHash(t, f.git, "main")

			wantHeadMoved(t, pageMerge(f.api, f.owner.token, path, "squash", shown))
			if branch == "a" {
				pushed := branchHash(t, f.git, "a")
				f.reset(t, "a", "main")
				wantHeadMoved(t, pageMerge(f.api, f.owner.token, path, "squash", shown))
				if err := f.git.Storer.SetReference(plumbing.NewHashReference("refs/heads/a", pushed)); err != nil {
					t.Fatal(err)
				}
			}
			if got := branchHash(t, f.git, "main"); got != before {
				t.Errorf("main moved to %s", got)
			}

			if rr := pageMerge(f.api, f.owner.token, path, "squash", shownHeads(t, f.api, f.owner.token, path)); rr.Code != http.StatusNoContent {
				t.Errorf("after a reload: %d %s", rr.Code, rr.Body)
			}
		})
	}
}

func TestMergeStack_ABoxWithoutItsPageNamesNoHead(t *testing.T) {
	f := newStackFixture(t)
	rr := f.restackHTMX(2)
	m := mergeValsRE.FindStringSubmatch(html.UnescapeString(rr.Body.String()))
	if rr.Code != http.StatusOK || m == nil || m[1] != "" || m[2] != "" {
		t.Fatalf("restack = %d, named heads %q; want a merge button without any", rr.Code, m)
	}
	wantHeadMoved(t, pageMerge(f.api, f.owner.token, f.path+"/pulls/2", "squash", nil))
}

func TestMergePull_AMissingHeadIsNotNewCommits(t *testing.T) {
	f := newQueueFixture(t)
	testutil.Exec(t, f.db, `DELETE FROM branch_protections WHERE repo_id = $1`, f.id)
	f.single(t, "single")
	path := f.path + "/pulls/4"
	shown := shownHeads(t, f.api, f.owner.token, path)
	if err := f.git.Storer.RemoveReference(plumbing.NewBranchReferenceName("single")); err != nil {
		t.Fatal(err)
	}
	if rr := pageMerge(f.api, f.owner.token, path, "squash", shown); rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "can't be read") {
		t.Errorf("got %d %s", rr.Code, rr.Body)
	}
}

func TestMergeStack_RefusesAnotherSetOfPullRequests(t *testing.T) {
	f := newStackFixture(t)
	a, b := branchHash(t, f.git, "a").String(), branchHash(t, f.git, "b").String()
	for number, body := range map[int]string{
		1: `"head_sha":"` + a + `","stack_head_shas":["` + b + `"]`,
		2: `"head_sha":"` + b + `","stack_head_shas":[]`,
	} {
		code, got := f.patch(number, `{"state":"merged","merge_strategy":"squash",`+body+`}`)
		if code != http.StatusConflict || !strings.Contains(got, "aren't the ones you looked at") {
			t.Errorf("#%d: %d %s", number, code, got)
		}
	}
}

func TestMergePull_AdminBypassMergesOnlyTheHeadThatThePageShows(t *testing.T) {
	f := newQueueFixture(t)
	testutil.Exec(t, f.db, `UPDATE branch_protections SET allow_admin_bypass = TRUE WHERE repo_id = $1`, f.id)
	f.single(t, "single")
	f.status(t, "a")
	for number, branch := range map[int]string{1: "a", 4: "single"} {
		path := f.path + "/pulls/" + strconv.Itoa(number)
		shown := shownHeads(t, f.api, f.owner.token, path)
		f.commit(t, branch, "pushed.txt", "pushed\n")
		before := branchHash(t, f.git, "main")

		wantHeadMoved(t, pageMerge(f.api, f.owner.token, path, "squash", shown))
		if got := branchHash(t, f.git, "main"); got != before {
			t.Errorf("#%d: main moved to %s", number, got)
		}
	}
	var bypasses int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND target_id = $2`,
		model.AuditActionBranchProtectionBypass, f.id).Scan(&bypasses); err != nil || bypasses != 0 {
		t.Errorf("audited bypasses = %d, %v; want none for a refused merge", bypasses, err)
	}
}

func TestMergePull_HeadSHAIsOptionalInTheAPI(t *testing.T) {
	f := newStackFixture(t)
	path := func(n int) string { return "/api/v1/repos" + f.path + "/pulls/" + strconv.Itoa(n) }
	old := branchHash(t, f.git, "a").String()
	f.commit(t, "a", "pushed.txt", "pushed\n")

	wantHeadMoved(t, requestAPIBody(f.api, http.MethodPatch, path(1), f.owner.token, `{"state":"merged","merge_strategy":"squash","head_sha":"`+old+`"}`))
	now := branchHash(t, f.git, "a").String()
	if rr := requestAPIBody(f.api, http.MethodPatch, path(1), f.owner.token, `{"state":"merged","merge_strategy":"squash","head_sha":"`+now+`"}`); rr.Code != http.StatusOK {
		t.Errorf("with the head: %d %s", rr.Code, rr.Body)
	}
	if rr := requestAPIBody(f.api, http.MethodPatch, path(3), f.owner.token, `{"state":"merged","merge_strategy":"squash"}`); rr.Code != http.StatusOK {
		t.Errorf("without one: %d %s", rr.Code, rr.Body)
	}
}

func TestMergeQueue_FromThePageAddsOnlyTheHeadsItShows(t *testing.T) {
	for _, branch := range []string{"a", "b", "c"} {
		t.Run(branch, func(t *testing.T) {
			f := newQueueFixture(t)
			for _, b := range []string{"a", "b", "c"} {
				f.status(t, b)
			}
			path := f.path + "/pulls/3"
			shown := shownQueueHeads(t, f.api, f.owner.token, path)
			want := url.Values{
				"head_sha":        {branchHash(t, f.git, "c").String()},
				"stack_head_shas": {branchHash(t, f.git, "a").String() + "," + branchHash(t, f.git, "b").String()},
			}
			if !reflect.DeepEqual(shown, want) {
				t.Fatalf("the button names %v, want %v", shown, want)
			}
			f.commit(t, branch, "pushed.txt", "pushed\n")
			for _, b := range []string{"a", "b", "c"} {
				f.status(t, b)
			}

			wantHeadMoved(t, pageQueue(f.api, f.owner.token, path, shown))
			if line := f.line(t); len(line) != 0 {
				t.Errorf("queue = %v, want nothing added", line)
			}

			if rr := pageQueue(f.api, f.owner.token, path, shownQueueHeads(t, f.api, f.owner.token, path)); rr.Code != http.StatusNoContent {
				t.Errorf("after a reload: %d %s", rr.Code, rr.Body)
			}
		})
	}
}

func TestMergeQueue_ABoxWithoutItsPageNamesNoHead(t *testing.T) {
	f := newQueueFixture(t)
	for _, b := range []string{"a", "b"} {
		f.status(t, b)
	}
	rr := f.restackHTMX(2)
	m := queueValsRE.FindStringSubmatch(html.UnescapeString(rr.Body.String()))
	if rr.Code != http.StatusOK || m == nil || m[1] != "" || m[2] != "" {
		t.Fatalf("restack = %d, named heads %q; want a queue button without any", rr.Code, m)
	}
	for name, heads := range map[string]url.Values{"empty": {"head_sha": {""}, "stack_head_shas": {""}}, "absent": nil} {
		t.Run(name, func(t *testing.T) {
			wantHeadMoved(t, pageQueue(f.api, f.owner.token, f.path+"/pulls/2", heads))
			if line := f.line(t); len(line) != 0 {
				t.Errorf("queue = %v, want nothing added", line)
			}
		})
	}
}

func TestMergeQueue_NamingHeadsIsOptionalInTheAPI(t *testing.T) {
	f := newQueueFixture(t)
	old := branchHash(t, f.git, "a").String()
	f.commit(t, "a", "pushed.txt", "pushed\n")
	for _, b := range []string{"a", "b", "c"} {
		f.status(t, b)
	}
	a, b := branchHash(t, f.git, "a").String(), branchHash(t, f.git, "b").String()
	path := "/api/v1/repos" + f.path + "/pulls/2/queue"
	add := func(fields string) *httptest.ResponseRecorder {
		return requestAPIBody(f.api, http.MethodPost, path, f.owner.token, `{"merge_strategy":"squash"`+fields+`}`)
	}

	wantHeadMoved(t, add(`,"head_sha":"`+a+`"`))
	wantHeadMoved(t, add(`,"stack_head_shas":["`+old+`"]`))
	wantHeadMoved(t, add(`,"head_sha":"`+b+`","stack_head_shas":["`+old+`"]`))
	for _, below := range []string{``, `"` + a + `","` + b + `"`} {
		rr := add(`,"head_sha":"` + b + `","stack_head_shas":[` + below + `]`)
		if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "aren't the ones you looked at") {
			t.Errorf("below [%s]: %d %s", below, rr.Code, rr.Body)
		}
	}
	if line := f.line(t); len(line) != 0 {
		t.Fatalf("queue = %v, want nothing added", line)
	}

	for _, fields := range []string{``, `,"head_sha":"` + b + `"`, `,"head_sha":"` + b + `","stack_head_shas":["` + a + `"]`} {
		if rr := add(fields); rr.Code != http.StatusCreated {
			t.Errorf("with %q: %d %s", fields, rr.Code, rr.Body)
		}
		if rr := requestAPI(f.api, http.MethodDelete, path, f.owner.token); rr.Code != http.StatusNoContent {
			t.Fatalf("remove: %d %s", rr.Code, rr.Body)
		}
	}
}

func TestMergeQueue_FromAForkAddsOnlyTheHeadThatThePageShows(t *testing.T) {
	db := testutil.OpenTestDB(t)
	root := t.TempDir()
	api := newAPIRouterAt(t, db, root)
	f := forkWithBranch(t, db, api, root)
	openForkPullViaAPI(t, api, f)
	testutil.Exec(t, db, `INSERT INTO branch_protections (repo_id, pattern, require_status_checks, merge_queue) VALUES ($1, 'main', '{ci}', TRUE)`, f.id)
	head := pullHash(t, f.git, 1)
	if rr := requestAPIBody(api, http.MethodPost, "/api/v1/repos"+f.path+"/statuses/"+head, f.owner.token, `{"state":"success","context":"ci"}`); rr.Code != http.StatusCreated {
		t.Fatalf("status: %d %s", rr.Code, rr.Body)
	}
	path := f.path + "/pulls/1"
	shown := shownQueueHeads(t, api, f.owner.token, path)
	if shown.Get("head_sha") != head {
		t.Errorf("the button names %q, want %s", shown.Get("head_sha"), head)
	}

	if err := f.git.Storer.SetReference(plumbing.NewHashReference("refs/pull/1/head", f.featureTip)); err != nil {
		t.Fatal(err)
	}
	wantHeadMoved(t, pageQueue(api, f.owner.token, path, shown))
	if n := countRows(t, db, `SELECT COUNT(*) FROM merge_queue_entry_pulls p JOIN pull_requests r ON r.id = p.pull_id WHERE r.repo_id = $1`, f.id); n != 0 {
		t.Errorf("%d pull requests in the queue, want none", n)
	}
}

func TestAutoMerge_FromAForkNamesOnlyTheHeadThatThePageShows(t *testing.T) {
	db := testutil.OpenTestDB(t)
	root := t.TempDir()
	api := newAPIRouterAt(t, db, root)
	f := forkWithBranch(t, db, api, root)
	openForkPullViaAPI(t, api, f)
	testutil.Exec(t, db, `INSERT INTO branch_protections (repo_id, pattern, require_status_checks) VALUES ($1, 'main', '{ci}')`, f.id)
	path := f.path + "/pulls/1"
	named := func(body string) string {
		t.Helper()
		m := autoMergeValsRE.FindStringSubmatch(html.UnescapeString(body))
		if m == nil {
			t.Fatal("no auto-merge button")
		}
		return m[1]
	}
	enable := func(head string) *httptest.ResponseRecorder {
		return pageRequest(api, http.MethodPatch, f.owner.token, path, url.Values{"auto_merge": {"enable"}, "auto_merge_strategy": {"squash"}, "head_sha": {head}})
	}

	shown := named(requestAPI(api, http.MethodGet, path, f.owner.token).Body.String())
	if head := pullHash(t, f.git, 1); shown != head {
		t.Errorf("the page names %q, want %s", shown, head)
	}
	redrawn := named(pageRequest(api, http.MethodPost, f.owner.token, path+"/restack", nil).Body.String())
	if redrawn != "" {
		t.Errorf("the redrawn box names %q, want no commit", redrawn)
	}
	wantHeadMoved(t, enable(redrawn))
	if n := countRows(t, db, `SELECT COUNT(*) FROM pull_requests WHERE repo_id = $1 AND auto_merge_enabled`, f.id); n != 0 {
		t.Error("auto-merge is on for a commit that the page didn't show")
	}
	if rr := enable(shown); rr.Code != http.StatusNoContent {
		t.Errorf("with the head that the page shows: %d %s", rr.Code, rr.Body)
	}
}
