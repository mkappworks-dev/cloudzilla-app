package service

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func hitSlugs(hits []WikiSearchHit) []string {
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.Slug
	}
	return out
}

func segmentsText(segs []WikiTextSegment) (text, marked string) {
	var t, m strings.Builder
	for _, s := range segs {
		t.WriteString(s.Text)
		if s.Match {
			m.WriteString("[" + s.Text + "]")
		} else {
			m.WriteString(s.Text)
		}
	}
	return t.String(), m.String()
}

func TestWikiSearch_TitleMatchesRankFirst(t *testing.T) {
	t.Parallel()
	svc := newWikiTestService(t)
	saveWikiPage(t, svc, "Home", "# Welcome\n\nSee the release notes.\n", "Add Home", wikiTestAuthor)
	saveWikiPage(t, svc, "Busy", "# Busy\n\nrelease, release and release again.\n", "Add Busy", wikiTestAuthor)
	saveWikiPage(t, svc, "Release-process", "# Release process\n\nTag it.\n", "Add Release-process", wikiTestAuthor)
	saveWikiPage(t, svc, "Unrelated", "# Unrelated\n\nNothing here.\n", "Add Unrelated", wikiTestAuthor)

	got, err := svc.WikiSearch(context.Background(), "alice", "proj", "release")
	if err != nil {
		t.Fatalf("WikiSearch: %v", err)
	}
	if want := []string{"Release-process", "Busy", "Home"}; !reflect.DeepEqual(hitSlugs(got.Hits), want) {
		t.Errorf("order = %v, want %v", hitSlugs(got.Hits), want)
	}
	top := got.Hits[0]
	if top.Title != "Release process" || !top.TitleMatch {
		t.Errorf("top hit = %+v", top)
	}
	if _, marked := segmentsText(top.TitleSegments); marked != "[Release] process" {
		t.Errorf("title segments = %q", marked)
	}
	if got.Hits[1].Matches != 3 || got.Hits[2].Matches != 1 {
		t.Errorf("matches = %d, %d; want 3, 1", got.Hits[1].Matches, got.Hits[2].Matches)
	}
	if got.Pages != 4 {
		t.Errorf("Pages = %d, want 4", got.Pages)
	}
	for _, hit := range got.Hits {
		if hit.LastEdit == nil || hit.LastEdit.Message != "Add "+hit.Slug {
			t.Errorf("%s LastEdit = %+v, want its creating commit", hit.Slug, hit.LastEdit)
		}
	}
}

func TestWikiSearch_EveryWordMustMatchIgnoringCase(t *testing.T) {
	t.Parallel()
	svc := newWikiTestService(t)
	saveWikiPage(t, svc, "Both", "# Both\n\nThe PROCESS for a Release.\n", "Add Both", wikiTestAuthor)
	saveWikiPage(t, svc, "One", "# One\n\nOnly release here.\n", "Add One", wikiTestAuthor)
	saveWikiPage(t, svc, "Deploy-guide", "# Guide\n\nShip the release.\n", "Add Deploy-guide", wikiTestAuthor)

	got, err := svc.WikiSearch(context.Background(), "alice", "proj", "  release   process ")
	if err != nil {
		t.Fatalf("WikiSearch: %v", err)
	}
	if want := []string{"Both"}; !reflect.DeepEqual(hitSlugs(got.Hits), want) {
		t.Errorf("hits = %v, want %v", hitSlugs(got.Hits), want)
	}

	got, _ = svc.WikiSearch(context.Background(), "alice", "proj", "DEPLOY release")
	if want := []string{"Deploy-guide"}; !reflect.DeepEqual(hitSlugs(got.Hits), want) {
		t.Errorf("slug match hits = %v, want %v", hitSlugs(got.Hits), want)
	}
	if !got.Hits[0].TitleMatch {
		t.Error("a slug match does not rank as a title match")
	}
}

func TestWikiSearch_SkipsHugePagesAndCapsResults(t *testing.T) {
	t.Parallel()
	svc := newWikiTestService(t)
	saveWikiPage(t, svc, "Huge", "needle "+strings.Repeat("x", wikiSearchMaxBlob), "Add Huge", wikiTestAuthor)
	for i := range 51 {
		slug := fmt.Sprintf("P%02d", i)
		saveWikiPage(t, svc, slug, "a needle\n", "Add "+slug, wikiTestAuthor)
	}

	got, err := svc.WikiSearch(context.Background(), "alice", "proj", "needle")
	if err != nil {
		t.Fatalf("WikiSearch: %v", err)
	}
	if len(got.Hits) != 50 {
		t.Errorf("got %d hits, want 50", len(got.Hits))
	}
	for _, h := range got.Hits {
		if h.Slug == "Huge" {
			t.Error("a page over 1 MiB was searched")
		}
	}
	if got.Hits[0].Slug != "P00" || got.Hits[49].Slug != "P49" {
		t.Errorf("equal hits not in sidebar order: first %s, last %s", got.Hits[0].Slug, got.Hits[49].Slug)
	}
}

