package service_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime/debug"
	"strings"
	"sync"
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

type symbolEnv struct {
	*privateRefs
	svc *service.SymbolService
}

func newSymbolEnv(t *testing.T, tune func(*config.CodeNavigationConfig)) *symbolEnv {
	t.Helper()
	p := newPrivateRefs(t)
	cfg := config.CodeNavigationConfig{Enabled: true, MaxFiles: 100, ConcurrentBuilds: 2, KeepDays: 30}
	if tune != nil {
		tune(&cfg)
	}
	return &symbolEnv{privateRefs: p, svc: service.NewSymbolService(p.svcs.Code, store.NewSymbolStore(p.db), cfg)}
}

func (e *symbolEnv) run() {
	ctx, cancel := context.WithCancel(testCtx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.svc.Run(ctx)
	}()
	e.t.Cleanup(func() {
		cancel()
		<-done
	})
}

func (e *symbolEnv) lookup(v service.RefView, sha plumbing.Hash, q service.SymbolQuery) *service.SymbolAnswer {
	e.t.Helper()
	q.MayBuild = true
	for range 1500 {
		a, err := e.svc.Lookup(testCtx, v, sha.String(), q)
		if err != nil {
			e.t.Fatal(err)
		}
		if a.Scope != service.SymbolsReading {
			return a
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.t.Fatal("still reading")
	return nil
}

func (e *symbolEnv) rows() (n int) {
	e.t.Helper()
	if err := e.db.QueryRow(`SELECT count(*) FROM symbol_files WHERE repo_id = $1`, e.repo.ID).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func definitions(a *service.SymbolAnswer) string {
	var out []string
	for _, d := range a.Definitions {
		out = append(out, fmt.Sprintf("%s:%d", d.Path, d.Line))
	}
	return strings.Join(out, " ")
}

func references(a *service.SymbolAnswer) string {
	var out []string
	for _, f := range a.References {
		for _, r := range f.Places {
			out = append(out, fmt.Sprintf("%s:%d", f.Path, r.Line))
		}
	}
	return strings.Join(out, " ")
}

func (e *symbolEnv) want(name string, a *service.SymbolAnswer, defs, refs string) {
	e.t.Helper()
	if got := definitions(a); got != defs {
		e.t.Errorf("%s: definitions %q, want %q", name, got, defs)
	}
	if got := references(a); got != refs {
		e.t.Errorf("%s: references %q, want %q", name, got, refs)
	}
}

func TestSymbols_OrderFamiliesAndLines(t *testing.T) {
	e := newSymbolEnv(t, nil)
	sha := e.commitMany(plumbing.ZeroHash, map[string]string{
		"a/a.go":            "package a\n\nfunc use() {\n\tSave(1)\n}\n",
		"a/type.go":         "package a\n\ntype Save struct{}\n",
		"a/z.go":            "package a\n\nfunc Save(n int) {}\n",
		"0/first.go":        "package first\n\nfunc Save() {\n\tx.Save(\"é\", 2) // Save\n}\n",
		"b/save.js":         "function Save() {}\n",
		"b/view.templ":      "package b\n\ntempl Save() {\n}\n",
		"vendor/v/v.go":     "package v\n\nfunc Save() {}\n",
		"b/binary.go":       "package b\x00\nfunc Save() {}\n",
		"node_modules/x.go": "package x\n\nfunc Save() {}\n",
	})
	e.setRef(e.repo, "refs/heads/main", sha)
	e.run()
	v := e.view(testCtx, nil)
	a := e.lookup(v, sha, service.SymbolQuery{Path: "a/a.go", Line: 4, Col: 1})
	e.want("a call", a, "a/z.go:3 0/first.go:3 b/view.templ:3 a/type.go:3", "a/a.go:4 0/first.go:4")
	if a.Scope != service.SymbolsComplete || a.Local || a.Name != "Save" || a.Here.Line != 4 {
		t.Errorf("got %+v", a)
	}
	if p := a.References[1].Places[0]; p.Before != "x." || p.Match != "Save" || p.After != `("é", 2) // Save` {
		t.Errorf("got line %+v", p)
	}
	e.want("a name from no file", e.lookup(v, sha, service.SymbolQuery{Name: "Save"}),
		"0/first.go:3 a/type.go:3 a/z.go:3 b/save.js:1 b/view.templ:3", "0/first.go:4 a/a.go:4")
	e.want("another case", e.lookup(v, sha, service.SymbolQuery{Name: "save"}), "", "")
	if a := e.lookup(v, sha, service.SymbolQuery{Path: "a/a.go", Line: 1, Col: 2}); a.Name != "" {
		t.Errorf("a keyword gave %+v", a)
	}
	if a := e.lookup(v, sha, service.SymbolQuery{Path: "b/binary.go", Line: 2, Col: 6}); a.Name != "" {
		t.Errorf("a binary file gave %+v", a)
	}
	if a := e.lookup(v, sha, service.SymbolQuery{Path: "missing.go", Line: 2, Col: 6}); a.Name != "" {
		t.Errorf("a missing file gave %+v", a)
	}
}

func TestSymbols_LocalNeedsNoBuild(t *testing.T) {
	e := newSymbolEnv(t, nil)
	sha := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc F(n int) int {\n\treturn n\n}\n", "b.go": "package a\n\nvar n = 1\n"})
	e.setRef(e.repo, "refs/heads/main", sha)
	a, err := e.svc.Lookup(testCtx, e.view(testCtx, nil), sha.String(), service.SymbolQuery{Path: "a.go", Line: 4, Col: 8, MayBuild: true})
	if err != nil || !a.Local || a.Scope != service.SymbolsComplete {
		t.Fatalf("got %+v, %v", a, err)
	}
	e.want("parameter", a, "a.go:3", "a.go:4")
	if e.rows() != 0 {
		t.Error("something was read")
	}
}

func TestSymbols_RenameAcrossCommits(t *testing.T) {
	e := newSymbolEnv(t, nil)
	old := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc Old() {}\n", "b.go": "package a\n\nvar _ = Old\n", "c.go": "package a\n"})
	renamed := e.commitMany(old, map[string]string{"a.go": "package a\n\nfunc New() {}\n", "b.go": "package a\n\nvar _ = New\n", "c.go": "package a\n"})
	e.setRef(e.repo, "refs/heads/main", renamed)
	e.run()
	v := e.view(testCtx, nil)
	e.want("old side", e.lookup(v, old, service.SymbolQuery{Path: "b.go", Line: 3, Col: 8}), "a.go:3", "b.go:3")
	if n := e.rows(); n != 3 {
		t.Errorf("%d files stored, want 3", n)
	}
	e.want("new side", e.lookup(v, renamed, service.SymbolQuery{Path: "b.go", Line: 3, Col: 8}), "a.go:3", "b.go:3")
	if n := e.rows(); n != 5 {
		t.Errorf("%d files stored, want the 2 that changed added to 3", n)
	}
	e.want("old name in the new commit", e.lookup(v, renamed, service.SymbolQuery{Name: "Old"}), "", "")
	e.want("new name in the old commit", e.lookup(v, old, service.SymbolQuery{Name: "New"}), "", "")
}

func TestSymbols_PrivateBranch(t *testing.T) {
	e := newSymbolEnv(t, nil)
	base := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc Shared() {}\n"})
	hidden := e.commitMany(base, map[string]string{"a.go": "package a\n\nfunc Shared() {}\n", "s.go": "package a\n\nfunc Secret() { Shared() }\n"})
	e.setRef(e.repo, "refs/heads/main", base)
	e.setRef(e.repo, "refs/heads/secret", hidden)
	e.run()
	invited, public := e.view(testCtx, &e.creator.id), e.view(testCtx, nil)
	e.want("invited", e.lookup(invited, hidden, service.SymbolQuery{Name: "Secret"}), "s.go:3", "")

	e.want("hidden name on main", e.lookup(public, base, service.SymbolQuery{Name: "Secret"}), "", "")
	a := e.lookup(public, base, service.SymbolQuery{Path: "a.go", Line: 3, Col: 5})
	e.want("shared name on main", a, "a.go:3", "")
	if a.MoreReferences || a.Total != 0 {
		t.Errorf("the answer hints at more: %+v", a)
	}

	q := service.SymbolQuery{Name: "Shared", MayBuild: true}
	_, hiddenErr := e.svc.Lookup(testCtx, public, hidden.String(), q)
	_, missingErr := e.svc.Lookup(testCtx, public, strings.Repeat("1", 40), q)
	if !errors.Is(hiddenErr, service.ErrRefNotFound) || hiddenErr.Error() != missingErr.Error() {
		t.Errorf("hidden: %v, missing: %v", hiddenErr, missingErr)
	}
	if _, err := e.svc.Lookup(testCtx, service.RefView{}, base.String(), q); err == nil {
		t.Error("the zero view got an answer")
	}

	if _, err := e.lists.MakeVisible(testCtx, e.list.ID); err != nil {
		t.Fatal(err)
	}
	e.want("made visible", e.lookup(e.view(testCtx, nil), hidden, service.SymbolQuery{Name: "Secret"}), "s.go:3", "")
	e.makePrivate("secret", e.newList(e.creator))
	if _, err := e.svc.Lookup(testCtx, e.view(testCtx, nil), hidden.String(), q); !errors.Is(err, service.ErrRefNotFound) {
		t.Errorf("made private again: %v", err)
	}
}

func TestSymbols_ProgressCountsThisCommitOnly(t *testing.T) {
	e := newSymbolEnv(t, nil)
	base := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc Shared() {}\n", "b.go": "package a\n"})
	hidden := e.commitMany(base, map[string]string{"a.go": "package a\n\nfunc Shared() {}\n", "b.go": "package a\n", "s.go": "package a\n\nfunc Secret() {}\n"})
	e.setRef(e.repo, "refs/heads/main", base)
	e.setRef(e.repo, "refs/heads/secret", hidden)
	q := service.SymbolQuery{Path: "a.go", Line: 3, Col: 5, MayBuild: true}
	if _, err := e.svc.Lookup(testCtx, e.view(testCtx, &e.creator.id), hidden.String(), q); err != nil {
		t.Fatal(err)
	}
	a, err := e.svc.Lookup(testCtx, e.view(testCtx, nil), base.String(), q)
	if err != nil {
		t.Fatal(err)
	}
	if a.Scope != service.SymbolsReading || a.Done != 0 || a.Total != 2 {
		t.Errorf("got %+v", a)
	}
	e.want("while reading", a, "a.go:3", "")
}

func TestSymbols_FolderOnly(t *testing.T) {
	testutil.Parallel(t)
	files := map[string]string{
		"a/a.go": "package a\n\nfunc F() { G() }\n", "a/b.go": "package a\n\nfunc G() {}\n", "a/deep/c.go": "package a\n\nfunc G() {}\n",
		"top.go": "package a\n\nfunc G() { G() }\n",
	}
	q := service.SymbolQuery{Path: "a/a.go", Line: 3, Col: 11, MayBuild: true}
	folder := func(e *symbolEnv, v service.RefView, sha plumbing.Hash, q service.SymbolQuery, why service.SymbolReason) {
		e.t.Helper()
		a, err := e.svc.Lookup(testCtx, v, sha.String(), q)
		if err != nil {
			e.t.Fatal(err)
		}
		if a.Scope != service.SymbolsFolder || a.Reason != why || a.Folder != "a" {
			e.t.Errorf("got %+v", a)
		}
		e.want("folder", a, "a/b.go:3", "a/a.go:3")
	}
	setup := func(t *testing.T, tune func(*config.CodeNavigationConfig)) (*symbolEnv, plumbing.Hash) {
		e := newSymbolEnv(t, tune)
		sha := e.commitMany(plumbing.ZeroHash, files)
		e.setRef(e.repo, "refs/heads/main", sha)
		return e, sha
	}
	t.Run("too large", func(t *testing.T) {
		e, sha := setup(t, func(c *config.CodeNavigationConfig) { c.MaxFiles = 3 })
		folder(e, e.view(testCtx, nil), sha, q, service.SymbolTooLarge)
		a, err := e.svc.Lookup(testCtx, e.view(testCtx, nil), sha.String(), service.SymbolQuery{Name: "G"})
		if err != nil || a.Folder != "" {
			t.Fatalf("got %+v, %v", a, err)
		}
		e.want("top folder", a, "top.go:3", "top.go:3")
	})
	t.Run("a visitor on an old commit", func(t *testing.T) {
		e, sha := setup(t, nil)
		visitor := q
		visitor.MayBuild = false
		folder(e, e.view(testCtx, nil), sha, visitor, service.SymbolVisitor)
		e.run()
		e.lookup(e.view(testCtx, nil), sha, q)
		a, err := e.svc.Lookup(testCtx, e.view(testCtx, nil), sha.String(), visitor)
		if err != nil || a.Scope != service.SymbolsComplete {
			t.Errorf("a complete answer is there but got %+v, %v", a, err)
		}
	})
	t.Run("busy", func(t *testing.T) {
		e, sha := setup(t, nil)
		tip := sha
		for i := range 20 {
			tip = e.commitMany(tip, map[string]string{"n.go": fmt.Sprintf("package n\n\nvar N%d int\n", i)})
			if _, err := e.svc.Lookup(testCtx, e.view(testCtx, &e.owner.id), tip.String(), service.SymbolQuery{Name: "N", MayBuild: true, Person: fmt.Sprint(i / 5)}); err != nil {
				t.Fatal(err)
			}
		}
		folder(e, e.view(testCtx, nil), sha, q, service.SymbolBusy)
	})
	t.Run("five commits of one person are waiting", func(t *testing.T) {
		e, sha := setup(t, nil)
		tip := sha
		for i := range 5 {
			tip = e.commitMany(tip, map[string]string{"n.go": fmt.Sprintf("package n\n\nvar N%d int\n", i)})
			if _, err := e.svc.Lookup(testCtx, e.view(testCtx, &e.owner.id), tip.String(), service.SymbolQuery{Name: "N", MayBuild: true, Person: "a"}); err != nil {
				t.Fatal(err)
			}
		}
		q.Person = "a"
		folder(e, e.view(testCtx, &e.owner.id), sha, q, service.SymbolOwnBusy)
		a, err := e.svc.Lookup(testCtx, e.view(testCtx, &e.owner.id), tip.String(), service.SymbolQuery{Name: "N", MayBuild: true, Person: "a"})
		if err != nil || a.Scope != service.SymbolsReading {
			t.Errorf("a commit that is waiting already: %+v, %v", a, err)
		}
		q.Person = "b"
		if a, err := e.svc.Lookup(testCtx, e.view(testCtx, nil), sha.String(), q); err != nil || a.Scope != service.SymbolsReading {
			t.Errorf("somebody else: %+v, %v", a, err)
		}
	})
}

func TestSymbols_VisitorMayBuild(t *testing.T) {
	e := newSymbolEnv(t, nil)
	v := e.view(testCtx, nil)
	tip := e.commitMany(e.base, map[string]string{"a.go": "package a\n"})
	e.setRef(e.repo, "refs/heads/main", tip)
	e.setRef(e.repo, "refs/tags/v1", tip)
	for _, tc := range []struct {
		name string
		sha  plumbing.Hash
		want bool
	}{{"tip", tip, true}, {"older", e.base, false}, {"hidden tip", e.hidden, false}} {
		if got, err := e.svc.VisitorMayBuild(testCtx, v, tc.sha.String()); err != nil || got != tc.want {
			t.Errorf("%s: got %v, %v", tc.name, got, err)
		}
	}
}

func TestSymbols_Limits(t *testing.T) {
	e := newSymbolEnv(t, nil)
	files := map[string]string{}
	for i := range 30 {
		files[fmt.Sprintf("f%02d.go", i)] = "package a\n\nfunc Many() {}\n\nfunc u() {\n" + strings.Repeat("\tMany()\n", 10) + "}\n"
	}
	sha := e.commitMany(plumbing.ZeroHash, files)
	e.setRef(e.repo, "refs/heads/main", sha)
	e.run()
	a := e.lookup(e.view(testCtx, nil), sha, service.SymbolQuery{Path: "f29.go", Line: 6, Col: 1})
	if len(a.Definitions) != service.SymbolDefinitionsMax || !a.MoreDefinitions || a.ReferenceCount() != service.SymbolReferencesMax || !a.MoreReferences {
		t.Errorf("got %d definitions, %d references", len(a.Definitions), a.ReferenceCount())
	}
	if a.Definitions[0].Path != "f29.go" || a.References[0].Path != "f29.go" {
		t.Error("the open file isn't first")
	}
}

func TestSymbols_FailedBuildRecovers(t *testing.T) {
	e := newSymbolEnv(t, nil)
	sha := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc F() {}\n", "b.go": "package a\n\nvar _ = F\n"})
	e.setRef(e.repo, "refs/heads/main", sha)
	e.exec(`ALTER TABLE symbol_files ADD CONSTRAINT refuse_` + testutil.UniqueSuffix(t) + ` CHECK (repo_id <> ` + fmt.Sprint(e.repo.ID) + `)`)
	var constraint string
	if err := e.db.QueryRow(`SELECT conname FROM pg_constraint WHERE conrelid = 'symbol_files'::regclass AND conname LIKE 'refuse_%'`).Scan(&constraint); err != nil {
		t.Fatal(err)
	}
	drop := sync.OnceFunc(func() { e.exec(`ALTER TABLE symbol_files DROP CONSTRAINT ` + constraint) })
	t.Cleanup(drop)
	now := time.Now()
	e.svc.WithClock(func() time.Time { return now })
	e.run()
	v := e.view(testCtx, nil)
	q := service.SymbolQuery{Path: "a.go", Line: 3, Col: 5, MayBuild: true}
	deadline := time.Now().Add(5 * time.Second)
	for {
		a, err := e.svc.Lookup(testCtx, v, sha.String(), q)
		if err != nil {
			break
		}
		if a.Scope == service.SymbolsComplete || time.Now().After(deadline) {
			t.Fatalf("got %+v", a)
		}
	}
	drop()
	now = now.Add(time.Hour)
	e.want("after the failure", e.lookup(v, sha, q), "a.go:3", "b.go:3")
}

func TestSymbols_ConcurrentLookupsShareABuild(t *testing.T) {
	e := newSymbolEnv(t, nil)
	files := map[string]string{}
	for i := range 80 {
		files[fmt.Sprintf("d%d/f.go", i)] = fmt.Sprintf("package d\n\nfunc F%d() { Shared() }\n", i)
	}
	sha := e.commitMany(plumbing.ZeroHash, files)
	e.setRef(e.repo, "refs/heads/main", sha)
	e.run()
	v := e.view(testCtx, nil)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if a := e.lookup(v, sha, service.SymbolQuery{Name: "Shared"}); a.ReferenceCount() != 80 {
				t.Errorf("got %d references", a.ReferenceCount())
			}
		})
	}
	wg.Wait()
	if n := e.rows(); n != 80 {
		t.Errorf("%d files stored", n)
	}
}

