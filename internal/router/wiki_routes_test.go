package router_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func (e r2Env) wikiAPI(slug string) string { return e.api("/wiki/" + slug) }

func (e r2Env) wikiPage(slug string) string { return "/" + e.owner.name + "/proj/wiki/" + slug }

func (e r2Env) saveWiki(t *testing.T, token, slug, content string) {
	t.Helper()
	rr := e.form(t, http.MethodPost, e.wikiAPI(slug), token, url.Values{"content": {content}}, false)
	wantStatus(t, rr, http.StatusSeeOther)
}

func (e r2Env) disableWiki(t *testing.T) {
	t.Helper()
	e.exec(t, `UPDATE repositories SET allow_wiki = false WHERE id = $1`)
}

func TestWikiRoutes_SaveRenderAndList(t *testing.T) {
	e := newR2Env(t)

	rr := e.form(t, http.MethodPost, e.wikiAPI("Home"), e.writer.token, url.Values{"content": {"# Welcome\n\nhello wiki"}, "message": {"first"}}, false)
	wantStatus(t, rr, http.StatusSeeOther)
	if loc := rr.Header().Get("Location"); loc != e.wikiPage("Home") {
		t.Errorf("Location = %q", loc)
	}
	e.saveWiki(t, e.writer.token, "Second-Page", "second body")

	rr = e.form(t, http.MethodGet, e.wikiPage("Home"), "", nil, false)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "Welcome")
	bodyHas(t, rr, "Second-Page")

	content, found, err := e.svc.Code.WikiPageGet(context.Background(), e.owner.name, "proj", "Home")
	if err != nil || !found || !strings.Contains(content, "hello wiki") {
		t.Errorf("stored page = %q, %v, %v", content, found, err)
	}

	// A page that was never written still renders, as the "create it" prompt.
	wantStatus(t, e.form(t, http.MethodGet, e.wikiPage("Missing"), "", nil, false), http.StatusOK)

	rr = e.form(t, http.MethodGet, "/"+e.owner.name+"/proj/wiki", "", nil, false)
	wantStatus(t, rr, http.StatusFound)
	if loc := rr.Header().Get("Location"); loc != e.wikiPage("Home") {
		t.Errorf("wiki home redirect = %q", loc)
	}
}

func TestWikiRoutes_SlugsCannotEscapeTheWikiRepo(t *testing.T) {
	e := newR2Env(t)
	for _, slug := range []string{"a.b", "a%20b", "..%2F..%2Fconfig", "a%2Fb", strings.Repeat("a", 101), "page.md"} {
		rr := e.form(t, http.MethodPost, e.wikiAPI(slug), e.owner.token, url.Values{"content": {"x"}}, false)
		if rr.Code != http.StatusBadRequest && rr.Code != http.StatusNotFound {
			t.Errorf("POST slug %q = %d, want 400/404", slug, rr.Code)
		}
		wantStatus(t, e.form(t, http.MethodGet, e.wikiPage(slug), "", nil, false), rr.Code)
		rr = e.form(t, http.MethodDelete, e.wikiAPI(slug), e.owner.token, nil, false)
		if rr.Code != http.StatusBadRequest && rr.Code != http.StatusNotFound {
			t.Errorf("DELETE slug %q = %d, want 400/404", slug, rr.Code)
		}
	}
	wantStatus(t, e.form(t, http.MethodPost, e.wikiAPI("old"), e.owner.token, url.Values{"content": {"x"}, "new_slug": {"a/../b"}}, false), http.StatusBadRequest)
	wantStatus(t, e.form(t, http.MethodPost, e.wikiAPI("old"), e.owner.token, url.Values{"content": {"x"}, "new_slug": {"..%2Fx"}}, false), http.StatusBadRequest)
	if pages, _ := e.svc.Code.WikiPageList(context.Background(), e.owner.name, "proj"); len(pages) != 0 {
		t.Errorf("invalid slugs created pages: %v", pages)
	}
}

