package router_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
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

	body := e.getStars(t, me, "")
	if !strings.Contains(body, "You haven’t starred any repositories yet.") || !strings.Contains(body, `href="/explore"`) {
		t.Error("a user with no stars should see the empty state with a way to explore")
	}
	if body := e.getStars(t, me, "?q=anything"); !strings.Contains(body, "You haven’t starred any repositories yet, so there is nothing to search.") {
		t.Error("a search by a user with no stars should say there is nothing to search")
	}

	e.starRepo(t, owner, me, "something", "Go", "")
	body = e.getStars(t, me, "?q=nothing-like-it&sort=stars")
	if strings.Contains(body, "starred any repositories yet") {
		t.Error("a search with no match should not say the user has no stars")
	}
	if !strings.Contains(body, "No starred repositories match “nothing-like-it”.") {
		t.Error("a search with no match should name the search")
	}
	if !strings.Contains(body, `href="/stars?sort=stars" class="whitespace-nowrap underline underline-offset-2">Clear search</a>`) {
		t.Error("Clear search should drop the search and keep the sort")
	}
}

func (e transferEnv) unstar(t *testing.T, a transferAccount, fullName, returnURL string) *httptest.ResponseRecorder {
	t.Helper()
	target := "/api/repos/" + fullName + "/star"
	if returnURL != "" {
		target += "?return=" + url.QueryEscape(returnURL)
	}
	rr := serve(e.h, htmxRequest(browserRequest(http.MethodDelete, target, a.session, nil)))
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE %s = %d %s", target, rr.Code, rr.Body)
	}
	return rr
}

func TestAccountStars_UnstarRemovesTheRowAndKeepsTheList(t *testing.T) {
	e := newTransferEnv(t)
	me, owner := e.account(t), e.account(t)
	for i := range 32 {
		e.starRepo(t, owner, me, fmt.Sprintf("un%02d", i), "Go", "")
	}
	e.starRepo(t, owner, me, "elsewhere", "Rust", "")

	page := e.getStars(t, me, "?q=un&sort=name&page=2")
	button := `hx-delete="/api/repos/` + owner.name + `/un30/star?return=%2Fstars%3Fpage%3D2%26q%3Dun%26sort%3Dname"`
	if !strings.Contains(page, button) || !strings.Contains(page, `aria-label="Unstar `+owner.name+`/un30"`) {
		t.Fatalf("the row should carry an Unstar button that returns to this list; missing %s", button)
	}

	rr := e.unstar(t, me, owner.name+"/un30", "/stars?page=2&q=un&sort=name")
	body := rr.Body.String()
	if strings.Contains(body, "/un30\"") || !strings.Contains(body, "/un31\"") || !strings.HasPrefix(body, `<div id="stars-view"`) {
		t.Error("the response should be the list without the unstarred row")
	}
	if !strings.Contains(body, "Page 2 of 2") || !strings.Contains(body, "return=%2Fstars%3Fpage%3D2%26q%3Dun%26sort%3Dname") {
		t.Error("the list should stay on the same search, sort and page")
	}
	if !strings.Contains(body, `id="account-subnav" aria-label="Primary" hx-swap-oob="true"`) || !strings.Contains(body, `aria-label="32 Stars"`) {
		t.Error("the response should swap in the subnav with the new Stars count")
	}
	if got := rr.Header().Get("HX-Replace-Url"); got != "" {
		t.Errorf("HX-Replace-Url = %q, want none while the page still exists", got)
	}
	if !strings.Contains(rr.Header().Get("HX-Trigger"), "Unstarred "+owner.name+"/un30") {
		t.Errorf("HX-Trigger = %q, want the Unstarred toast", rr.Header().Get("HX-Trigger"))
	}
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM stars WHERE user_id = $1`, me.id); n != 32 {
		t.Errorf("%d stars left, want 32", n)
	}
	if strings.Contains(body, "failed sanitization") || strings.Contains(page, "failed sanitization") {
		t.Error("an attribute was blanked by templ")
	}

	// The last row of page 2 goes, so the list clamps to page 1.
	rr = e.unstar(t, me, owner.name+"/un31", "/stars?page=2&q=un&sort=name")
	if body := rr.Body.String(); !strings.Contains(body, "/un29\"") || strings.Contains(body, "Page 2") {
		t.Error("emptying the last page should show the page before it")
	}
	if got := rr.Header().Get("HX-Replace-Url"); got != "/stars?q=un&sort=name" {
		t.Errorf("HX-Replace-Url = %q, want the address of the page shown", got)
	}
}

func TestAccountStars_UnstarLastRowShowsTheRightEmptyState(t *testing.T) {
	e := newTransferEnv(t)
	me, owner := e.account(t), e.account(t)
	e.starRepo(t, owner, me, "only-match", "Go", "")
	e.starRepo(t, owner, me, "keeper", "Go", "")

	body := e.unstar(t, me, owner.name+"/only-match", "/stars?q=only").Body.String()
	if !strings.Contains(body, "No starred repositories match “only”.") {
		t.Error("unstarring the last match should show the no-match state")
	}
	body = e.unstar(t, me, owner.name+"/keeper", "/stars").Body.String()
	if !strings.Contains(body, "You haven’t starred any repositories yet.") || strings.Contains(body, "Clear search") {
		t.Error("unstarring the last star should show the empty state")
	}
	if strings.Contains(body, `aria-label="0 Stars"`) {
		t.Error("the subnav shows no count at zero")
	}
}

func TestUnstar_RepoPageStarButtonUnchanged(t *testing.T) {
	e := newTransferEnv(t)
	me, owner := e.account(t), e.account(t)
	e.starRepo(t, owner, me, "starred", "Go", "")
	full := owner.name + "/starred"

	for _, back := range []string{"", "/repos", "https://example.com/stars", "//example.com/stars"} {
		testutil.Exec(t, e.db, `INSERT INTO stars (user_id, repo_id) SELECT $1, id FROM repositories WHERE owner_id = $2 AND name = 'starred' ON CONFLICT DO NOTHING`, me.id, owner.id)
		body := e.unstar(t, me, full, back).Body.String()
		if !strings.HasPrefix(body, `<div id="star-button"`) || !strings.Contains(body, `aria-pressed="false"`) || strings.Contains(body, "stars-view") {
			t.Errorf("return %q: want the repository page's star button, got %.200s", back, body)
		}
	}
	rr := serve(e.h, htmxRequest(browserRequest(http.MethodPost, "/api/repos/"+full+"/star", me.session, nil)))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `aria-pressed="true"`) {
		t.Errorf("star = %d, want the starred button", rr.Code)
	}
	if rr := serve(e.h, browserRequest(http.MethodDelete, "/api/repos/"+full+"/star?return=%2Fstars", me.session, nil)); rr.Code != http.StatusNoContent {
		t.Errorf("a non-HTMX unstar = %d, want 204", rr.Code)
	}
}
