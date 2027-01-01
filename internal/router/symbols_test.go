package router_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type symbolPages struct {
	t      *testing.T
	h      http.Handler
	svc    *service.Services
	db     *sql.DB
	owner  int64
	repoID int64
	base   string
	view   service.RefView
	token  string
}

func newSymbolPages(t *testing.T) *symbolPages {
	t.Helper()
	h, svc, db := newVerificationRouter(t, config.SMTPConfig{})
	return symbolPagesOn(t, h, svc, db)
}

func symbolPagesOn(t *testing.T, h http.Handler, svc *service.Services, db *sql.DB) *symbolPages {
	t.Helper()
	suffix := testutil.UniqueSuffix(t)
	id := testutil.SeedUser(t, db, suffix)
	owner, name := "testuser_"+suffix, "sym_"+suffix
	repo, err := svc.Repo.Create(context.Background(), id, owner, name, "", false, service.RepoInitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Symbol.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return &symbolPages{t: t, h: h, svc: svc, db: db, owner: id, repoID: repo.ID, base: "/" + owner + "/" + name, view: service.FullViewOf(owner, name), token: makeJWT(t, id, owner)}
}

func (p *symbolPages) commit(branch, file, content string) string {
	p.t.Helper()
	author := service.GitAuthor{Name: "a", Email: "a@test.invalid"}
	if _, err := p.svc.Code.CommitFile(context.Background(), p.view, branch, file, []byte(content), author, "m"); err != nil {
		p.t.Fatal(err)
	}
	commit, _, err := p.svc.Code.ResolveRef(context.Background(), p.view, branch)
	if err != nil {
		p.t.Fatal(err)
	}
	return commit.Hash.String()
}

func (p *symbolPages) get(path, token string) *httptest.ResponseRecorder {
	return serve(p.h, browserRequest(http.MethodGet, path, token, nil))
}

func (p *symbolPages) page(path string) string {
	p.t.Helper()
	rr := p.get(path, p.token)
	if rr.Code != http.StatusOK {
		p.t.Fatalf("GET %s: %d", path, rr.Code)
	}
	return rr.Body.String()
}

func (p *symbolPages) lookup(sha, token string, params url.Values) (int, string) {
	p.t.Helper()
	for range 100 {
		rr := p.get(p.base+"/symbols/"+sha+"?"+params.Encode(), token)
		if !strings.Contains(rr.Body.String(), "data-symbol-again") {
			return rr.Code, rr.Body.String()
		}
		params.Set("again", "1")
		time.Sleep(20 * time.Millisecond)
	}
	p.t.Fatal("still reading")
	return 0, ""
}

func at(path string, line, col int, more ...string) url.Values {
	v := url.Values{"path": {path}, "line": {fmt.Sprint(line)}, "col": {fmt.Sprint(col)}}
	for i := 0; i < len(more); i += 2 {
		v.Set(more[i], more[i+1])
	}
	return v
}

func (p *symbolPages) contains(what, body string, wants ...string) {
	p.t.Helper()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			p.t.Errorf("%s: no %q in\n%s", what, want, body)
		}
	}
}

