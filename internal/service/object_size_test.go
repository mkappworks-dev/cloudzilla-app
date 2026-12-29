package service_test

import (
	"fmt"
	"runtime/debug"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestSymbols_CloseLooseObjects(t *testing.T) {
	const count = 100
	files := map[string]string{}
	for i := range count {
		files[fmt.Sprintf("f%d.go", i)] = fmt.Sprintf("package a\n\nfunc F%d() {}\n", i)
	}
	e := newSymbolEnv(t, func(c *config.CodeNavigationConfig) { c.MaxFiles = count })
	sha := e.commitMany(plumbing.ZeroHash, files)
	e.setRef(e.repo, "refs/heads/main", sha)
	e.run()
	v := e.view(testCtx, nil)

	// A collection would close the files that were forgotten.
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	before := testutil.OpenFiles(t)
	check := func(what string) {
		t.Helper()
		if n := testutil.OpenFiles(t) - before; n > count/4 {
			t.Errorf("%s left %d files open", what, n)
		}
		before = testutil.OpenFiles(t)
	}
	e.want("a read", e.lookup(v, sha, service.SymbolQuery{Name: "F7"}), "f7.go:3", "")
	check("a read")
	for i := range count {
		if _, err := e.svc.Outline(testCtx, v, sha.String(), fmt.Sprintf("f%d.go", i), ""); err != nil {
			t.Fatal(err)
		}
	}
	check("outlines")
	for i := range count {
		e.lookup(v, sha, service.SymbolQuery{Path: fmt.Sprintf("f%d.go", i), Line: 3, Col: 5})
	}
	check("lookups")
}
