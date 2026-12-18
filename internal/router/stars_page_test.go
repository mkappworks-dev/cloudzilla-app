package router_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// starRepo seeds a public repo of owner named name and stars it for starrer.
func (e transferEnv) starRepo(t *testing.T, owner, starrer transferAccount, name, lang, desc string) {
	t.Helper()
	id := testutil.SeedRepo(t, e.db, owner.id, owner.name, testutil.UniqueSuffix(t))
	testutil.Exec(t, e.db, `UPDATE repositories SET name = $2, primary_language = NULLIF($3, ''), description = $4 WHERE id = $1`, id, name, lang, desc)
	testutil.Exec(t, e.db, `INSERT INTO stars (user_id, repo_id) VALUES ($1, $2)`, starrer.id, id)
}

func (e transferEnv) getStars(t *testing.T, a transferAccount, query string) string {
	t.Helper()
	rr := serve(e.h, browserRequest(http.MethodGet, "/stars"+query, a.session, nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /stars%s = %d", query, rr.Code)
	}
	return rr.Body.String()
}

func TestAccountStars_SearchAndSortComposeWithTheChips(t *testing.T) {
	e := newTransferEnv(t)
	me, owner := e.account(t), e.account(t)
	e.starRepo(t, owner, me, "zz-gopher", "Go", "a parser")
	e.starRepo(t, owner, me, "aa-crab", "Rust", "a tracer")

	body := e.getStars(t, me, "?q=parser&sort=name")
	if !strings.Contains(body, "zz-gopher") || strings.Contains(body, "aa-crab") {
		t.Error("q=parser should list only the repo whose description matches")
	}
	for _, chip := range []string{
		`href="/stars?q=parser&amp;sort=name"`,
		`href="/stars?language=Go&amp;q=parser&amp;sort=name"`,
		`href="/stars?language=Rust&amp;q=parser&amp;sort=name"`,
	} {
		if !strings.Contains(body, chip) {
			t.Errorf("the chips should come from every star and keep the search and sort; missing %s", chip)
		}
	}
	if !strings.Contains(body, `<option value="name" selected>Name</option>`) || !strings.Contains(body, `value="parser"`) {
		t.Error("the toolbar should show the current search and sort")
	}

	body = e.getStars(t, me, "?language=Rust&sort=name")
	if !strings.Contains(body, `<input type="hidden" name="language" value="Rust">`) {
		t.Error("the search form should keep the language")
	}
	if strings.Contains(body, "zz-gopher") || !strings.Contains(body, "aa-crab") {
		t.Error("language=Rust should list only the Rust repo")
	}

	body = e.getStars(t, me, "?sort=name")
	if strings.Index(body, "aa-crab") > strings.Index(body, "zz-gopher") {
		t.Error("sort=name should list aa-crab first")
	}
	if strings.Contains(e.getStars(t, me, "?sort=bogus"), "failed sanitization") {
		t.Error("an attribute was blanked by templ")
	}
}

func TestAccountStars_PagingKeepsTheFiltersAndClamps(t *testing.T) {
	e := newTransferEnv(t)
	me, owner := e.account(t), e.account(t)
	for i := range 31 {
		e.starRepo(t, owner, me, fmt.Sprintf("pg%02d", i), "Go", "")
	}
	e.starRepo(t, owner, me, "other", "Rust", "")

	page1 := e.getStars(t, me, "?q=pg&sort=name")
	if !strings.Contains(page1, "/pg29\"") || strings.Contains(page1, "/pg30\"") {
		t.Error("page 1 should hold the first 30 matches")
	}
	if !strings.Contains(page1, `href="/stars?page=2&amp;q=pg&amp;sort=name"`) || !strings.Contains(page1, "Page 1 of 2") {
		t.Error("the Next link should keep the search and sort")
	}
	langs := func(body string) bool {
		return strings.Contains(body, `href="/stars?language=Go&amp;q=pg&amp;sort=name"`) &&
			strings.Contains(body, `href="/stars?language=Rust&amp;q=pg&amp;sort=name"`)
	}
	if !langs(page1) {
		t.Error("page 1 should show every language chip")
	}

	past := e.getStars(t, me, "?q=pg&sort=name&page=99")
	if !strings.Contains(past, "Page 2 of 2") || !strings.Contains(past, "/pg30\"") || strings.Contains(past, "/pg29\"") {
		t.Error("a page past the end should clamp to the last page")
	}
	if !strings.Contains(past, `href="/stars?q=pg&amp;sort=name"`) {
		t.Error("the Previous link should keep the search and sort")
	}
	if !langs(past) {
		t.Error("the chips should not change with the page")
	}
}

func TestAccountStars_NoMatchAndEmptyStates(t *testing.T) {
	e := newTransferEnv(t)
	me, owner := e.account(t), e.account(t)

	if body := e.getStars(t, me, ""); !strings.Contains(body, "No starred repositories.") {
		t.Error("a user with no stars should see the empty state")
	}

	e.starRepo(t, owner, me, "something", "Go", "")
	body := e.getStars(t, me, "?q=nothing-like-it&sort=stars")
	if strings.Contains(body, "No starred repositories.") {
		t.Error("a search with no match should not say the user has no stars")
	}
	if !strings.Contains(body, "No starred repositories match “nothing-like-it”.") {
		t.Error("a search with no match should name the search")
	}
	if !strings.Contains(body, `href="/stars?sort=stars" class="underline underline-offset-2">Clear search</a>`) {
		t.Error("Clear search should drop the search and keep the sort")
	}
}