func TestSymbols_Cleanup(t *testing.T) {
	e := newSymbolEnv(t, nil)
	sha := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc F() {}\n", "b.go": "package a\n\nvar _ = F\n"})
	e.setRef(e.repo, "refs/heads/main", sha)
	now := time.Now()
	e.svc.WithClock(func() time.Time { return now })
	e.run()
	v := e.view(testCtx, nil)
	q := service.SymbolQuery{Path: "a.go", Line: 3, Col: 5}
	e.lookup(v, sha, q)
	e.exec(`UPDATE symbol_files SET used_on = CURRENT_DATE - 30 WHERE repo_id = $1`, e.repo.ID)
	if _, err := e.svc.Cleanup(testCtx); err != nil || e.rows() != 2 {
		t.Fatalf("%d files left on the last day, %v", e.rows(), err)
	}
	e.exec(`UPDATE symbol_files SET used_on = CURRENT_DATE - 31 WHERE repo_id = $1`, e.repo.ID)
	if _, err := e.svc.Cleanup(testCtx); err != nil || e.rows() != 0 {
		t.Fatalf("%d files left, %v", e.rows(), err)
	}
	now = now.Add(time.Hour)
	e.want("read again", e.lookup(v, sha, q), "a.go:3", "b.go:3")

	e.exec(`UPDATE symbol_files SET used_on = CURRENT_DATE - 31 WHERE repo_id = $1`, e.repo.ID)
	now = now.Add(time.Hour)
	e.lookup(v, sha, q)
	if _, err := e.svc.Cleanup(testCtx); err != nil || e.rows() != 2 {
		t.Errorf("%d files left after a lookup, %v", e.rows(), err)
	}
}