func TestWikiRoutes_WritePermissions(t *testing.T) {
	e := newR2Env(t)
	form := url.Values{"content": {"x"}}
	wantStatus(t, e.form(t, http.MethodPost, e.wikiAPI("P"), e.outsider.token, form, false), http.StatusForbidden)
	wantStatus(t, e.form(t, http.MethodPost, e.wikiAPI("P"), "", form, false), http.StatusUnauthorized)
	wantStatus(t, e.form(t, http.MethodPost, e.api("/wiki/order"), e.outsider.token, url.Values{"order": {"P"}}, false), http.StatusForbidden)
	e.saveWiki(t, e.writer.token, "P", "x")

	// Deleting is a manage action: a writer may edit pages but not remove them.
	wantStatus(t, e.form(t, http.MethodDelete, e.wikiAPI("P"), e.writer.token, nil, false), http.StatusForbidden)
	wantStatus(t, e.form(t, http.MethodDelete, e.wikiAPI("P"), e.outsider.token, nil, false), http.StatusForbidden)
	if _, found, _ := e.svc.Code.WikiPageGet(context.Background(), e.owner.name, "proj", "P"); !found {
		t.Fatal("refused delete removed the page")
	}
	wantStatus(t, e.form(t, http.MethodDelete, e.wikiAPI("P"), e.admin.token, nil, false), http.StatusSeeOther)
	if _, found, _ := e.svc.Code.WikiPageGet(context.Background(), e.owner.name, "proj", "P"); found {
		t.Error("page still there after admin delete")
	}
}

func TestWikiRoutes_DeleteHTMXAnswers200(t *testing.T) {
	e := newR2Env(t)
	e.saveWiki(t, e.owner.token, "Gone", "x")
	wantStatus(t, e.form(t, http.MethodDelete, e.wikiAPI("Gone"), e.owner.token, nil, true), http.StatusOK)
	if _, found, _ := e.svc.Code.WikiPageGet(context.Background(), e.owner.name, "proj", "Gone"); found {
		t.Error("page not deleted")
	}
}

func TestWikiRoutes_RenameKeepsContentAndRefusesCollisions(t *testing.T) {
	e := newR2Env(t)
	e.saveWiki(t, e.owner.token, "Old", "original text")
	e.saveWiki(t, e.owner.token, "Taken", "other")

	wantStatus(t, e.form(t, http.MethodPost, e.wikiAPI("Old"), e.owner.token, url.Values{"content": {"x"}, "new_slug": {"Taken"}}, false), http.StatusConflict)
	if c, _, _ := e.svc.Code.WikiPageGet(context.Background(), e.owner.name, "proj", "Taken"); c != "other" {
		t.Errorf("collision overwrote the target: %q", c)
	}

	rr := e.form(t, http.MethodPost, e.wikiAPI("Old"), e.owner.token, url.Values{"content": {"edited text"}, "new_slug": {"Renamed"}}, false)
	wantStatus(t, rr, http.StatusSeeOther)
	if loc := rr.Header().Get("Location"); loc != e.wikiPage("Renamed") {
		t.Errorf("Location = %q, want the new slug", loc)
	}
	if _, found, _ := e.svc.Code.WikiPageGet(context.Background(), e.owner.name, "proj", "Old"); found {
		t.Error("old slug still exists after rename")
	}
	if c, found, _ := e.svc.Code.WikiPageGet(context.Background(), e.owner.name, "proj", "Renamed"); !found || c != "edited text" {
		t.Errorf("renamed page = %q, %v", c, found)
	}

	wantStatus(t, e.form(t, http.MethodPost, e.wikiAPI("Ghost"), e.owner.token, url.Values{"content": {"x"}, "new_slug": {"Elsewhere"}}, false), http.StatusNotFound)
}

