package pages_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func commitPage(t *testing.T, files []service.FileDiff) string {
	sha := strings.Repeat("c", 40)
	return renderPage(t, pages.Commit(view.CommitData{
		Owner: "o", RepoName: "r",
		Commit: &service.CommitDetail{Hash: sha[:7], FullHash: sha, Message: "m", Files: files},
	}))
}

func TestCommit_OutlineLinksEachDiffAnchor(t *testing.T) {
	out := commitPage(t, []service.FileDiff{
		{OldPath: "a.go", NewPath: "a.go", Added: 1},
		{OldPath: "b.go", NewPath: "b.go", IsNew: true, Added: 2},
	})

	nav := strings.Index(out, `aria-label="Changed files"`)
	first := strings.Index(out, `<details id="diff-0"`)
	if nav < 0 || first < 0 || !strings.Contains(out, `<details id="diff-1"`) {
		t.Fatalf("want the outline and file cards diff-0 and diff-1:\n%s", out)
	}
	if nav > first {
		t.Errorf("the outline must come before the diffs, for keyboard order")
	}
	for _, href := range []string{`href="#diff-0"`, `href="#diff-1"`} {
		if !strings.Contains(out[nav:first], href) {
			t.Errorf("outline lacks %s", href)
		}
	}
}

func TestCommit_OneFileStillHasAnOutline(t *testing.T) {
	out := commitPage(t, []service.FileDiff{{OldPath: "a.go", NewPath: "a.go", Added: 1}})
	if !strings.Contains(out, `aria-label="Changed files"`) || !strings.Contains(out, `href="#diff-0"`) {
		t.Errorf("a one-file commit has no outline")
	}
}

func TestCommit_EmptyCommitHasNoOutlineColumn(t *testing.T) {
	out := commitPage(t, nil)
	if strings.Contains(out, `aria-label="Changed files"`) || strings.Contains(out, "grid-cols-[260px") {
		t.Errorf("an empty commit renders an outline or its column")
	}
}

func TestCommit_LargeFileRendersCollapsed(t *testing.T) {
	hunk := []service.DiffHunk{{Header: "@@ -1 +1 @@", Lines: []service.DiffLine{{Type: "add", NewNum: 1, Content: "x"}}}}
	out := commitPage(t, []service.FileDiff{
		{OldPath: "small.go", NewPath: "small.go", Added: 400, Hunks: hunk},
		{OldPath: "package-lock.json", NewPath: "package-lock.json", Added: 1180, Deleted: 24, Hunks: hunk},
	})
	small := tagAt(out, `<details id="diff-0"`)
	large := tagAt(out, `<details id="diff-1"`)
	if !strings.Contains(small, " open") {
		t.Errorf("a 400-line file must render open: %s", small)
	}
	if strings.Contains(large, " open") {
		t.Errorf("a 1,204-line file must render collapsed: %s", large)
	}
	if !strings.Contains(out, "Large diff · 1,204 lines") {
		t.Errorf("the collapsed file's header does not say why it is collapsed")
	}
	if strings.Contains(out, `max-sm:hidden">Large diff`) {
		t.Errorf("a phone must also say why the file is collapsed")
	}
	if !strings.Contains(out, `id="diff-collapse-all"`) {
		t.Errorf("no Collapse all control")
	}
}

func tagAt(out, prefix string) string {
	i := strings.Index(out, prefix)
	if i < 0 {
		return ""
	}
	return out[i : i+strings.Index(out[i:], ">")+1]
}

func TestCommit_SplitLayoutPairsLinesAndKeepsAddedFilesWhole(t *testing.T) {
	out := commitPage(t, []service.FileDiff{
		{OldPath: "m.go", NewPath: "m.go", Added: 1, Deleted: 1, Hunks: []service.DiffHunk{{Header: "@@ -1 +1 @@", Lines: []service.DiffLine{
			{Type: "del", Content: "old line", OldNum: 1},
			{Type: "add", Content: "new line", NewNum: 1},
		}}}},
		{OldPath: "n.go", NewPath: "n.go", IsNew: true, Added: 1, Hunks: []service.DiffHunk{{Header: "@@ -0,0 +1 @@", Lines: []service.DiffLine{
			{Type: "add", Content: "fresh", NewNum: 1},
		}}}},
	})
	for _, id := range []string{"diff-view-unified", "diff-view-split"} {
		if !strings.Contains(out, `id="`+id+`"`) {
			t.Errorf("toolbar lacks #%s", id)
		}
	}
	card := func(id string) string {
		i := strings.Index(out, `<details id="`+id+`"`)
		return out[i : i+strings.Index(out[i:], "</details>")]
	}
	split := func(c string) string { return c[strings.Index(c, `class="diff-split"`):] }
	modified := split(card("diff-0"))
	row := regexp.MustCompile(`(?s)<tr[^>]*>\s*<td[^>]*>\s*1\s*</td>\s*<td[^>]*>.*?old line.*?</td>\s*<td[^>]*>\s*1\s*</td>\s*<td[^>]*>.*?new line`)
	if !row.MatchString(modified) {
		t.Errorf("split view does not pair the deleted and added line on one row:\n%s", modified)
	}
	if added := split(card("diff-1")); strings.Contains(added, "table-fixed") {
		t.Errorf("an added file's split view must stay one column:\n%s", added)
	}
}

func TestCommit_ViewedTogglePerFile(t *testing.T) {
	out := commitPage(t, []service.FileDiff{
		{OldPath: "a.go", NewPath: "a.go", Added: 1},
		{OldPath: "b.bin", NewPath: "b.bin", IsBinary: true},
	})
	if got := strings.Count(out, `class="diff-viewed-box`); got != 2 {
		t.Errorf("got %d Viewed checkboxes, want one per file", got)
	}
	summary := regexp.MustCompile(`(?s)<summary.*?</summary>`).FindAllString(out, -1)
	for _, s := range summary {
		if strings.Contains(s, "<input") {
			t.Errorf("a control inside a summary isn't announced:\n%s", s)
		}
	}
	if got := strings.Count(out, "<label data-viewed hidden"); got != 2 {
		t.Errorf("got %d hidden-until-scripted Viewed controls, want one per file", got)
	}
	if !strings.Contains(out, `>0 / 2 viewed<`) {
		t.Errorf("toolbar lacks the viewed count")
	}
	if !strings.Contains(out, `data-commit="`+strings.Repeat("c", 40)+`"`) {
		t.Errorf("#diff-root does not carry the full SHA the viewed state is keyed by")
	}
}
