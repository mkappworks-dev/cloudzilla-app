package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestIsMarkdownFilename(t *testing.T) {
	for name, want := range map[string]bool{
		"README.md": true, "notes.MARKDOWN": true, "page.mdx": true, " a.md ": true,
		"main.go": false, "md": false, "Makefile": false, "": false, "a.md.bak": false,
	} {
		if got := components.IsMarkdownFilename(name); got != want {
			t.Errorf("IsMarkdownFilename(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestGistEdit_MarkdownToolsOnlyForMarkdownFiles(t *testing.T) {
	out := renderToString(t, pages.GistEdit(view.GistEditData{
		Gist: model.Gist{ID: "g1", Public: false},
		Files: []model.GistFile{
			{Filename: "main.go", Content: "package main"},
			{Filename: "notes.md", Content: "# hi"},
		},
	}))
	if got := strings.Count(out, "data-md-plain"); got != 1 {
		t.Errorf("%d editors are plain, want only the .go file's", got)
	}
	requireAll(t, "gist edit", out, `data-file-kind`, `file-editor-kind.js`)
	if strings.Index(out, `name="visibility"`) > strings.Index(out, `id="file-rows"`) {
		t.Error("visibility comes after the files, want it near the top")
	}
	if !strings.Contains(out, `value="private" checked`) {
		t.Error("a private gist doesn't show Private selected")
	}
}

func TestGistNew_DefaultsToPrivate(t *testing.T) {
	out := renderToString(t, pages.GistNew(view.GistNewData{}))
	if !strings.Contains(out, `value="private" checked`) || strings.Contains(out, `value="public" checked`) {
		t.Error("new gist should default to Private")
	}
}

func TestWiki_OneNamingRuleOnBothForms(t *testing.T) {
	const rule = "Letters, numbers, spaces, hyphens and underscores, up to 100 characters. “Deployment checklist” gets the URL /wiki/Deployment-checklist."
	newOut := renderToString(t, pages.WikiNew(view.WikiNewData{Owner: "a", RepoName: "r"}))
	editOut := renderToString(t, pages.WikiEdit(view.WikiEditData{Owner: "a", RepoName: "r", Slug: "Home"}))
	requireAll(t, "new wiki page", newOut, rule)
	requireAll(t, "edit wiki page", editOut, rule, "Changing it renames the page")
	if strings.Contains(editOut, `pattern="[A-Za-z0-9_-]`) {
		t.Error("the edit form still rejects the spaces the new form accepts")
	}
}

func TestWikiPage_DeleteLivesInAMenu(t *testing.T) {
	out := renderToString(t, pages.WikiPage(view.WikiPageData{Owner: "a", RepoName: "r", Slug: "Home", CanWrite: true, CanManage: true, Exists: true}))
	requireAll(t, "wiki page", out, `aria-label="More page actions"`, `role="menuitem"`, "Delete page…")
}

func TestReleaseNew_SaysWhetherTheTagExists(t *testing.T) {
	out := renderToString(t, pages.ReleaseNew(view.ReleaseNewData{
		Owner: "a", RepoName: "r", Repo: model.Repository{DefaultBranch: "main"}, Tags: []string{"v1.0.0"},
	}))
	requireAll(t, "release form", out, `<datalist id="r-tag-options">`, `value="v1.0.0"`, `x-model="tag"`, `id="r-tag-state"`)
}
