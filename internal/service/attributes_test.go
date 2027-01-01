package service

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitattributes"
)

func TestMarkFiles(t *testing.T) {
	t.Parallel()
	st := memory.NewStorage()
	tree := treeOf(t, st, map[string]string{
		".gitattributes":        "*.lock -diff\n*.gen linguist-generated\n*.tpl linguist-language=HTML",
		"api/.gitattributes":    "*.gen -linguist-generated",
		"api.v1":                "sorts between api and api/",
		"web/app/index.html":    "",
		"big/.gitattributes":    "* -diff\n" + strings.Repeat("#\n", gitattributes.MaxFileBytes/2),
		"docs/.gitattributes/x": "",
	})
	files := []FileDiff{
		{NewPath: "a.gen"}, {NewPath: "api/x/a.gen"}, {OldPath: "gone.lock", IsDelete: true}, {OldPath: "a.lock", NewPath: "a.txt"},
		{NewPath: "new/folder/b.lock"}, {NewPath: "pic.lock", IsBinary: true}, {NewPath: "web/x.tpl"}, {NewPath: "big/a"},
	}
	markFiles(context.Background(), st, tree, files)
	type mark struct {
		generated, diffOff bool
		language           string
	}
	want := []mark{{generated: true}, {}, {diffOff: true}, {}, {diffOff: true}, {}, {language: "HTML"}, {}}
	for i, f := range files {
		if got := (mark{f.Generated, f.DiffOff, f.Language}); got != want[i] {
			t.Errorf("%s: got %+v, want %+v", f.DisplayPath(), got, want[i])
		}
	}
}

func TestMarkFiles_MarksNothingPastTheLimit(t *testing.T) {
	t.Parallel()
	st := memory.NewStorage()
	tree := treeOf(t, st, map[string]string{".gitattributes": "a linguist-generated\n" + strings.Repeat("*a*a*a*b -diff\n", 9_000)})
	files := []FileDiff{{NewPath: "a"}}
	for range 300 {
		files = append(files, FileDiff{NewPath: strings.Repeat("a", 200)})
	}
	markFiles(context.Background(), st, tree, files)
	if files[0].Generated {
		t.Error("a file was marked although the others could not be checked")
	}
}

func TestMarkFiles_CountsEmptyFiles(t *testing.T) {
	t.Parallel()
	st := memory.NewStorage()
	content := map[string]string{".gitattributes": "a linguist-generated"}
	files := []FileDiff{{NewPath: "a"}}
	for i := range diffAttributeSteps/attributeFileSteps + 1 {
		dir := fmt.Sprintf("d%d/", i)
		content[dir+".gitattributes"] = ""
		files = append(files, FileDiff{NewPath: dir + "x"})
	}
	markFiles(context.Background(), st, treeOf(t, st, content), files)
	if files[0].Generated {
		t.Error("reading thousands of empty files cost nothing")
	}
}

func TestMarkFiles_ChargesForReadingAFolderAgain(t *testing.T) {
	t.Parallel()
	st := memory.NewStorage()
	r := newAttributeReader(context.Background(), st, treeOf(t, st, map[string]string{"a/x": "", "b/x": "", "c/x": ""}), 250)
	r.b.room, r.b.folders = 0, map[plumbing.Hash][]object.TreeEntry{}
	if _, ok := r.of("a/x"); !ok {
		t.Fatal("the first folder used up the steps")
	}
	r.of("b/x")
	if _, ok := r.of("c/x"); ok {
		t.Error("reading the root again cost nothing")
	}
}

func TestMarkFiles_IgnoresALink(t *testing.T) {
	t.Parallel()
	st := memory.NewStorage()
	link := object.TreeEntry{Name: ".gitattributes", Mode: filemode.Symlink, Hash: putBlob(t, st, "* -diff")}
	files := []FileDiff{{NewPath: "a"}}
	markFiles(context.Background(), st, putObject(t, st, &object.Tree{Entries: []object.TreeEntry{link}}), files)
	if files[0].DiffOff {
		t.Error("a link was read as a .gitattributes file")
	}
}
