package components

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func renderOutline(t *testing.T, files []service.FileDiff) string {
	t.Helper()
	var buf bytes.Buffer
	if err := FileOutline(files).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	return buf.String()
}

var outlineEntry = regexp.MustCompile(`(?s)<li[^>]*>.*?</li>`)

func TestFileOutline_OneEntryPerFileWithStatusCountsAndAnchor(t *testing.T) {
	files := []service.FileDiff{
		{OldPath: "src/a.go", NewPath: "src/a.go", Added: 3, Deleted: 1},
		{OldPath: "new.txt", NewPath: "new.txt", IsNew: true, Added: 2},
		{OldPath: "gone.txt", NewPath: "gone.txt", IsDelete: true, Deleted: 4},
		{OldPath: "docs/old.md", NewPath: "docs/guides/new.md"},
		{OldPath: "run.sh", NewPath: "run.sh"},
		{OldPath: "logo.png", NewPath: "logo.png", IsBinary: true},
	}
	out := renderOutline(t, files)

	entries := outlineEntry.FindAllString(out, -1)
	if len(entries) != len(files) {
		t.Fatalf("got %d entries, want %d:\n%s", len(entries), len(files), out)
	}
	for i, want := range [][]string{
		{`href="#diff-0"`, "Modified:", "●", "src/a.go", "+3", "−1"},
		{`href="#diff-1"`, "Added:", ">+<", "new.txt", "+2"},
		{`href="#diff-2"`, "Deleted:", ">−<", "gone.txt", "−4"},
		{`href="#diff-3"`, "Renamed:", "→", "docs/old.md → docs/guides/new.md"},
		{`href="#diff-4"`, "Modified:", "run.sh"},
		{`href="#diff-5"`, "Modified:", "logo.png", "binary"},
	} {
		for _, s := range want {
			if !strings.Contains(entries[i], s) {
				t.Errorf("entry %d lacks %q:\n%s", i, s, entries[i])
			}
		}
	}
	if !strings.Contains(entries[3], `title="docs/old.md → docs/guides/new.md"`) {
		t.Errorf("a rename's full path belongs in title:\n%s", entries[3])
	}
	for i, e := range entries {
		if strings.Contains(e, "+0<") || strings.Contains(e, "−0<") {
			t.Errorf("entry %d shows a zero count:\n%s", i, e)
		}
	}
	if strings.Contains(entries[5], "+0") {
		t.Errorf("a binary file shows no line counts:\n%s", entries[5])
	}
	if strings.Contains(out, `id="outline-q"`) {
		t.Errorf("six files need no filter field")
	}
}

func TestFileOutline_FilterAbove20Files(t *testing.T) {
	files := func(n int) []service.FileDiff {
		var fs []service.FileDiff
		for i := range n {
			p := fmt.Sprintf("internal/f%d.go", i)
			fs = append(fs, service.FileDiff{OldPath: p, NewPath: p, Added: 1})
		}
		return fs
	}
	if out := renderOutline(t, files(20)); strings.Contains(out, `id="outline-q"`) {
		t.Errorf("20 files show a filter field; it starts above 20")
	}
	out := renderOutline(t, files(60))
	if !strings.Contains(out, `id="outline-q"`) {
		t.Fatalf("60 files show no filter field")
	}
	if n := len(outlineEntry.FindAllString(out, -1)); n != 60 {
		t.Errorf("got %d entries, want 60", n)
	}
	if !strings.Contains(out, `data-path="internal/f59.go"`) {
		t.Errorf("entries carry no lower-cased data-path for the filter")
	}
}

func TestFileOutline_NoFilesRendersNothing(t *testing.T) {
	if out := strings.TrimSpace(renderOutline(t, nil)); out != "" {
		t.Errorf("an empty commit renders an outline: %q", out)
	}
}

func TestFileOutline_NarrowSummaryOffersAJump(t *testing.T) {
	out := renderOutline(t, []service.FileDiff{{OldPath: "a.go", NewPath: "a.go", Added: 1}})
	summary := regexp.MustCompile(`(?s)<summary.*?</summary>`).FindString(out)
	for _, want := range []string{
		`<span class="lg:hidden">Jump to a changed file</span>`,
		`<span class="max-lg:hidden">Files changed</span>`,
		`data-outline-current`,
	} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary lacks %s:\n%s", want, summary)
		}
	}
	// Sticky only once the script marks the nav: without JavaScript the outline renders open and must not cover the diffs.
	nav := regexp.MustCompile(`<nav[^>]*>`).FindString(out)
	if !strings.Contains(nav, "max-lg:data-js:sticky") || strings.Contains(nav, " max-lg:sticky") {
		t.Errorf("nav is not sticky-with-JavaScript-only below lg: %s", nav)
	}
}
