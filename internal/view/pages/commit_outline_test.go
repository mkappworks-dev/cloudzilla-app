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
	first := strings.Index(out, `<article id="diff-0"`)
	if nav < 0 || first < 0 || !strings.Contains(out, `<article id="diff-1"`) {
		t.Fatalf("want the outline and articles diff-0 and diff-1:\n%s", out)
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
