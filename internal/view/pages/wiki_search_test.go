package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestWikiSearch_SlugOnlyWhenItDiffers(t *testing.T) {
	hit := func(slug, title string) view.WikiSearchHitView {
		return view.WikiSearchHitView{WikiSearchHit: service.WikiSearchHit{Slug: slug, Title: title, TitleSegments: []service.WikiTextSegment{{Text: title}}}}
	}
	out := renderPage(t, pages.WikiSearch(view.WikiSearchData{
		Owner: "ada", RepoName: "hollow", Query: "setup", Pages: 2,
		Hits: []view.WikiSearchHitView{hit("Setup-on-mac", "Setup on Mac"), hit("Install", "Getting started")},
	}))
	if strings.Contains(out, ">Setup-on-mac</span>") {
		t.Error("a slug that is the title with hyphens is repeated")
	}
	if !strings.Contains(out, ">Install</span>") {
		t.Error("a slug unlike its title is hidden")
	}
}

func TestWikiSearch_EmptyResultNamesNextSteps(t *testing.T) {
	data := view.WikiSearchData{Owner: "ada", RepoName: "hollow", Query: "zebra", Pages: 3, CanWrite: true}
	out := renderPage(t, pages.WikiSearch(data))
	for _, want := range []string{"Nothing in this wiki mentions “zebra”", `href="/ada/hollow/wiki/new"`, "Clear search"} {
		if !strings.Contains(out, want) {
			t.Errorf("empty search lacks %q", want)
		}
	}
	data.CanWrite = false
	if out := renderPage(t, pages.WikiSearch(data)); strings.Contains(out, "/wiki/new") {
		t.Error("a reader is offered Create page")
	}
	if out := renderPage(t, pages.WikiSearch(view.WikiSearchData{Owner: "ada", RepoName: "hollow", Refused: view.WikiSearchBlank, Pages: 3})); strings.Contains(out, "Clear search") {
		t.Error("a blank search shows the no-match box")
	}
}

func TestWikiSearch_HasOneSearchBox(t *testing.T) {
	out := renderToString(t, pages.WikiSearch(view.WikiSearchData{Owner: "a", RepoName: "r", Query: "deploy"}))
	if n := strings.Count(out, `<input id="wiki-search`); n != 1 {
		t.Errorf("%d search boxes, want 1", n)
	}
}
