package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func (f *stackFixture) page(t *testing.T, path string) string {
	t.Helper()
	return getPage(t, f.api, f.owner.token, f.path+path)
}

// reset is a force push of branch back to another branch's tip.
func (f *stackFixture) reset(t *testing.T, branch, to string) {
	t.Helper()
	ref := plumbing.NewHashReference(plumbing.NewBranchReferenceName(branch), branchHash(t, f.git, to))
	if err := f.git.Storer.SetReference(ref); err != nil {
		t.Fatal(err)
	}
}

func (f *stackFixture) restackHTMX(number int) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/repos"+f.path+"/pulls/"+strconv.Itoa(number)+"/restack", nil)
	req.Header.Set("Authorization", "Bearer "+f.owner.token)
	req.Header.Set("HX-Request", "true")
	rr := httptest.NewRecorder()
	f.api.ServeHTTP(rr, req)
	return rr
}

func wantOn(t *testing.T, where, html string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(html, w) {
			t.Errorf("%s lacks %q", where, w)
		}
	}
}

func wantNotOn(t *testing.T, where, html string, absent ...string) {
	t.Helper()
	for _, a := range absent {
		if strings.Contains(html, a) {
			t.Errorf("%s has %q", where, a)
		}
	}
}

func TestPullPages_ShowTheStack(t *testing.T) {
	f := newStackFixture(t)
	const section, menu = `id="stack-heading"`, `aria-label="Pull requests in this stack"`

	conversation := f.page(t, "/pulls/2")
	wantOn(t, "conversation", conversation, section, menu, "2 of 3", "Ready to merge 2 pull requests", "Squash and merge 2", "stays open and is restacked")
	wantNotOn(t, "conversation", conversation, "Update branch")
	wantOn(t, "overview", conversation, `hx-get="`+f.path+`/pulls/1"`, `id="repo-sections"`, `data-visit-number="2"`, "hx-history-elt")
	wantOn(t, "conversation tab", f.page(t, "/pulls/2/conversation"), `href="`+f.path+`/pulls/1/conversation"`)
	for _, tab := range []string{"commits", "checks", "files"} {
		html := f.page(t, "/pulls/2/"+tab)
		wantOn(t, tab, html, menu, `href="`+f.path+`/pulls/1/`+tab+`"`, `hx-get="`+f.path+`/pulls/3/`+tab+`"`)
		wantNotOn(t, tab, html, section)
	}
	wantOn(t, "list", f.page(t, "/pulls"), "Stack: #1 ← #2 ← #3", "1/3", "2/3", "3/3")

	if err := f.code.CreateBranch(t.Context(), service.FullViewOf(f.owner.name, f.name), "lone", "main"); err != nil {
		t.Fatal(err)
	}
	f.commit(t, "lone", "lone.txt", "x\n")
	f.open(t, "lone", "main")
	for _, tab := range []string{"", "/commits", "/checks", "/files"} {
		wantNotOn(t, "unstacked"+tab, f.page(t, "/pulls/4"+tab), section, menu, "Stack merge order", "/restack")
	}
}

func TestPullPage_StackedOnABlockedPullRequest(t *testing.T) {
	f := newStackFixture(t)
	f.protect(t, "main", `require_status_checks = '{ci}'`)
	for _, b := range []string{"b", "c"} {
		f.status(t, b)
	}
	html := f.page(t, "/pulls/3")
	wantOn(t, "conversation", html, "can&#39;t merge", "merges together with #1", "Waiting on 1 check", "1/1 checks", "Enable auto-merge")
	wantNotOn(t, "conversation", html, "Confirm merge")
	wantOn(t, "files", f.page(t, "/pulls/3/files"), "#1 below can&#39;t merge")
}

func TestPullPage_StackConflictIsToldOnThePullRequestThatHasIt(t *testing.T) {
	f := newStackFixture(t)
	f.commit(t, "main", "b.txt", "other\n")
	wantOn(t, "b", f.page(t, "/pulls/2"), "This branch has conflicts with", "cz stack sync")
	wantNotOn(t, "b", f.page(t, "/pulls/2"), "resolve-conflicts")
	c := f.page(t, "/pulls/3")
	wantOn(t, "c", c, "merges together with #2", "Conflicts with main", "This branch has no conflicts with")
	wantNotOn(t, "c", c, "This branch has conflicts with")
	if rr := requestAPI(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls/2/resolve-conflicts", f.owner.token); rr.Code == http.StatusOK || rr.Code == http.StatusNoContent {
		t.Errorf("the resolver wrote to a member above the bottom: %d", rr.Code)
	}
}

