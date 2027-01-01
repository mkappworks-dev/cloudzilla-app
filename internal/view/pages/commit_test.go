package pages_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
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

func TestCommit_PanelLinksEachDiffAnchor(t *testing.T) {
	out := commitPage(t, []service.FileDiff{
		{OldPath: "a.go", NewPath: "a.go", Added: 1},
		{OldPath: "old/b.go", NewPath: "new/b.go", Added: 2},
	})

	panel := strings.Index(out, `aria-label="Changed files"`)
	first := strings.Index(out, `<section id="diff-0"`)
	if panel < 0 || first < 0 || !strings.Contains(out, `<section id="diff-1"`) {
		t.Fatalf("want the file panel and cards diff-0 and diff-1:\n%s", out)
	}
	if panel > first {
		t.Errorf("the panel must come before the diffs, for keyboard order")
	}
	for _, want := range []string{`href="#diff-0"`, `href="#diff-1"`, `title="old/b.go → new/b.go"`} {
		if !strings.Contains(out[panel:first], want) {
			t.Errorf("panel lacks %s", want)
		}
	}
	if !strings.Contains(out[first:], `<bdi>old/b.go → new/b.go</bdi>`) {
		t.Errorf("a renamed file's card doesn't name both paths")
	}
}

func TestCommit_LeavesOutWhatOnlyAPullRequestHas(t *testing.T) {
	out := commitPage(t, []service.FileDiff{{OldPath: "a.go", NewPath: "a.go", Added: 1, Hunks: []service.DiffHunk{{Header: "@@ -0,0 +1 @@", Lines: []service.DiffLine{{Type: "add", NewNum: 1, Content: "x"}}}}}})
	for _, no := range []string{"line-comment-button", "outline-comments", "diff-comments-toggle", "diff-viewed-put", "pull-files.js", "data-lines", "/pulls/"} {
		if strings.Contains(out, no) {
			t.Errorf("a commit page has %s", no)
		}
	}
}

func TestCommit_EmptyCommitHasNoDiff(t *testing.T) {
	out := commitPage(t, nil)
	if strings.Contains(out, `id="diff-root"`) || !strings.Contains(out, "This commit changes no files.") {
		t.Errorf("an empty commit should say so and draw no diff")
	}
}

func TestCommit_LargeFileRendersCollapsedAndSaysWhy(t *testing.T) {
	hunk := []service.DiffHunk{{Header: "@@ -1 +1 @@", Lines: []service.DiffLine{{Type: "add", NewNum: 1, Content: "x"}}}}
	out := commitPage(t, []service.FileDiff{
		{OldPath: "small.go", NewPath: "small.go", Added: 400, Hunks: hunk},
		{OldPath: "package-lock.json", NewPath: "package-lock.json", Added: 1180, Deleted: 24, Hunks: hunk},
	})
	small, large := card(t, out, 0), card(t, out, 1)
	if !strings.Contains(small, `aria-expanded="true"`) || strings.Contains(small, "Large diff") {
		t.Errorf("a 400-line file must render open:\n%s", small)
	}
	if !strings.Contains(large, `aria-expanded="false"`) || !strings.Contains(large, `class="diff-file-body hidden"`) || !strings.Contains(large, "Large diff<span") || !strings.Contains(large, "1,204 lines") {
		t.Errorf("a 1,204-line file must render collapsed and say why:\n%s", large)
	}
	if !strings.Contains(out, `<noscript><style>.diff-file-body { display: block !important; }</style></noscript>`) {
		t.Errorf("without JavaScript a collapsed file can't be opened")
	}
}

func card(t *testing.T, out string, i int) string {
	t.Helper()
	at := strings.Index(out, `<section id="diff-`+strconv.Itoa(i)+`"`)
	if at < 0 {
		t.Fatalf("no card %d:\n%s", i, out)
	}
	return out[at : at+strings.Index(out[at:], "</section>")]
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
	modified := card(t, out, 0)
	modified = modified[strings.Index(modified, `class="diff-split"`):]
	row := regexp.MustCompile(`(?s)<tr[^>]*>\s*<td[^>]*>\s*1\s*</td>\s*<td[^>]*>.*?old line.*?</td>\s*<td[^>]*>\s*1\s*</td>\s*<td[^>]*>.*?new line`)
	if !row.MatchString(modified) {
		t.Errorf("split view does not pair the deleted and added line on one row:\n%s", modified)
	}
	if added := card(t, out, 1); strings.Contains(added, "table-fixed") {
		t.Errorf("an added file must stay one column:\n%s", added)
	}
}

func TestCommit_ViewedMarksStayInTheBrowser(t *testing.T) {
	out := commitPage(t, []service.FileDiff{
		{OldPath: "a.go", NewPath: "b.go", Added: 1},
		{OldPath: "b.bin", NewPath: "b.bin", IsBinary: true},
	})
	if got := strings.Count(out, `class="diff-viewed-box`); got != 2 {
		t.Errorf("got %d Viewed checkboxes, want one per file", got)
	}
	if !strings.Contains(out, `>0 of 2 viewed<`) {
		t.Errorf("no viewed count")
	}
	// Together these are the key and the entry of ticks stored by earlier versions.
	if !strings.Contains(out, `data-marks="commit" data-marks-name="`+strings.Repeat("c", 40)+`"`) || !strings.Contains(out, `data-mark="a.go → b.go"`) {
		t.Errorf("the page doesn't name what the browser stores the marks under")
	}
}

func TestCommit_ChecksAreAButtonInTheDetails(t *testing.T) {
	render := func(statuses ...model.CommitStatus) string {
		sha := strings.Repeat("c", 40)
		return renderPage(t, pages.Commit(view.CommitData{Owner: "o", RepoName: "r", Statuses: statuses, Commit: &service.CommitDetail{Hash: sha[:7], FullHash: sha, Message: "m"}}))
	}
	out := render(model.CommitStatus{Context: "ci/build", State: model.CommitStatusSuccess}, model.CommitStatus{Context: "ci/lint", State: model.CommitStatusError, TargetURL: "https://ci.example.com/2"})
	at := strings.Index(out, `id="commit-checks"`)
	if at < 0 {
		t.Fatalf("no checks button:\n%s", out)
	}
	menu := out[at : at+strings.Index(out[at:], "</details>")]
	for _, want := range []string{"1 of 2 checks failed", "ci/build", "ci/lint", `href="https://ci.example.com/2"`} {
		if !strings.Contains(menu, want) {
			t.Errorf("checks menu lacks %q:\n%s", want, menu)
		}
	}
	if strings.Contains(render(), "commit-checks") {
		t.Error("a commit without checks has a checks button")
	}
}
