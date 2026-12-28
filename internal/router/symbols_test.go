package router_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type symbolPages struct {
	t      *testing.T
	h      http.Handler
	svc    *service.Services
	owner  int64
	repoID int64
	base   string
	view   service.RefView
	token  string
}

func newSymbolPages(t *testing.T) *symbolPages {
	t.Helper()
	h, svc, db := newVerificationRouter(t, config.SMTPConfig{})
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
	return &symbolPages{t: t, h: h, svc: svc, owner: id, repoID: repo.ID, base: "/" + owner + "/" + name, view: service.FullViewOf(owner, name), token: makeJWT(t, id, owner)}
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