func TestRestackButton_SwapsTheMergeBox(t *testing.T) {
	const box = `<section id="merge-box"`
	t.Run("done", func(t *testing.T) {
		f := newStackFixture(t)
		f.commit(t, "a", "a2.txt", "a2\n")
		wantOn(t, "out of date", f.page(t, "/pulls/2"), `data-merge-note="out-of-date"`, "1 new commit", "/pulls/2/restack")
		if rr := f.restackHTMX(2); rr.Code != http.StatusNoContent {
			t.Fatalf("restack: %d %s, want 204", rr.Code, rr.Body)
		}
		wantNotOn(t, "restacked", f.page(t, "/pulls/2"), "out-of-date")
	})
	t.Run("nothing to do", func(t *testing.T) {
		f := newStackFixture(t)
		rr := f.restackHTMX(2)
		if rr.Code != http.StatusOK || !strings.HasPrefix(rr.Body.String(), box) || !strings.Contains(rr.Header().Get("HX-Trigger"), "up to date") {
			t.Errorf("got %d, trigger %q, body %.80s; want the box and a toast", rr.Code, rr.Header().Get("HX-Trigger"), rr.Body)
		}
	})
	t.Run("refused", func(t *testing.T) {
		f := newStackFixture(t)
		f.commit(t, "a", "b.txt", "clash\n")
		rr := f.restackHTMX(2)
		if rr.Code != http.StatusOK || !strings.HasPrefix(rr.Body.String(), box) {
			t.Fatalf("got %d, body %.80s; want the box", rr.Code, rr.Body)
		}
		wantOn(t, "the box", rr.Body.String(), `data-merge-note="needs-restack"`, "conflict in b.txt", "cz stack sync", "git merge --ff-only origin/b")
		wantNotOn(t, "the box", rr.Body.String(), "Try again")
		wantOn(t, "the one above", f.page(t, "/pulls/3"), "merges together with #2", "Needs restack")
	})
}

func TestNeedsRestack_OffersARetryOnlyWhenItCouldWork(t *testing.T) {
	f := newStackFixture(t)
	old := branchHash(t, f.git, "a").String()
	if err := f.code.CreateBranch(context.Background(), service.FullViewOf(f.owner.name, f.name), "a-old", "a"); err != nil {
		t.Fatal(err)
	}
	f.commit(t, "a", "b.txt", "clash\n")
	if code, _ := f.restack(2); code != http.StatusUnprocessableEntity {
		t.Fatalf("restack: %d, want 422", code)
	}
	objects := countObjects(t, f)
	html := f.page(t, "/pulls/2")
	wantNotOn(t, "still conflicting", html, "Try again")
	wantOn(t, "still conflicting", html, " --onto origin/a "+old[:12], "--force-with-lease=b:"+branchHash(t, f.git, "b").String()[:12]+" origin b")
	if n := countObjects(t, f); n != objects {
		t.Errorf("viewing the page wrote %d objects", n-objects)
	}

	f.reset(t, "a", "a-old")
	f.commit(t, "a", "elsewhere.txt", "a\n")
	wantOn(t, "conflict gone", f.page(t, "/pulls/2"), "Needs restack", "Try again")
	if code, body := f.restack(2); code != http.StatusOK {
		t.Errorf("retry: %d %s, want 200", code, body)
	}
}

func countObjects(t *testing.T, f *stackFixture) int {
	t.Helper()
	it, err := f.git.Storer.IterEncodedObjects(plumbing.AnyObject)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	if err := it.ForEach(func(plumbing.EncodedObject) error { n++; return nil }); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPullPage_ParentRewritten(t *testing.T) {
	f := newStackFixture(t)
	f.reset(t, "a", "main")
	f.commit(t, "a", "rewritten.txt", "a\n")
	html := f.page(t, "/pulls/2")
	wantOn(t, "conversation", html, "was rewritten, and this branch still has its old commits", "1 commit")
	wantNotOn(t, "conversation", html, "Confirm merge")
}