func TestSymbols_FoldersInsideEachOther(t *testing.T) {
	e := newSymbolEnv(t, nil)
	st := e.git(e.repo).Storer
	sha := testutil.WriteTreeBomb(t, st, "a.go", "package a\n\nfunc F() {}\n", 40)
	e.setRef(e.repo, "refs/heads/main", sha)
	start := time.Now()
	a, err := e.svc.Lookup(testCtx, e.view(testCtx, nil), sha.String(), service.SymbolQuery{Name: "F", MayBuild: true})
	if err != nil || a.Reason != service.SymbolTooLarge {
		t.Errorf("got %+v, %v", a, err)
	}
	if took := time.Since(start); took > 30*time.Second {
		t.Errorf("took %v", took)
	}
}

func TestSymbols_LongPaths(t *testing.T) {
	e := newSymbolEnv(t, nil)
	long := strings.Repeat("d", 200) + "/"
	sha := e.commitMany(plumbing.ZeroHash, map[string]string{strings.Repeat(long, 21) + "a.go": "package a\n", "b.go": "package a\n\nfunc F() {}\n"})
	e.setRef(e.repo, "refs/heads/main", sha)
	a, err := e.svc.Lookup(testCtx, e.view(testCtx, nil), sha.String(), service.SymbolQuery{Name: "F", MayBuild: true})
	if err != nil || a.Reason != service.SymbolTooLarge {
		t.Fatalf("got %+v, %v", a, err)
	}
	e.want("the folder", a, "b.go:3", "")
}