func TestWikiRoutes_SetPageOrder(t *testing.T) {
	e := newR2Env(t)
	for _, s := range []string{"Alpha", "Beta", "Gamma"} {
		e.saveWiki(t, e.owner.token, s, s)
	}
	wantStatus(t, e.form(t, http.MethodPost, e.api("/wiki/order"), e.writer.token, url.Values{"order": {" Gamma, ,Alpha,Beta "}}, false), http.StatusOK)
	meta, err := e.svc.Code.WikiPageListMeta(context.Background(), e.owner.name, "proj")
	if err != nil || len(meta) != 3 || meta[0].Slug != "Gamma" || meta[1].Slug != "Alpha" || meta[2].Slug != "Beta" {
		t.Errorf("order = %+v, %v; want Gamma Alpha Beta", meta, err)
	}
	rr := e.form(t, http.MethodPost, e.api("/wiki/order"), e.writer.token, url.Values{"order": {"Alpha,../evil"}}, false)
	wantStatus(t, rr, http.StatusBadRequest)
	bodyHas(t, rr, "invalid page name")
}

func TestWikiRoutes_EditorAndNewPagesNeedWriteAccess(t *testing.T) {
	e := newR2Env(t)
	e.saveWiki(t, e.owner.token, "Doc", "# Doc body")

	rr := e.form(t, http.MethodGet, e.wikiPage("Doc")+"/edit", e.writer.token, nil, false)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "# Doc body")
	wantStatus(t, e.form(t, http.MethodGet, e.wikiPage("Doc")+"/edit", e.outsider.token, nil, false), http.StatusForbidden)
	wantStatus(t, e.form(t, http.MethodGet, e.wikiPage("bad.slug")+"/edit", e.writer.token, nil, false), http.StatusBadRequest)
	wantStatus(t, e.form(t, http.MethodGet, e.wikiPage("Doc")+"/edit", "", nil, false), http.StatusSeeOther)

	wantStatus(t, e.form(t, http.MethodGet, "/"+e.owner.name+"/proj/wiki/new", e.writer.token, nil, false), http.StatusOK)
	wantStatus(t, e.form(t, http.MethodGet, "/"+e.owner.name+"/proj/wiki/new", e.outsider.token, nil, false), http.StatusForbidden)
	wantStatus(t, e.form(t, http.MethodGet, "/"+e.owner.name+"/proj/wiki/new", "", nil, false), http.StatusSeeOther)
}

func TestWikiRoutes_PrivateRepoWikiIsHiddenFromStrangers(t *testing.T) {
	e := newR2Env(t)
	if _, err := e.svc.Repo.Create(context.Background(), e.owner.id, e.owner.name, "vault", "", true, service.RepoInitOptions{AddREADME: true}); err != nil {
		t.Fatalf("create private repo: %v", err)
	}
	api := "/api/v1/repos/" + e.owner.name + "/vault/wiki/Home"
	page := "/" + e.owner.name + "/vault/wiki/Home"
	wantStatus(t, e.form(t, http.MethodPost, api, e.owner.token, url.Values{"content": {"secret plans"}}, false), http.StatusSeeOther)

	wantStatus(t, e.form(t, http.MethodGet, page, "", nil, false), http.StatusNotFound)
	wantStatus(t, e.form(t, http.MethodGet, page, e.outsider.token, nil, false), http.StatusNotFound)
	wantStatus(t, e.form(t, http.MethodGet, page+"/edit", e.outsider.token, nil, false), http.StatusNotFound)
	wantStatus(t, e.form(t, http.MethodGet, "/"+e.owner.name+"/vault/wiki/new", e.outsider.token, nil, false), http.StatusNotFound)
	wantStatus(t, e.form(t, http.MethodPost, api, e.outsider.token, url.Values{"content": {"x"}}, false), http.StatusNotFound)
	wantStatus(t, e.form(t, http.MethodDelete, api, e.outsider.token, nil, false), http.StatusNotFound)
	rr := e.form(t, http.MethodGet, page, e.owner.token, nil, false)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "secret plans")
}

