package pages_test

import (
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