func TestSymbols_FileAndBlamePages(t *testing.T) {
	p := newSymbolPages(t)
	p.commit("main", "a.go", "package a\n\nfunc Run() {}\n")
	p.commit("main", "README.md", "# Run\n")
	sha := p.commit("main", "b.go", "package a\n\nfunc use() { Run() }\n")
	source := `data-symbols="` + p.base + "/symbols/" + sha + `"`
	for _, page := range []string{"blob", "blame"} {
		p.contains(page, p.page(p.base+"/"+page+"/main/b.go"), source, `data-symbols-path="b.go"`, `data-symbols-ref="main"`, `data-symbols-view="`+page+`"`, `id="symbol-box"`, "/static/symbols.js")
		if body := p.page(p.base + "/" + page + "/main/README.md"); strings.Contains(body, "data-symbols") || strings.Contains(body, "symbols.js") {
			t.Errorf("%s: a file with no names has the box", page)
		}
	}

	code, body := p.lookup(sha, p.token, at("b.go", 3, 13, "ref", "main", "view", "blame"))
	if code != http.StatusOK {
		t.Fatalf("got %d", code)
	}
	p.contains("lookup", body, `href="`+p.base+`/blob/main/a.go#L3"`, `href="`+p.base+`/blame/main/b.go#L3"`, ">function<")
	if code, body := p.lookup(sha, p.token, at("b.go", 3, 1)); code != http.StatusNoContent {
		t.Errorf("a keyword: %d %s", code, body)
	}
	if code, _ := p.lookup(sha, p.token, url.Values{"path": {"b.go"}}); code != http.StatusBadRequest {
		t.Errorf("no place: %d", code)
	}
	_, body = p.lookup(sha, "", url.Values{"name": {"<Nope>"}})
	p.contains("nothing found", body, "&lt;Nope&gt;", "No definition or reference", "/search/code?q=%3CNope%3E&amp;repo=")

	p.commit("main", "a.go", "package a\n\n\nfunc Run() {}\n")
	_, body = p.lookup(sha, p.token, at("b.go", 3, 13, "ref", "main"))
	p.contains("after the branch moved", body, `href="`+p.base+"/blob/"+sha+`/a.go#L3"`)
	unread := p.commit("main", "c.go", "package a\n\nfunc C() { Run() }\n")
	p.commit("main", "c.go", "package a\n")
	_, body = p.lookup(unread, "", at("c.go", 3, 11))
	p.contains("a visitor on a commit nobody read", body, "Only people who are signed in", "the top folder")
	if code, _ := p.lookup(strings.Repeat("1", 40), p.token, at("b.go", 3, 13)); code != http.StatusNotFound {
		t.Errorf("a missing commit: %d", code)
	}
}

func attr(body, name string) string {
	_, after, _ := strings.Cut(body, " "+name+`="`)
	value, _, _ := strings.Cut(after, `"`)
	return value
}

