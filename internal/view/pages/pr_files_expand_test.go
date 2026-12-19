package pages

import (
	"regexp"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

var (
	expanderRow = regexp.MustCompile(`(?s)<tr class="diff-expander">(.*?)</tr>`)
	expandGet   = regexp.MustCompile(`hx-get="([^"]*)"`)
	cellSpan    = regexp.MustCompile(`<td(?: colspan="(\d)")?`)
)

func ctx(oldNum, newNum int) service.DiffLine {
	return service.DiffLine{Type: "ctx", Content: "x", OldNum: oldNum, NewNum: newNum}
}

// expandableFile has 7 hidden lines above its first hunk, 23 between its hunks and 7 after its last.
func expandableFile() service.FileDiff {
	return service.FileDiff{
		OldPath: "app.go", NewPath: "app.go", NewLines: 51,
		OldBlob: plumbing.NewHash(strings.Repeat("a", 40)), NewBlob: plumbing.NewHash(strings.Repeat("b", 40)),
		Hunks: []service.DiffHunk{
			{Header: "@@ -8,6 +8,7 @@", Lines: []service.DiffLine{ctx(8, 8), ctx(9, 9), ctx(10, 10), {Type: "add", Content: "y", NewNum: 11}, ctx(11, 12), ctx(12, 13), ctx(13, 14)}},
			{Header: "@@ -37,7 +38,7 @@", Lines: []service.DiffLine{ctx(37, 38), ctx(38, 39), ctx(39, 40), {Type: "del", Content: "x", OldNum: 40}, {Type: "add", Content: "y", NewNum: 41}, ctx(41, 42), ctx(42, 43), ctx(43, 44)}},
		},
	}
}

type renderedExpander struct {
	labels  []string
	columns int
}

func expanders(t *testing.T, out string) []renderedExpander {
	t.Helper()
	var got []renderedExpander
	for _, m := range expanderRow.FindAllStringSubmatch(out, -1) {
		var e renderedExpander
		for _, l := range regexp.MustCompile(`aria-label="([^"]*)"`).FindAllStringSubmatch(m[1], -1) {
			e.labels = append(e.labels, l[1])
		}
		for _, c := range cellSpan.FindAllStringSubmatch(m[1], -1) {
			if c[1] == "" {
				e.columns++
			} else {
				e.columns += int(c[1][0] - '0')
			}
		}
		if !strings.Contains(m[1], `hx-target="closest tr"`) || !strings.Contains(m[1], `hx-swap="outerHTML"`) {
			t.Errorf("expander row doesn't swap itself: %s", m[1])
		}
		got = append(got, e)
	}
	return got
}

func TestPRFileDiff_ExpandersStandInForHiddenLines(t *testing.T) {
	for layout, tc := range map[string]struct {
		out     string
		columns int
	}{
		"unified": {renderHTML(t, prFileDiff(filesData(nil), expandableFile())), 3},
		"split":   {renderHTML(t, prFileSplitDiff(filesData(nil), expandableFile())), 4},
	} {
		got := expanders(t, tc.out)
		want := [][]string{
			{"Show 7 hidden lines"},
			{"Show 20 more lines below", "Show 20 more lines above", "Show all 23 lines"},
			{"Show 7 hidden lines"},
		}
		if len(got) != len(want) {
			t.Fatalf("%s: %d expander rows, want %d", layout, len(got), len(want))
		}
		for i, e := range got {
			if strings.Join(e.labels, "|") != strings.Join(want[i], "|") {
				t.Errorf("%s row %d: buttons %q, want %q", layout, i, e.labels, want[i])
			}
			if e.columns != tc.columns {
				t.Errorf("%s row %d spans %d columns, want %d", layout, i, e.columns, tc.columns)
			}
		}
		for _, text := range []string{">7 hidden lines<", ">Show all 23 lines<"} {
			if !strings.Contains(tc.out, text) {
				t.Errorf("%s: visible expander text %q missing", layout, text)
			}
		}
		if n := strings.Count(tc.out, `<div class="flex max-sm:flex-wrap items-center min-w-0 text-muted-foreground">`); n != len(want) {
			t.Errorf("%s: %d expander lines for %d gaps; a gap is one line however many buttons it has", layout, n, len(want))
		}
		if !strings.Contains(tc.out, "/fragments/acme/widgets/pulls/7/expand?") || !strings.Contains(tc.out, "layout="+layout) {
			t.Errorf("%s: expand URL missing:\n%s", layout, tc.out)
		}
		if n := strings.Count(tc.out, `<span class="diff-expander-header px-3 max-sm:px-2 sm:truncate max-sm:py-0.5 max-sm:[overflow-wrap:anywhere] select-none">@@ -`); n != 2 {
			t.Errorf("%s: %d hunk headers carry the diff-expander-header hook the wrap CSS needs, want 2", layout, n)
		}
		if n := strings.Count(tc.out, ">@@ -8,6 +8,7 @@</span>") + strings.Count(tc.out, ">@@ -37,7 +38,7 @@</span>"); n != 2 {
			t.Errorf("%s: hunk headers shown %d times, want 2", layout, n)
		}
	}
}

func TestPRFileDiff_NoExpanderWithoutHiddenLines(t *testing.T) {
	if got := expanders(t, renderHTML(t, prFileDiff(filesData(nil), modifiedFile("app.go")))); len(got) != 0 {
		t.Errorf("a diff without NewLines got %d expander rows", len(got))
	}
}

func TestDiffExpansion_KeepsTheRestOfTheGapOnTheFarSide(t *testing.T) {
	e := view.DiffExpander{Endpoint: "/e", Layout: "unified", Path: "app.go", Blob: "b", Header: "@@ -37,7 +38,7 @@", Gap: view.DiffGap{From: 15, To: 17, Delta: 1}}
	lines := []service.DiffLine{{Type: "ctx", Content: "line 17", OldNum: 17, NewNum: 18}}
	out := renderHTML(t, fragments.DiffExpansion(view.DiffExpansion{Layout: "unified", Above: &e, Lines: lines}))
	if row, line := strings.Index(out, "diff-expander"), strings.Index(out, "line 17"); row < 0 || line < row {
		t.Errorf("expanding up: want the rest of the gap above the lines:\n%s", out)
	}
	for _, want := range []string{">17</span></td>", ">18</td>", "Show 3 hidden lines"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	split := renderHTML(t, fragments.DiffExpansion(view.DiffExpansion{Layout: "split", Lines: lines}))
	if n := strings.Count(split, "line 17"); n != 2 {
		t.Errorf("split expansion shows the line %d times, want once per side", n)
	}
}

func TestExpandGet_URLsAreEscaped(t *testing.T) {
	f := expandableFile()
	f.NewPath = `a"b&c.go`
	out := renderHTML(t, prFileDiff(filesData(nil), f))
	for _, m := range expandGet.FindAllStringSubmatch(out, -1) {
		if strings.Contains(m[1], `"`) || strings.Contains(m[1], "&c.go") {
			t.Errorf("unescaped expand URL %q", m[1])
		}
	}
}