func TestSymbols_OneNameThousandsOfTimes(t *testing.T) {
	e := newSymbolEnv(t, nil)
	files := map[string]string{"0/a.go": "package a\n\nfunc use() { N() }\n", "z.go": "package z\n\nfunc N() {}\n"}
	for i := range 4 {
		files[fmt.Sprintf("m%d.go", i)] = "package a\n" + strings.Repeat("var N int\n", 1500) + strings.Repeat("var _ = N\n", 3000)
	}
	sha := e.commitMany(plumbing.ZeroHash, files)
	e.setRef(e.repo, "refs/heads/main", sha)
	e.run()
	a := e.lookup(e.view(testCtx, nil), sha, service.SymbolQuery{Path: "0/a.go", Line: 3, Col: 13})
	if len(a.Definitions) != service.SymbolDefinitionsMax || !a.MoreDefinitions || a.ReferenceCount() != service.SymbolReferencesMax || !a.MoreReferences {
		t.Errorf("got %d definitions, %d references", len(a.Definitions), a.ReferenceCount())
	}
	if a.Definitions[0].Path != "z.go" {
		t.Errorf("the function isn't first: %+v", a.Definitions[0])
	}
}

func TestSymbols_FolderCut(t *testing.T) {
	e := newSymbolEnv(t, nil)
	files := map[string]string{"a.go": "package a\n\nfunc use() { Zoom() }\n", "zoom.go": "package a\n\nfunc Zoom() {}\n"}
	for i := range 300 {
		files[fmt.Sprintf("f%03d.go", i)] = fmt.Sprintf("package a\n\nvar v%d int\n", i)
	}
	sha := e.commitMany(e.base, files)
	a, err := e.svc.Lookup(testCtx, e.view(testCtx, &e.owner.id), sha.String(), service.SymbolQuery{Path: "a.go", Line: 3, Col: 13, MayBuild: true})
	if err != nil || a.Scope != service.SymbolsFolder || !a.FolderCut || len(a.Definitions) != 0 {
		t.Fatalf("got %+v, %v", a, err)
	}
}