func TestWikiRoutes_DisabledWikiIsNotFoundEverywhere(t *testing.T) {
	e := newR2Env(t)
	e.saveWiki(t, e.owner.token, "Home", "x")
	e.disableWiki(t)

	wantStatus(t, e.form(t, http.MethodGet, e.wikiPage("Home"), "", nil, false), http.StatusNotFound)
	wantStatus(t, e.form(t, http.MethodGet, e.wikiPage("Home")+"/edit", e.owner.token, nil, false), http.StatusNotFound)
	wantStatus(t, e.form(t, http.MethodGet, "/"+e.owner.name+"/proj/wiki/new", e.owner.token, nil, false), http.StatusNotFound)
	wantStatus(t, e.form(t, http.MethodPost, e.wikiAPI("Home"), e.owner.token, url.Values{"content": {"y"}}, false), http.StatusNotFound)
	wantStatus(t, e.form(t, http.MethodPost, e.api("/wiki/order"), e.owner.token, url.Values{"order": {"Home"}}, false), http.StatusNotFound)
	wantStatus(t, e.form(t, http.MethodDelete, e.wikiAPI("Home"), e.owner.token, nil, false), http.StatusNotFound)
}

func TestWikiRoutes_PageShowsItsLastEdit(t *testing.T) {
	e := newR2Env(t)
	e.saveWiki(t, e.owner.token, "Home", "# Home")
	e.saveWiki(t, e.writer.token, "Home", "# Home\n\nedited")
	e.saveWiki(t, e.owner.token, "Other", "other")

	rr := e.form(t, http.MethodGet, e.wikiPage("Home"), "", nil, false)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, `Last edited by <a href="/`+e.writer.name+`"`)
	bodyHas(t, rr, `href="`+e.wikiPage("Home")+`/history"`)
	bodyHas(t, rr, "History (2 revisions)")

	stranger := service.GitAuthor{Name: "Git Stranger", Email: "stranger@nowhere.invalid"}
	if err := e.svc.Code.WikiPageSave(context.Background(), e.owner.name, "proj", "Other", "changed", stranger, ""); err != nil {
		t.Fatalf("WikiPageSave: %v", err)
	}
	rr = e.form(t, http.MethodGet, e.wikiPage("Other"), "", nil, false)
	bodyHas(t, rr, `Last edited by <span class="font-medium text-foreground">Git Stranger</span>`)

	rr = e.form(t, http.MethodGet, e.wikiPage("Missing"), "", nil, false)
	wantStatus(t, rr, http.StatusOK)
	if strings.Contains(rr.Body.String(), "Last edited by") {
		t.Error("a missing page shows a last-edited line")
	}
}

func TestWikiRoutes_HistoryPagesThroughRevisions(t *testing.T) {
	e := newR2Env(t)
	author := service.GitAuthor{Name: "Tester", Email: "tester@nowhere.invalid"}
	for i := 1; i <= 31; i++ {
		if err := e.svc.Code.WikiPageSave(context.Background(), e.owner.name, "proj", "Home", "v"+strconv.Itoa(i), author, "Edit number "+strconv.Itoa(i)); err != nil {
			t.Fatalf("WikiPageSave: %v", err)
		}
	}
	history := e.wikiPage("Home") + "/history"

	rr := e.form(t, http.MethodGet, history, "", nil, false)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "31 revisions, newest first")
	bodyHas(t, rr, "Edit number 31</a>")
	bodyHas(t, rr, ">Current</span>")
	bodyHas(t, rr, "Page 1 of 2")

	for _, q := range []string{"?page=2", "?page=99"} {
		rr = e.form(t, http.MethodGet, history+q, "", nil, false)
		wantStatus(t, rr, http.StatusOK)
		bodyHas(t, rr, "Edit number 1</a>")
		bodyHas(t, rr, "Page 2 of 2")
		if strings.Contains(rr.Body.String(), "Edit number 31<") || strings.Contains(rr.Body.String(), ">Current</span>") {
			t.Errorf("%s shows the newest revision", q)
		}
	}
	wantStatus(t, e.form(t, http.MethodGet, e.wikiPage("Never")+"/history", "", nil, false), http.StatusNotFound)
	for _, path := range []string{e.wikiPage("bad.slug") + "/history", e.wikiPage("bad.slug") + "/history/abcdef1"} {
		wantStatus(t, e.form(t, http.MethodGet, path, "", nil, false), http.StatusBadRequest)
	}
}