func TestSymbols_ForkPullAndCompare(t *testing.T) {
	p := newSymbolPages(t)
	ctx := context.Background()
	p.commit("main", "a.go", "package a\n\nfunc Old() {}\n")
	base := p.commit("main", "b.go", "package a\n\nfunc use() { Old() }\n")
	owner, name, _ := strings.Cut(p.base[1:], "/")
	suffix := testutil.UniqueSuffix(t)
	forker := testutil.SeedUser(t, p.db, suffix)
	fork, err := p.svc.Repo.Fork(ctx, owner, name, forker, "testuser_"+suffix, service.ForkOptions{Name: "copy"})
	if err != nil {
		t.Fatal(err)
	}
	author := service.GitAuthor{Name: "a", Email: "a@test.invalid"}
	refs := service.FullView(fork)
	if _, err := p.svc.Code.CommitFileOnNewBranch(ctx, refs, "main", "rename", "a.go", []byte("package a\n\n\nfunc New() {}\n"), author, "m"); err != nil {
		t.Fatal(err)
	}
	head := p.svc.Code.RefHash(ctx, refs, plumbing.NewBranchReferenceName("rename"))
	p.commit("main", "c.go", "package a\n")

	forkPath := "/" + fork.OwnerName + "/" + fork.Name
	compare := p.page(p.base + "/compare/main..." + forkPath[1:] + ":rename")
	if got := attr(compare, "data-symbols-old"); got != p.base+"/symbols/"+base {
		t.Errorf("compare: old side %q", got)
	}
	if got := attr(compare, "data-symbols-new"); got != forkPath+"/symbols/"+head {
		t.Errorf("compare: new side %q", got)
	}

	pull, err := p.svc.Pull.CreateFromHead(ctx, owner, name, forkPath[1:], forker, "t", "", "rename", "main", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	files := p.page(fmt.Sprintf("%s/pulls/%d/files", p.base, pull.Number))
	number := fmt.Sprint(pull.Number)
	if attr(files, "data-symbols-old") != p.base+"/symbols/"+base || attr(files, "data-symbols-new") != p.base+"/symbols/"+head || attr(files, "data-symbols-pull") != number {
		t.Errorf("Files tab: old %q, new %q", attr(files, "data-symbols-old"), attr(files, "data-symbols-new"))
	}

	_, body := p.lookup(base, "", at("a.go", 3, 5, "view", "diff", "old", "1"))
	p.contains("a visitor without the pull request", body, "Only people who are signed in")
	_, body = p.lookup(base, "", at("a.go", 3, 5, "view", "diff", "old", "1", "pull", number))
	p.contains("the old side", body, "before this change", base[:7], `data-path="b.go"`, `target="_blank"`)
	_, body = p.lookup(head, "", at("a.go", 4, 5, "view", "diff", "pull", number, "ref", "main"))
	link := p.base + "/blob/" + head + "/a.go"
	p.contains("the new side", body, `href="`+link+`#L4"`)
	if strings.Contains(body, "before this change") || strings.Contains(body, "Only people") {
		t.Errorf("the new side: %s", body)
	}
	if rr := p.get(link, ""); rr.Code != http.StatusOK {
		t.Errorf("a result's file: %d", rr.Code)
	}
	commit := p.page(p.base + "/commit/" + head)
	if attr(commit, "data-symbols-old") != p.base+"/symbols/"+base || attr(commit, "data-symbols-new") != p.base+"/symbols/"+head {
		t.Errorf("commit page: old %q, new %q", attr(commit, "data-symbols-old"), attr(commit, "data-symbols-new"))
	}
}

func TestSymbols_TurnedOff(t *testing.T) {
	configuredOff, offServices, offDB := newTestRouter(t)
	for _, c := range []struct {
		name                       string
		configured, instance, repo bool
	}{
		{"on", true, true, true},
		{"configuration", false, true, true},
		{"instance", true, false, true},
		{"repository", true, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			on := c.name == "on"
			p := newSymbolPages(t)
			if !c.configured {
				p = symbolPagesOn(t, configuredOff, offServices, offDB)
			}
			if !c.instance {
				if err := p.svc.SiteSetting.Set(context.Background(), service.CodeNavigationKey, "false"); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					testutil.Exec(t, p.db, `UPDATE site_settings SET value = 'true' WHERE key = 'code_navigation'`)
				})
			}
			testutil.Exec(t, p.db, `UPDATE repositories SET allow_code_navigation = $1 WHERE id = $2`, c.repo, p.repoID)
			p.commit("main", "a.go", "package a\n\nfunc F() {}\n")
			refs := p.view
			author := service.GitAuthor{Name: "a", Email: "a@test.invalid"}
			if _, err := p.svc.Code.CommitFileOnNewBranch(context.Background(), refs, "main", "topic", "a.go", []byte("package a\n\nfunc G() {}\n"), author, "m"); err != nil {
				t.Fatal(err)
			}
			sha := p.svc.Code.RefHash(context.Background(), refs, plumbing.NewBranchReferenceName("topic"))
			owner, name, _ := strings.Cut(p.base[1:], "/")
			pull, err := p.svc.Pull.Create(context.Background(), owner, name, p.owner, "t", "", "topic", "main", false, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{"", "/tree/main", "/blob/main/a.go", "/blame/main/a.go", "/commit/" + sha, "/compare/main...topic", fmt.Sprintf("/pulls/%d/files", pull.Number)} {
				body := p.page(p.base + path)
				for _, trace := range []string{` data-symbols`, `id="symbol-box"`, `/static/symbols.js`, `<button type="button" data-symbol-find`} {
					if strings.Contains(body, trace) != on {
						t.Errorf("%s: %q is there: %v", path, trace, !on)
					}
				}
			}
			page := p.page(p.base + "/blob/main/a.go")
			for _, trace := range []string{"data-outline-url", `id="outline-box"`, "/static/code-outline.js"} {
				if strings.Contains(page, trace) != on {
					t.Errorf("file page: %q is there: %v", trace, !on)
				}
			}
			if rr := p.get(p.base+"/outline/"+sha+"?path=a.go", p.token); (rr.Code == http.StatusOK) != on || !on && rr.Code != http.StatusNotFound {
				t.Errorf("outline answered %d", rr.Code)
			}
			p.commit("main", "README.md", "# Title\n\n## Part\n")
			p.contains("a Markdown file", p.page(p.base+"/blob/main/README.md"), `data-outline-url=""`, `id="outline-headings"`)
			if code, _ := p.lookup(sha, p.token, at("a.go", 3, 5)); (code == http.StatusOK) != on || !on && code != http.StatusNotFound {
				t.Errorf("lookup answered %d", code)
			}
			if code := p.get(p.base+"/symbols/"+sha+"/search?q=ff", p.token).Code; (code == http.StatusOK) != on || !on && code != http.StatusNotFound {
				t.Errorf("search answered %d", code)
			}

			settings := p.page(p.base + "/settings")
			locked := !c.configured || !c.instance
			if got := strings.Contains(settings, "Turned off for this instance."); got != locked {
				t.Errorf("the repository's switch is locked: %v, want %v", got, locked)
			}
			if locked && !strings.Contains(settings, `<input type="hidden" name="allow_code_navigation" value="on">`) {
				t.Error("saving the other features would turn off a locked one")
			}
		})
	}
}