func TestWikiSearch_SnippetCutsAroundTheMatch(t *testing.T) {
	t.Parallel()
	svc := newWikiTestService(t)
	long := strings.Repeat("word ", 80)
	saveWikiPage(t, svc, "Start", "# Start\n\nneedle "+long+"\n", "Add Start", wikiTestAuthor)
	saveWikiPage(t, svc, "End", "# End\n\n"+long+"needle\n", "Add End", wikiTestAuthor)
	saveWikiPage(t, svc, "Short", "# Short\n\nfirst line\na <b>Needle</b> line\n", "Add Short", wikiTestAuthor)

	got, err := svc.WikiSearch(context.Background(), "alice", "proj", "needle")
	if err != nil {
		t.Fatalf("WikiSearch: %v", err)
	}
	snippets := map[string]string{}
	for _, h := range got.Hits {
		text, marked := segmentsText(h.Snippet)
		if n := len([]rune(text)); n > wikiSnippetLen+2 {
			t.Errorf("%s snippet is %d runes", h.Slug, n)
		}
		snippets[h.Slug] = marked
	}
	if s := snippets["Start"]; !strings.HasPrefix(s, "[needle] word") || !strings.HasSuffix(s, "…") {
		t.Errorf("start snippet = %q", s)
	}
	if s := snippets["End"]; !strings.HasPrefix(s, "…") || !strings.HasSuffix(s, "word [needle]") {
		t.Errorf("end snippet = %q", s)
	}
	if s := snippets["Short"]; s != "a <b>[Needle]</b> line" {
		t.Errorf("short snippet = %q", s)
	}
}

func TestWikiSearch_RefusesBlankAndShortQueries(t *testing.T) {
	t.Parallel()
	svc := newWikiTestService(t)
	if _, err := svc.WikiSearch(context.Background(), "alice", "proj", "   "); !errors.Is(err, ErrWikiQueryBlank) {
		t.Errorf("blank: err = %v", err)
	}
	if _, err := svc.WikiSearch(context.Background(), "alice", "proj", "a b"); !errors.Is(err, ErrWikiQueryTooShort) {
		t.Errorf("short: err = %v", err)
	}
	got, err := svc.WikiSearch(context.Background(), "alice", "proj", "release")
	if err != nil || got.Pages != 0 || len(got.Hits) != 0 {
		t.Errorf("empty wiki = %+v, %v", got, err)
	}
	if got.Query != "release" {
		t.Errorf("Query = %q", got.Query)
	}
	got, _ = svc.WikiSearch(context.Background(), "alice", "proj", strings.Repeat("é", 300))
	if n := len([]rune(got.Query)); n != wikiMaxQuery {
		t.Errorf("query kept %d runes, want %d", n, wikiMaxQuery)
	}
}

func TestSnippetWindow_MatchLongerThanWindowKeepsWholeMatch(t *testing.T) {
	word := strings.Repeat("x", 190)
	line := "intro " + word + " tail words that follow the match for a while " + strings.Repeat("y ", 80)
	ms := strings.Index(line, word)
	me := ms + len(word)
	start, end := snippetWindow(line, ms, me)
	if start > ms || end < me || end > len(line) {
		t.Fatalf("window [%d,%d) does not cover match [%d,%d)", start, end, ms, me)
	}
}

func TestPlainMarkdownLine(t *testing.T) {
	for in, want := range map[string]string{
		"See [the README](../) for setup.":         "See the README for setup.",
		"## Install `cz` with **brew**":            "Install cz with brew",
		"- [x] Ship the *first* release":           "Ship the first release",
		"> Note: ![logo](logo.png) is optional":    "Note: logo is optional",
		"1. Run <https://example.test/setup> once": "Run https://example.test/setup once",
		"| Key | Value |":                          "Key · Value",
		"|---|:---:|":                              "",
		"keep snake_case_names and 2*3*4 alone":    "keep snake_case_names and 2*3*4 alone",
	} {
		if got := plainMarkdownLine(in); got != want {
			t.Errorf("plainMarkdownLine(%q) = %q, want %q", in, got, want)
		}
	}
}