func TestWikiRoutes_RevisionShowsItsChanges(t *testing.T) {
	e := newR2Env(t)
	e.saveWiki(t, e.owner.token, "Home", "# Home\n\nfirst line\n")
	e.saveWiki(t, e.owner.token, "Home", "# Home\n\nfirst line\n\nping @"+e.writer.name+" <script>alert(1)</script>\n")
	e.saveWiki(t, e.owner.token, "Other", "other")
	revs, err := e.svc.Code.WikiPageRevisions(context.Background(), e.owner.name, "proj", "Home", 1, 30)
	if err != nil || len(revs.Revisions) != 2 {
		t.Fatalf("revisions = %+v, %v", revs, err)
	}
	newest, first := revs.Revisions[0].SHA, revs.Revisions[1].SHA
	revURL := func(sha string) string { return e.wikiPage("Home") + "/history/" + sha }

	rr := e.form(t, http.MethodGet, revURL(first[:7]), "", nil, false)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "revision 1 of 2")
	bodyHas(t, rr, "This is an earlier revision.")
	bodyHas(t, rr, "the first revision of this page")
	bodyHas(t, rr, `<span class="text-success">+3</span>`)

	rr = e.form(t, http.MethodGet, revURL(newest), "", nil, false)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "revision 2 of 2")
	bodyHas(t, rr, `compared with <a href="`+revURL(first[:7])+`"`)
	bodyHas(t, rr, `<span class="text-success">+2</span>`)
	bodyHas(t, rr, `href="/`+e.writer.name+`"`)
	if strings.Contains(rr.Body.String(), "This is an earlier revision.") {
		t.Error("the newest revision says it is an earlier one")
	}
	if strings.Contains(rr.Body.String(), "<script>alert(1)") {
		t.Error("the rendered revision is not sanitised")
	}

	other, _ := e.svc.Code.WikiPageRevisions(context.Background(), e.owner.name, "proj", "Other", 1, 30)
	for _, sha := range []string{other.Revisions[0].SHA, "not-a-sha", "abc12", strings.Repeat("g", 7)} {
		wantStatus(t, e.form(t, http.MethodGet, revURL(sha), "", nil, false), http.StatusNotFound)
	}
	wantStatus(t, e.form(t, http.MethodGet, e.wikiPage("Never")+"/history/"+first, "", nil, false), http.StatusNotFound)
}

func TestWikiRoutes_APageNamedHistoryStillRenders(t *testing.T) {
	e := newR2Env(t)
	e.saveWiki(t, e.owner.token, "history", "# The history page")
	rr := e.form(t, http.MethodGet, e.wikiPage("history"), "", nil, false)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "The history page")
	wantStatus(t, e.form(t, http.MethodGet, e.wikiPage("history")+"/history", "", nil, false), http.StatusOK)
}

func TestWikiRoutes_HistoryOfAPrivateOrDisabledWikiIsNotFound(t *testing.T) {
	e := newR2Env(t)
	if _, err := e.svc.Repo.Create(context.Background(), e.owner.id, e.owner.name, "vault", "", true, service.RepoInitOptions{AddREADME: true}); err != nil {
		t.Fatalf("create private repo: %v", err)
	}
	wantStatus(t, e.form(t, http.MethodPost, "/api/v1/repos/"+e.owner.name+"/vault/wiki/Home", e.owner.token, url.Values{"content": {"secret"}}, false), http.StatusSeeOther)
	revs, _ := e.svc.Code.WikiPageRevisions(context.Background(), e.owner.name, "vault", "Home", 1, 30)
	history := "/" + e.owner.name + "/vault/wiki/Home/history"
	for _, path := range []string{history, history + "/" + revs.Revisions[0].SHA} {
		wantStatus(t, e.form(t, http.MethodGet, path, "", nil, false), http.StatusNotFound)
		wantStatus(t, e.form(t, http.MethodGet, path, e.outsider.token, nil, false), http.StatusNotFound)
		wantStatus(t, e.form(t, http.MethodGet, path, e.owner.token, nil, false), http.StatusOK)
	}

	e.saveWiki(t, e.owner.token, "Home", "x")
	home, _ := e.svc.Code.WikiPageRevisions(context.Background(), e.owner.name, "proj", "Home", 1, 30)
	e.disableWiki(t)
	wantStatus(t, e.form(t, http.MethodGet, e.wikiPage("Home")+"/history", e.owner.token, nil, false), http.StatusNotFound)
	wantStatus(t, e.form(t, http.MethodGet, e.wikiPage("Home")+"/history/"+home.Revisions[0].SHA, e.owner.token, nil, false), http.StatusNotFound)
}