func TestSymbols_RateLimit(t *testing.T) {
	p := newSymbolPages(t)
	sha := p.commit("main", "a.go", "package a\n\nfunc F(n int) { _ = n }\n")
	path := p.base + "/symbols/" + sha + "?" + at("a.go", 3, 7).Encode()
	for i := range 60 {
		if rr := p.get(path, p.token); rr.Code != http.StatusOK {
			t.Fatalf("lookup %d: %d", i, rr.Code)
		}
	}
	if rr := p.get(path, p.token); rr.Code != http.StatusTooManyRequests || rr.Header().Get("Retry-After") == "" {
		t.Errorf("lookup 61: %d", rr.Code)
	}
	if rr := p.get(path+"&again=1", p.token); rr.Code != http.StatusOK {
		t.Errorf("asking again: %d", rr.Code)
	}
	if rr := p.get(path, ""); rr.Code != http.StatusOK {
		t.Errorf("somebody else: %d", rr.Code)
	}
}

func TestSymbolSearch(t *testing.T) {
	p := newSymbolPages(t)
	files := "package a\n\nfunc ParseConfigFile() {}\n\ntype T struct{ parse int }\n"
	for i := range 25 {
		files += fmt.Sprintf("\nfunc pageNumber%d() {}\n", i)
	}
	sha := p.commit("main", "dir/<a>.go", files)
	search := p.base + "/symbols/" + sha + "/search?"
	ask := func(query, token string) (int, string) {
		t.Helper()
		for range 100 {
			rr := p.get(search+query, token)
			if !strings.Contains(rr.Body.String(), "data-symbol-again") {
				return rr.Code, rr.Body.String()
			}
			query += "&again=1"
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("still reading")
		return 0, ""
	}
	_, body := ask("q=pCF", "")
	p.contains("starts of words", body, `role="option"`, `data-name="ParseConfigFile"`, `data-path="dir/&lt;a&gt;.go"`, ">function<")
	if strings.Contains(body, "data-symbol-more") {
		t.Error("says there are more")
	}
	_, body = ask("q=page", p.token)
	p.contains("many", body, "data-symbol-more")
	if n := strings.Count(body, `role="option"`); n != service.SymbolNamesMax {
		t.Errorf("%d names", n)
	}
	for _, query := range []string{"", "q=p", "q=%25%25", "q=" + strings.Repeat("a", 201)} {
		if code, _ := ask(query, p.token); code != http.StatusNoContent {
			t.Errorf("%q: %d", query, code)
		}
	}
	if rr := p.get(p.base+"/symbols/"+strings.Repeat("1", 40)+"/search?q=page", p.token); rr.Code != http.StatusNotFound {
		t.Errorf("a missing commit: %d", rr.Code)
	}
}

func TestSymbolSearch_RateLimit(t *testing.T) {
	p := newSymbolPages(t)
	sha := p.commit("main", "a.go", "package a\n\nfunc F(n int) { _ = n }\n")
	path := p.base + "/symbols/" + sha + "/search?q=zz"
	for i := range 120 {
		if rr := p.get(path, p.token); rr.Code != http.StatusOK {
			t.Fatalf("search %d: %d", i, rr.Code)
		}
	}
	if rr := p.get(path, p.token); rr.Code != http.StatusTooManyRequests {
		t.Errorf("search 121: %d", rr.Code)
	}
	if rr := p.get(path+"&again=1", p.token); rr.Code != http.StatusOK {
		t.Errorf("asking again: %d", rr.Code)
	}
	if rr := p.get(p.base+"/symbols/"+sha+"?"+at("a.go", 3, 7).Encode(), p.token); rr.Code != http.StatusOK {
		t.Errorf("a lookup: %d", rr.Code)
	}
}

func TestSymbols_FrontPageAndFolders(t *testing.T) {
	p := newSymbolPages(t)
	empty := p.page(p.base)
	for _, trace := range []string{`<button type="button" data-symbol-find`, `id="symbol-box"`} {
		if strings.Contains(empty, trace) {
			t.Errorf("an empty repository has %s", trace)
		}
	}
	sha := p.commit("main", "dir/sub/a.go", "package a\n\nfunc F() {}\n")
	source := p.base + "/symbols/" + sha
	for path, folder := range map[string]string{"": "", "/tree/main": "", "/tree/main/dir/sub": "dir/sub/"} {
		body := p.page(p.base + path)
		if attr(body, "data-symbols") != source || attr(body, "data-symbols-path") != folder || attr(body, "data-symbols-ref") != "main" {
			t.Errorf("%q: %q in %q at %q", path, attr(body, "data-symbols"), attr(body, "data-symbols-path"), attr(body, "data-symbols-ref"))
		}
		p.contains(path, body, `<button type="button" data-symbol-find`, `id="symbol-box"`)
	}
	if body := p.page(p.base + "/tree/" + sha); attr(body, "data-symbols") != source || attr(body, "data-symbols-ref") != sha {
		t.Errorf("a commit's folder: %q", attr(body, "data-symbols-ref"))
	}
	var stored int
	if err := p.db.QueryRow(`SELECT count(*) FROM symbol_files WHERE repo_id = $1`, p.repoID).Scan(&stored); err != nil || stored != 0 {
		t.Errorf("opening the pages stored %d files, %v", stored, err)
	}
	_, body := p.lookup(sha, p.token, url.Values{"name": {"F"}, "path": {"dir/sub/"}, "ref": {"main"}, "view": {"blob"}})
	p.contains("lookup from a folder", body, `href="`+p.base+`/blob/main/dir/sub/a.go#L3"`)
}

func TestFilePage_WidthFromTheCookie(t *testing.T) {
	p := newSymbolPages(t)
	p.commit("main", "a.go", "package a\n")
	for _, tc := range []struct {
		path, cookie string
		wide         bool
	}{
		{"/blob/main/a.go", "", false},
		{"/blob/main/a.go", "0", false},
		{"/blob/main/a.go", "1", true},
		{"/blame/main/a.go", "1", false},
		{"/tree/main", "1", false},
	} {
		req := browserRequest(http.MethodGet, p.base+tc.path, p.token, nil)
		if tc.cookie != "" {
			req.AddCookie(&http.Cookie{Name: "cz_wide", Value: tc.cookie})
		}
		body := serve(p.h, req).Body.String()
		tag, _, _ := strings.Cut(body[strings.Index(body, "<html"):], ">")
		if got := strings.Contains(tag, "data-wide-page"); got != tc.wide {
			t.Errorf("%s with %q: wide is %v", tc.path, tc.cookie, got)
		}
		if tc.wide != strings.Contains(body, `data-wide-toggle aria-pressed="true"`) {
			t.Errorf("%s with %q: the button says otherwise", tc.path, tc.cookie)
		}
	}
}

func TestOutline_PageAndRoute(t *testing.T) {
	p := newSymbolPages(t)
	p.commit("main", "empty.go", "package a\n")
	p.commit("main", "plain.md", "Only text, with <h1 id=\"x\">raw</h1>.\n")
	p.commit("main", "large.go", "package a\n//"+strings.Repeat("x", symbols.MaxBytes))
	p.commit("main", "binary.go", "package a\x00\n")
	p.commit("main", "cut.go", "package a\n"+strings.Repeat("func f() {}\n", symbols.OutlineMax+1))
	p.commit("main", "broken.go", "package a\n\nfunc Good() {}\n\nfunc Bad( {\n")
	sha := p.commit("main", "a.go", "package a\n\ntype T struct{ field int }\n\nfunc (T) Run() {}\n\nfunc (Other) Stop() {}\n")
	route := p.base + "/outline/" + sha + "?path="

	for _, tc := range []struct {
		cookie string
		open   bool
	}{{"", false}, {"0", false}, {"1", true}} {
		req := browserRequest(http.MethodGet, p.base+"/blob/main/a.go", p.token, nil)
		if tc.cookie != "" {
			req.AddCookie(&http.Cookie{Name: "cz_outline", Value: tc.cookie})
		}
		body := serve(p.h, req).Body.String()
		p.contains("file page", body, `data-outline-url="`+route+`a.go" aria-expanded="`+fmt.Sprint(tc.open)+`"`)
		if hidden := strings.Contains(body, `<aside data-outline-column aria-label="Outline" hidden`); hidden == tc.open {
			t.Errorf("cookie %q: hidden is %v", tc.cookie, hidden)
		}
	}
	for _, page := range []string{"/blob/main/plain.md", "/blob/main/binary.go", "/blame/main/a.go"} {
		if strings.Contains(p.page(p.base+page), "data-outline-url") {
			t.Errorf("%s has an outline", page)
		}
	}

	rr := p.get(route+"a.go", "")
	if rr.Code != http.StatusOK || rr.Header().Get("Cache-Control") != "private, no-store" {
		t.Errorf("got %d, %q", rr.Code, rr.Header().Get("Cache-Control"))
	}
	body := rr.Body.String()
	p.contains("a file", body, `href="#L3"`, `title="Run · method"`, `<span title="Other"`, `href="#L7"`)
	if strings.Contains(body, "field") {
		t.Error("a field is listed")
	}
	for path, want := range map[string]string{
		"empty.go":  "Nothing to list.",
		"large.go":  "The limit is 512 KB.",
		"binary.go": "couldn’t be read for an outline",
		"cut.go":    "Showing the first 1,000 names.",
		"broken.go": "names may be missing",
	} {
		p.contains(path, p.page(route+path), want)
	}
	for name, path := range map[string]string{
		"missing file":   route + "b.go",
		"no path":        route,
		"missing commit": p.base + "/outline/" + strings.Repeat("1", 40) + "?path=a.go",
		"a branch":       p.base + "/outline/main?path=a.go",
	} {
		if rr := p.get(path, p.token); rr.Code != http.StatusNotFound {
			t.Errorf("%s: %d", name, rr.Code)
		}
	}
}

func TestOutline_RateLimitOfItsOwn(t *testing.T) {
	p := newSymbolPages(t)
	sha := p.commit("main", "a.go", "package a\n\nfunc F() {}\n")
	path := p.base + "/outline/" + sha + "?path=a.go"
	for i := range 60 {
		if rr := p.get(path, p.token); rr.Code != http.StatusOK {
			t.Fatalf("outline %d: %d", i, rr.Code)
		}
	}
	if rr := p.get(path, p.token); rr.Code != http.StatusTooManyRequests {
		t.Errorf("outline 61: %d", rr.Code)
	}
	if code, _ := p.lookup(sha, p.token, at("a.go", 3, 5)); code != http.StatusOK {
		t.Errorf("a lookup afterwards: %d", code)
	}
}

func TestSymbols_AClickInATooLargeFileSaysSo(t *testing.T) {
	p := newSymbolPages(t)
	sha := p.commit("main", "big.go", "package a\n\nfunc Run() {}\n"+strings.Repeat("// padding\n", symbols.MaxBytes/10))
	if code, _ := p.lookup(sha, p.token, at("big.go", 3, 6)); code != http.StatusRequestEntityTooLarge {
		t.Errorf("a click: %d", code)
	}
	if code, body := p.lookup(sha, p.token, url.Values{"path": {"big.go"}, "name": {"Run"}}); code != http.StatusOK {
		t.Errorf("a name that was typed: %d %s", code, body)
	}
	p.contains("the page", p.page(p.base+"/blob/main/big.go"), `data-symbols-path="big.go"`, `id="symbol-too-large"`, "This file is too large to look up its names. The limit is 512 KB.")
}

func TestSymbols_RepositorySwitchInTheAPI(t *testing.T) {
	p := newSymbolPages(t)
	sha := p.commit("main", "a.go", "package a\n\nfunc F() {}\n")
	p.lookup(sha, p.token, url.Values{"name": {"F"}})
	testutil.Exec(t, p.db, `UPDATE repositories SET description = 'kept', website = 'https://kept.test', license = 'MIT' WHERE id = $1`, p.repoID)
	patch := func(token string, form url.Values) *httptest.ResponseRecorder {
		return serve(p.h, browserRequest(http.MethodPatch, "/api/v1/repos"+p.base, token, form))
	}
	state := func() string {
		t.Helper()
		var on bool
		var description, website, license string
		if err := p.db.QueryRow(`SELECT allow_code_navigation, description, website, license FROM repositories WHERE id = $1`, p.repoID).Scan(&on, &description, &website, &license); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(on, " ", description, " ", website, " ", license)
	}
	rows := func() (n int) {
		t.Helper()
		if err := p.db.QueryRow(`SELECT COUNT(*) FROM symbol_files WHERE repo_id = $1`, p.repoID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if rows() == 0 {
		t.Fatal("no names are stored")
	}
	const before = "true kept https://kept.test MIT"
	suffix := testutil.UniqueSuffix(t)
	writerID := testutil.SeedUser(t, p.db, suffix)
	if err := store.NewRepoStore(p.db).AddPermission(context.Background(), p.repoID, writerID, string(model.RoleWriter)); err != nil {
		t.Fatal(err)
	}
	off := url.Values{"allow_code_navigation": {"false"}}
	for name, c := range map[string]struct {
		token string
		form  url.Values
		code  int
	}{
		"a writer":             {makeJWT(t, writerID, "testuser_"+suffix), off, http.StatusForbidden},
		"a visitor":            {"", off, http.StatusUnauthorized},
		"not a boolean":        {p.token, url.Values{"allow_code_navigation": {"maybe"}, "description": {"x"}}, http.StatusBadRequest},
		"no value":             {p.token, url.Values{"allow_code_navigation": {""}}, http.StatusBadRequest},
		"together with a name": {p.token, url.Values{"allow_code_navigation": {"false"}, "name": {"other"}}, http.StatusUnprocessableEntity},
	} {
		if rr := patch(c.token, c.form); rr.Code != c.code || state() != before {
			t.Errorf("%s: %d %s, then %s", name, rr.Code, rr.Body, state())
		}
	}
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/repos"+p.base+"?allow_code_navigation=false", nil)
	req.Header.Set("Authorization", "Bearer "+mintPAT(t, p.svc, p.owner, model.ScopeRepoWrite))
	if rr := serve(p.h, req); rr.Code != http.StatusForbidden || state() != before {
		t.Errorf("a token: %d, then %s", rr.Code, state())
	}

	if rr := patch(p.token, off); rr.Code != http.StatusNoContent || state() != "false kept https://kept.test MIT" {
		t.Errorf("off: %d %s, then %s", rr.Code, rr.Body, state())
	}
	for range 200 {
		if rows() == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := rows(); n != 0 {
		t.Errorf("%d files stay stored after turning it off", n)
	}
	if rr := patch(p.token, url.Values{"allow_code_navigation": {"true"}, "description": {"new"}}); rr.Code != http.StatusNoContent || !strings.HasPrefix(state(), "true new ") {
		t.Errorf("on with a description: %d %s, then %s", rr.Code, rr.Body, state())
	}

	if err := p.svc.SiteSetting.Set(context.Background(), service.CodeNavigationKey, "false"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		testutil.Exec(t, p.db, `UPDATE site_settings SET value = 'true' WHERE key = 'code_navigation'`)
	})
	was := state()
	rr := patch(p.token, url.Values{"allow_code_navigation": {"false"}, "description": {"refused"}})
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "turned off for this instance") || state() != was {
		t.Errorf("off for the instance: %d %s, then %s", rr.Code, rr.Body, state())
	}
}
