package service_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
)

func TestOutline(t *testing.T) {
	e := newSymbolEnv(t, nil)
	main := e.commitMany(plumbing.ZeroHash, map[string]string{
		"a/a.go":    "package a\n\ntype T struct{ field int }\n\nfunc (t T) Run() {}\n",
		"large.go":  "package a\n//" + strings.Repeat("x", symbols.MaxBytes),
		"binary.go": "package a\x00",
		"lfs.go":    "version https://git-lfs.github.com/spec/v1\noid sha256:" + strings.Repeat("a", 64) + "\nsize 12\n",
		"notes.txt": "a\n",
	})
	hidden := e.commitMany(main, map[string]string{"a/a.go": "package a\n\nfunc Secret() {}\n"})
	e.setRef(e.repo, "refs/heads/main", main)
	e.setRef(e.repo, "refs/heads/secret", hidden)
	v := e.view(testCtx, nil)

	o, err := e.svc.Outline(testCtx, v, main.String(), "a/a.go", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Entries) != 2 || o.Entries[0].Name != "T" || o.Entries[1].Name != "Run" || o.Entries[1].Depth != 1 {
		t.Errorf("got %+v", o.Entries)
	}
	if n := e.rows(); n != 0 {
		t.Errorf("an outline stored %d files", n)
	}
	for _, tc := range []struct {
		name, sha, path string
		want            error
	}{
		{"hidden commit", hidden.String(), "a/a.go", service.ErrRefNotFound},
		{"missing commit", strings.Repeat("1", 40), "a/a.go", service.ErrRefNotFound},
		{"branch name", "main", "a/a.go", service.ErrRefNotFound},
		{"missing file", main.String(), "a/b.go", object.ErrFileNotFound},
		{"no path", main.String(), "", object.ErrFileNotFound},
		{"folder", main.String(), "a", symbols.ErrUnsupported},
		{"large file", main.String(), "large.go", symbols.ErrTooLarge},
		{"binary file", main.String(), "binary.go", symbols.ErrBinary},
		{"large file's pointer", main.String(), "lfs.go", symbols.ErrUnsupported},
		{"other language", main.String(), "notes.txt", symbols.ErrUnsupported},
	} {
		if _, err := e.svc.Outline(testCtx, v, tc.sha, tc.path, ""); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
	}
}