func TestWikiRoutes_SearchListsMatchingPages(t *testing.T) {
	e := newR2Env(t)
	search := func(q string) *httptest.ResponseRecorder {
		t.Helper()
		rr := e.form(t, http.MethodGet, "/"+e.owner.name+"/proj/wiki?q="+url.QueryEscape(q), "", nil, false)
		wantStatus(t, rr, http.StatusOK)
		return rr
	}
	bodyHas(t, search("release"), "This wiki has no pages to search yet.")

	e.saveWiki(t, e.writer.token, "Release-process", "# Release process\n\nTag it, then <script>alert(1)</script> release.")
	e.saveWiki(t, e.owner.token, "Notes", "# Notes\n\nOne release.")

	rr := search("release")
	bodyHas(t, rr, "2 pages match “release”.")
	bodyHas(t, rr, `<mark class="rounded-xs bg-warning/25 text-foreground px-0.5">Release</mark> process`)
	bodyHas(t, rr, "&lt;script&gt;alert(1)&lt;/script&gt; <mark")
	bodyHas(t, rr, "Last edited by "+e.writer.name+" on")
	bodyHas(t, rr, `value="release"`)
	if strings.Contains(rr.Body.String(), "<script>alert(1)") {
		t.Error("a page's text reached the results unescaped")
	}
	if strings.Index(rr.Body.String(), "/wiki/Release-process\"") > strings.Index(rr.Body.String(), "/wiki/Notes\" class=\"hover:underline\"") {
		t.Error("the title match is not ranked first")
	}

	bodyHas(t, search("notes"), "1 page matches “notes”.")
	bodyHas(t, search("nothing-like-it"), "No pages match “nothing-like-it”.")
	bodyHas(t, search("   "), "Type a word to search.")
	bodyHas(t, search("a b"), "Use at least 2 characters.")
}

func TestWikiRoutes_SearchFormIsInTheSidebar(t *testing.T) {
	e := newR2Env(t)
	e.saveWiki(t, e.owner.token, "Home", "x")
	form := `<form role="search" action="/` + e.owner.name + `/proj/wiki" method="get"`
	for _, path := range []string{e.wikiPage("Home"), e.wikiPage("Home") + "/edit", "/" + e.owner.name + "/proj/wiki/new", e.wikiPage("Home") + "/history"} {
		rr := e.form(t, http.MethodGet, path, e.owner.token, nil, false)
		wantStatus(t, rr, http.StatusOK)
		bodyHas(t, rr, form)
	}
}

func TestWikiRoutes_SearchOfAPrivateOrDisabledWikiIsNotFound(t *testing.T) {
	e := newR2Env(t)
	if _, err := e.svc.Repo.Create(context.Background(), e.owner.id, e.owner.name, "vault", "", true, service.RepoInitOptions{AddREADME: true}); err != nil {
		t.Fatalf("create private repo: %v", err)
	}
	wantStatus(t, e.form(t, http.MethodPost, "/api/v1/repos/"+e.owner.name+"/vault/wiki/Home", e.owner.token, url.Values{"content": {"secret"}}, false), http.StatusSeeOther)
	vault := "/" + e.owner.name + "/vault/wiki?q=secret"
	wantStatus(t, e.form(t, http.MethodGet, vault, "", nil, false), http.StatusNotFound)
	wantStatus(t, e.form(t, http.MethodGet, vault, e.outsider.token, nil, false), http.StatusNotFound)
	wantStatus(t, e.form(t, http.MethodGet, vault, e.owner.token, nil, false), http.StatusOK)

	e.disableWiki(t)
	wantStatus(t, e.form(t, http.MethodGet, "/"+e.owner.name+"/proj/wiki?q=x", e.owner.token, nil, false), http.StatusNotFound)
}
