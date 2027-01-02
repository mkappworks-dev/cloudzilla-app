package service_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func (e *symbolEnv) search(v service.RefView, sha plumbing.Hash, text, path string) *service.SymbolNames {
	e.t.Helper()
	for range 1500 {
		n, err := e.svc.Search(testCtx, v, sha.String(), service.SymbolSearchQuery{Text: text, Path: path, MayBuild: true})
		if err != nil {
			e.t.Fatal(err)
		}
		if n == nil || !n.Reading() {
			return n
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.t.Fatal("still reading")
	return nil
}

func namesOf(n *service.SymbolNames) string {
	var out []string
	for _, f := range n.Names {
		out = append(out, fmt.Sprintf("%s:%s:%s:%d", f.Name, f.Kind, f.File, f.Count))
	}
	return strings.Join(out, " ")
}

func TestSymbolSearch_AcrossCommitsAndLanguages(t *testing.T) {
	e := newSymbolEnv(t, nil)
	old := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc loadOld() {}\n", "b/b.go": "package b\n\nfunc load() {}\n\nfunc use() { loadUsedOnly() }\n"})
	sha := e.commitMany(old, map[string]string{
		"a.go":      "package a\n\nfunc loadNew() {}\n",
		"b/b.go":    "package b\n\nfunc load() {}\n\nfunc use() { loadUsedOnly() }\n",
		"c/copy.go": "package b\n\nfunc load() {}\n\nfunc use() { loadUsedOnly() }\n",
		"web/x.js":  "function loadPage() {}\nclass View { load() {} }\n",
		"web/y.go":  "package web\n\ntype T struct{ loadField int }\n",
	})
	e.setRef(e.repo, "refs/heads/main", sha)
	e.run()
	v := e.view(testCtx, nil)
	if got := namesOf(e.search(v, old, "LOAD", "a.go")); got != "load:function:b/b.go:1 loadOld:function:a.go:1" {
		t.Errorf("old commit: %s", got)
	}
	n := e.search(v, sha, "load", "c/copy.go")
	if got := namesOf(n); got != "load:function:c/copy.go:2 load:method:web/x.js:1 loadNew:function:a.go:1 loadPage:function:web/x.js:1 loadField:field:web/y.go:1" || n.More || n.Scope != service.SymbolsComplete {
		t.Errorf("new commit: %s, %+v", got, n)
	}
	if got := namesOf(e.search(v, sha, "lN", "")); got != "loadNew:function:a.go:1" {
		t.Errorf("starts of words: %s", got)
	}
	for _, text := range []string{"", "l", "%%", "l_%", ".*", "lo.d", `\w\w`, "load)", strings.Repeat("l", 201)} {
		if n := e.search(v, sha, text, ""); n != nil {
			t.Errorf("%q found %s", text, namesOf(n))
		}
	}
	if n := e.search(v, sha, "l_a_d", ""); len(n.Names) != 0 {
		t.Errorf("_ stands for any letter: %s", namesOf(n))
	}
}

func TestSymbolSearch_PrivateBranch(t *testing.T) {
	e := newSymbolEnv(t, nil)
	base := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc Shared() {}\n"})
	files := map[string]string{"a.go": "package a\n\nfunc Shared() {}\n"}
	for i := range 30 {
		files[fmt.Sprintf("s%d.go", i)] = fmt.Sprintf("package a\n\nfunc SharedSecret%d() {}\n\nfunc Shared() {}\n", i)
	}
	hidden := e.commitMany(base, files)
	e.setRef(e.repo, "refs/heads/main", base)
	e.setRef(e.repo, "refs/heads/secret", hidden)
	e.run()
	if n := e.search(e.view(testCtx, &e.creator.id), hidden, "shared", ""); len(n.Names) != service.SymbolNamesMax || !n.More || n.Names[0].Count != 31 {
		t.Fatalf("invited: %s", namesOf(n))
	}
	public := e.view(testCtx, nil)
	if n := e.search(public, base, "shared", ""); namesOf(n) != "Shared:function:a.go:1" || n.More || n.Names[0].AtLeast || n.Total != 0 {
		t.Errorf("public: %s, %+v", namesOf(n), n)
	}
	for _, text := range []string{"shared", "%"} {
		q := service.SymbolSearchQuery{Text: text, MayBuild: true}
		_, hiddenErr := e.svc.Search(testCtx, public, hidden.String(), q)
		_, missingErr := e.svc.Search(testCtx, public, strings.Repeat("1", 40), q)
		if !errors.Is(hiddenErr, service.ErrRefNotFound) || hiddenErr.Error() != missingErr.Error() {
			t.Errorf("hidden: %v, missing: %v", hiddenErr, missingErr)
		}
	}
	if _, err := e.svc.Search(testCtx, service.RefView{}, base.String(), service.SymbolSearchQuery{Text: "shared"}); err == nil {
		t.Error("the zero view got an answer")
	}
}

func TestSymbolSearch_PartOfTheCommit(t *testing.T) {
	files := map[string]string{"a/a.go": "package a\n\nfunc FindA() {}\n", "a/deep/c.go": "package a\n\nfunc FindDeep() {}\n", "top.go": "package a\n\nfunc FindTop() {}\n"}
	setup := func(tune func(*config.CodeNavigationConfig)) (*symbolEnv, plumbing.Hash, service.RefView) {
		e := newSymbolEnv(t, tune)
		sha := e.commitMany(plumbing.ZeroHash, files)
		e.setRef(e.repo, "refs/heads/main", sha)
		return e, sha, e.view(testCtx, nil)
	}
	e, sha, v := setup(func(c *config.CodeNavigationConfig) { c.MaxFiles = 2 })
	for path, want := range map[string]string{"a/a.go": "FindA:function:a/a.go:1", "a/": "FindA:function:a/a.go:1", "": "FindTop:function:top.go:1", "gone/x.go": ""} {
		if n := e.search(v, sha, "find", path); namesOf(n) != want || n.Reason != service.SymbolTooLarge || n.Folder != strings.TrimSuffix(path[:strings.Index(path, "/")+1], "/") {
			t.Errorf("too large, from %q: %s, %+v", path, namesOf(n), n)
		}
	}

	e, sha, v = setup(nil)
	n, err := e.svc.Search(testCtx, v, sha.String(), service.SymbolSearchQuery{Text: "find", Path: "a/"})
	if err != nil || n.Reason != service.SymbolVisitor || namesOf(n) != "FindA:function:a/a.go:1" {
		t.Errorf("a visitor: %+v, %v", n, err)
	}
	n, err = e.svc.Search(testCtx, v, sha.String(), service.SymbolSearchQuery{Text: "find", MayBuild: true})
	if err != nil || !n.Reading() || n.Done != 1 || n.Total != 3 || namesOf(n) != "FindA:function:a/a.go:1" {
		t.Errorf("while reading: %+v, %v", n, err)
	}
	e.run()
	if got := namesOf(e.search(v, sha, "find", "")); got != "FindTop:function:top.go:1 FindA:function:a/a.go:1 FindDeep:function:a/deep/c.go:1" {
		t.Errorf("after reading: %s", got)
	}
}

func TestSymbolSearch_StopsInTheDatabase(t *testing.T) {
	e := newSymbolEnv(t, nil)
	tx, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`LOCK TABLE symbol_files IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(testCtx, 200*time.Millisecond)
	defer cancel()
	if err := store.NewSymbolStore(e.db).EachNames(ctx, e.repo.ID, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
	for range 100 {
		var running int
		// Not in tx: pg_stat_activity stays the same until a transaction ends.
		if err := e.db.QueryRow(`SELECT count(*) FROM pg_stat_activity WHERE state = 'active' AND query LIKE '%names FROM symbol_files%' AND pid <> pg_backend_pid() AND datname = current_database()`).Scan(&running); err != nil {
			t.Fatal(err)
		}
		if running == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the query still runs")
}

func TestSymbolSearch_ChoosingARowOpensItsDefinition(t *testing.T) {
	e := newSymbolEnv(t, nil)
	sha := e.commitMany(plumbing.ZeroHash, map[string]string{
		"a.go": "package a\n\ntype T struct{ load func() }\n\nfunc load() {}\n",
		"b.go": "package a\n\nvar _ = Conf(1)\n\ntype Conf int\n",
		"c.go": "package a\n\nfunc (T) Conf() {}\n",
	})
	e.setRef(e.repo, "refs/heads/main", sha)
	e.run()
	v := e.view(testCtx, nil)
	for text, want := range map[string]string{"load": "a.go:5", "conf": "b.go:5"} {
		row := e.search(v, sha, text, "").Names[0]
		a := e.lookup(v, sha, service.SymbolQuery{Name: row.Name, Path: row.File, Kind: row.Kind})
		if got, _, _ := strings.Cut(definitions(a), " "); got != want {
			t.Errorf("%s %s leads to %s, want %s", row.Kind, row.Name, got, want)
		}
	}
}

func TestSymbolSearch_BesideOutlines(t *testing.T) {
	e := newSymbolEnv(t, func(c *config.CodeNavigationConfig) { c.MaxFiles = 1000 })
	files := map[string]string{}
	for i := range 300 {
		files[fmt.Sprintf("d/f%d.go", i)] = fmt.Sprintf("package d\n\nfunc loadPart%d() {}\n", i)
	}
	sha := e.commitMany(plumbing.ZeroHash, files)
	e.setRef(e.repo, "refs/heads/main", sha)
	e.run()
	ctx, cancel := context.WithTimeout(testCtx, 30*time.Second)
	defer cancel()
	v := e.view(ctx, nil)
	const each = 4
	failed := make(chan error, 2*each)
	for i := range each {
		go func() {
			for n := range 20 {
				if _, err := e.svc.Outline(ctx, v, sha.String(), fmt.Sprintf("d/f%d.go", i*20+n), ""); err != nil {
					failed <- fmt.Errorf("outline: %w", err)
					return
				}
			}
			failed <- nil
		}()
		go func() {
			for {
				n, err := e.svc.Search(ctx, v, sha.String(), service.SymbolSearchQuery{Text: "loadPart299", MayBuild: true})
				if err != nil {
					failed <- fmt.Errorf("search: %w", err)
					return
				}
				if !n.Reading() {
					if len(n.Names) != 1 {
						failed <- fmt.Errorf("search found %q in %+v", namesOf(n), n.SymbolReach)
						return
					}
					failed <- nil
					return
				}
			}
		}()
	}
	for range 2 * each {
		if err := <-failed; err != nil {
			t.Error(err)
		}
	}
}