func TestSymbols_PathGitLibraryRefuses(t *testing.T) {
	e := newSymbolEnv(t, nil)
	sha := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc Save() {}\n", "b\tc.go": "package a\n\nvar _ = Save\n"})
	e.setRef(e.repo, "refs/heads/main", sha)
	e.run()
	e.want("a tab in a name", e.lookup(e.view(testCtx, nil), sha, service.SymbolQuery{Path: "a.go", Line: 3, Col: 5}), "a.go:3", "b\tc.go:3")
}

func TestSymbols_NameSpelledAnotherWay(t *testing.T) {
	e := newSymbolEnv(t, nil)
	sha := e.commitMany(plumbing.ZeroHash, map[string]string{"a.php": "<?php\nclass A {\n  public $shared;\n  function f() { return $this->shared; }\n}\n"})
	e.setRef(e.repo, "refs/heads/main", sha)
	e.run()
	a := e.lookup(e.view(testCtx, nil), sha, service.SymbolQuery{Path: "a.php", Name: "$shared", Line: 3, Col: 10})
	if a.Name != "shared" {
		t.Errorf("looked up %q", a.Name)
	}
	e.want("a PHP property", a, "a.php:3", "a.php:4")
}

func TestSymbols_StoreInAnyOrder(t *testing.T) {
	e := newSymbolEnv(t, nil)
	st := store.NewSymbolStore(e.db)
	for range 20 {
		var wg sync.WaitGroup
		for order := range 2 {
			files := make([]store.SymbolFile, 200)
			for i := range files {
				n := i
				if order == 1 {
					n = len(files) - 1 - i
				}
				files[i].Language = "go"
				files[i].Blob[0] = byte(n)
			}
			wg.Go(func() {
				if err := st.Put(testCtx, e.repo.ID, files); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		e.exec(`DELETE FROM symbol_files WHERE repo_id = $1`, e.repo.ID)
	}
}

func TestSymbols_RepositoryTurnsItOffAndOn(t *testing.T) {
	e := newSymbolEnv(t, nil)
	sha := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc F() {}\n", "b.go": "package a\n\nfunc G() { F() }\n"})
	e.setRef(e.repo, "refs/heads/main", sha)
	e.run()
	repos := e.svcs.Repo.WithSymbols(e.svc)
	v, q := e.view(testCtx, nil), service.SymbolQuery{Name: "F"}
	e.want("on", e.lookup(v, sha, q), "a.go:3", "b.go:3")

	features := model.FeatureSettings{Issues: true, Discussions: true, Projects: true, Wiki: true}
	if err := repos.UpdateFeatureToggles(testCtx, e.repo.ID, e.repo.OwnerID, features); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		if e.rows() == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := e.rows(); n != 0 {
		t.Fatalf("%d rows left after turning it off", n)
	}
	features.CodeNavigation = true
	if err := repos.UpdateFeatureToggles(testCtx, e.repo.ID, e.repo.OwnerID, features); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		if a := e.lookup(v, sha, q); definitions(a) != "" {
			e.want("on again", a, "a.go:3", "b.go:3")
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("nothing is found after turning it on again")
}

func TestSymbols_CleanupRemovesWhatWasTurnedOff(t *testing.T) {
	e := newSymbolEnv(t, nil)
	sha := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc F() {}\n"})
	e.setRef(e.repo, "refs/heads/main", sha)
	e.run()
	e.lookup(e.view(testCtx, nil), sha, service.SymbolQuery{Name: "F"})
	testutil.Exec(t, e.db, `UPDATE repositories SET allow_code_navigation = FALSE WHERE id = $1`, e.repo.ID)
	if _, err := e.svc.Cleanup(testCtx); err != nil {
		t.Fatal(err)
	}
	if n := e.rows(); n != 0 {
		t.Errorf("%d rows left", n)
	}
}

func TestSymbols_StopEndsWaitingReads(t *testing.T) {
	e := newSymbolEnv(t, nil)
	sha := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc F() {}\n"})
	e.setRef(e.repo, "refs/heads/main", sha)
	v, q := e.view(testCtx, nil), service.SymbolQuery{Name: "F", MayBuild: true}
	if a, err := e.svc.Lookup(testCtx, v, sha.String(), q); err != nil || a.Scope != service.SymbolsReading {
		t.Fatalf("got %+v, %v", a, err)
	}
	e.svc.Stop(0)
	e.run()
	// The commits of a repository are read one at a time and in order, so a read that Stop left ends before this one.
	other := e.commitMany(plumbing.ZeroHash, map[string]string{"b.go": "package b\n\nfunc G() {}\n"})
	e.setRef(e.repo, "refs/heads/other", other)
	e.want("asked later", e.lookup(e.view(testCtx, nil), other, service.SymbolQuery{Name: "G"}), "b.go:3", "")
	if n := e.rows(); n != 1 {
		t.Errorf("%d files stored, want only the one asked for later", n)
	}
	e.want("asked again", e.lookup(v, sha, q), "a.go:3", "")
}

func TestSymbols_BuildHoldsFewRows(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	e := newSymbolEnv(t, func(c *config.CodeNavigationConfig) { c.MaxFiles = 1000 })
	const count, size = 60, 128 << 10
	files := map[string]string{}
	random := rand.New(rand.NewPCG(1, 1))
	for i := range count {
		var b strings.Builder
		b.WriteString("package a\n\nfunc f() {\n")
		for b.Len() < size {
			fmt.Fprintf(&b, "A%x()\n", random.Uint32())
		}
		files[fmt.Sprintf("f%d.go", i)] = b.String() + "}\n"
	}
	sha := e.commitMany(plumbing.ZeroHash, files)
	clear(files)
	e.setRef(e.repo, "refs/heads/main", sha)
	defer debug.SetGCPercent(debug.SetGCPercent(20))
	e.run()
	peak := testutil.HeapPeak(func() {
		e.lookup(e.view(testCtx, nil), sha, service.SymbolQuery{Name: "f"})
	})
	if n := e.rows(); n != count {
		t.Fatalf("%d rows", n)
	}
	t.Logf("%d files of %d KB added %d MB", count, size>>10, peak>>20)
	if peak > 120<<20 {
		t.Errorf("the heap grew by %d MB", peak>>20)
	}
}

func TestSymbols_HugeFileIsNotLoaded(t *testing.T) {
	e := newSymbolEnv(t, nil)
	sha := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc F() {}\n", "data.js": strings.Repeat("x", 64<<20)})
	e.setRef(e.repo, "refs/heads/main", sha)
	e.run()
	peak := testutil.HeapPeak(func() {
		e.want("the small file", e.lookup(e.view(testCtx, nil), sha, service.SymbolQuery{Name: "F"}), "a.go:3", "")
		if _, err := e.svc.Lookup(testCtx, e.view(testCtx, nil), sha.String(), service.SymbolQuery{Path: "data.js", Line: 1, Col: 1}); !errors.Is(err, symbols.ErrTooLarge) {
			t.Errorf("err = %v, want ErrTooLarge", err)
		}
	})
	if peak > 32<<20 {
		t.Errorf("the heap grew by %d MB", peak>>20)
	}
}

func TestSymbols_ParsingShareIsUsedUp(t *testing.T) {
	e := newSymbolEnv(t, func(c *config.CodeNavigationConfig) { c.MaxFiles = 2 })
	small := e.commitMany(plumbing.ZeroHash, map[string]string{"a.go": "package a\n\nfunc F() {}\n"})
	large := e.commitMany(small, map[string]string{"b.go": "package a\n", "c.go": "package a\n"})
	hidden := e.commitMany(small, map[string]string{"a.go": "package a\n\nfunc Secret() {}\n"})
	e.setRef(e.repo, "refs/heads/main", large)
	e.setRef(e.repo, "refs/heads/secret", hidden)
	e.run()
	now := time.Now()
	e.svc.WithClock(func() time.Time { return now })
	v := e.view(testCtx, nil)
	q := service.SymbolQuery{Path: "a.go", Line: 3, Col: 5, MayBuild: true, Person: "a"}
	e.want("before", e.lookup(v, small, q), "a.go:3", "")

	e.svc.UseUpParsing("a")
	var limit *service.SymbolLimitError
	if _, err := e.svc.Lookup(testCtx, v, small.String(), q); !errors.As(err, &limit) || limit.RetryAfter <= 0 {
		t.Errorf("lookup: %v", err)
	}
	if _, err := e.svc.Outline(testCtx, v, small.String(), "a.go", "a"); !errors.As(err, &limit) {
		t.Errorf("outline: %v", err)
	}
	if _, err := e.svc.Search(testCtx, v, large.String(), service.SymbolSearchQuery{Text: "ff", Person: "a"}); !errors.As(err, &limit) {
		t.Errorf("a search that reads a folder: %v", err)
	}
	if _, err := e.svc.Search(testCtx, v, small.String(), service.SymbolSearchQuery{Text: "ff", Person: "a"}); err != nil {
		t.Errorf("a search of stored names: %v", err)
	}
	if _, err := e.svc.Lookup(testCtx, v, hidden.String(), q); !errors.Is(err, service.ErrRefNotFound) {
		t.Errorf("a hidden commit: %v", err)
	}
	q.Person = "b"
	e.want("somebody else", e.lookup(v, small, q), "a.go:3", "")
	q.Person, now = "a", now.Add(time.Minute)
	e.want("a minute later", e.lookup(v, small, q), "a.go:3", "")
}
