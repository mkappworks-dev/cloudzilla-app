package handler_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (f *stackFixture) branch(t *testing.T, name, from string) {
	t.Helper()
	if err := f.code.CreateBranch(context.Background(), service.FullViewOf(f.owner.name, f.name), name, from); err != nil {
		t.Fatal(err)
	}
	f.commit(t, name, name+".txt", name+"\n")
}

func (f *stackFixture) newPull(t *testing.T, token, base, head string) (page, compare string) {
	t.Helper()
	for i, path := range []string{
		"/pulls/new?" + url.Values{"base": {base}, "head": {head}}.Encode(),
		"/pulls/new/compare?" + url.Values{"base_branch": {base}, "head_branch": {head}}.Encode(),
	} {
		rr := requestAPI(f.api, http.MethodGet, f.path+path, token)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rr.Code, rr.Body)
		}
		if i == 0 {
			page = rr.Body.String()
		} else {
			compare = rr.Body.String()
		}
	}
	return page, compare
}

const newStackHeading, emptyStackSlot = `id="stack-heading"`, `x-init="stack = &#34;&#34;"`

func TestPageNewPull_DrawsTheStackItWillJoin(t *testing.T) {
	f := newStackFixture(t)
	f.branch(t, "d", "c")

	page, compare := f.newPull(t, f.owner.token, "c", "d")
	for where, html := range map[string]string{"page": page, "compare": compare} {
		wantOn(t, where, html, newStackHeading, "4 of 4", "This pull request", "Will stack on #3 C.",
			`href="`+f.path+`/pulls/3"`, `href="`+f.path+`/pulls/1"`, "stack = &#34;Stack 4 of 4&#34;")
		wantNotOn(t, where, html, "data-pull-switch", "Comparing ")
	}
	wantOn(t, "compare", compare, `id="compare-stack"`, `hx-swap-oob="true"`)

	f.open(t, "d", "c")
	wantOn(t, "the pull request", f.page(t, "/pulls/4"), "4 of 4")
}

func TestPageNewPull_LeavesTheStackOutWhenItWontJoin(t *testing.T) {
	f := newStackFixture(t)
	f.branch(t, "d", "c")
	f.branch(t, "b2", "b")
	reader := seedSignedInUser(t, f.db)

	for name, tc := range map[string]struct{ token, base, head string }{
		"no pull request from the base": {f.owner.token, "main", "d"},
		"the base already has a child":  {f.owner.token, "b", "b2"},
		"the viewer can't write":        {reader.token, "c", "d"},
		"nothing to merge":              {f.owner.token, "c", "a"},
		"missing head":                  {f.owner.token, "c", "gone"},
	} {
		page, compare := f.newPull(t, tc.token, tc.base, tc.head)
		for where, html := range map[string]string{"page": page, "compare": compare} {
			wantNotOn(t, name+": "+where, html, newStackHeading, "Will stack on")
			wantOn(t, name+": "+where, html, `id="compare-stack"`, emptyStackSlot)
		}
	}
}

func TestComparePage_NeverDrawsAStack(t *testing.T) {
	f := newStackFixture(t)
	f.branch(t, "d", "c")

	html := f.page(t, "/compare/c...d")
	wantOn(t, "compare page", html, "Comparing ", "Able to merge")
	wantNotOn(t, "compare page", html, newStackHeading, "Will stack on", "compare-stack")
}

func TestPageNewPull_WorksWhenTheStackLookupFails(t *testing.T) {
	f := newStackFixtureOn(t, testutil.OpenFreshTestDB(t))
	f.branch(t, "d", "c")
	testutil.Exec(t, f.db, `ALTER TABLE pull_stacks RENAME TO pull_stacks_gone`)

	page, compare := f.newPull(t, f.owner.token, "c", "d")
	for where, html := range map[string]string{"page": page, "compare": compare} {
		wantOn(t, where, html, "Able to merge", emptyStackSlot)
		wantNotOn(t, where, html, newStackHeading, "Will stack on")
	}
}
