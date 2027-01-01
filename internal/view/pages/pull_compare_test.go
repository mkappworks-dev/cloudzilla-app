package pages

import (
	"regexp"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestPullCompareFragment_HiddenLinesExpandThroughTheHeadsRepository(t *testing.T) {
	f := expandableFile()
	f.NewCommit = strings.Repeat("c", 40)
	data := &view.PullCompareData{
		Owner: "acme", RepoName: "widgets", Base: "main", HeadLabel: "daisy/widgets:feature", HeadOwner: "daisy", HeadRepoName: "widgets",
		Comparison: &service.Comparison{
			TotalCommits: 1,
			Diff:         &service.PRDiffResult{Files: []service.FileDiff{f}},
		},
	}

	out := renderHTML(t, PullCompareFragment(data))

	if got := len(expanders(t, out)); got != 3 {
		t.Errorf("got %d expander rows, want 3:\n%s", got, out)
	}
	if strings.Count(out, `hx-get="/fragments/`) != strings.Count(out, `hx-get="/fragments/daisy/widgets/commit/`+f.NewCommit+`/expand?`) {
		t.Errorf("an expander doesn't read the head's repository at the head commit:\n%s", out)
	}
	if strings.Contains(out, `id="diff-root"`) {
		t.Error("the preview draws the toolbar and the file panel")
	}
}

func TestPullCompareFragment_EachBlockedStateSaysItOnceAndKeepsTheButtonsShort(t *testing.T) {
	base := view.PullCompareData{Owner: "acme", RepoName: "widgets", Base: "main", HeadLabel: "feature"}
	failed, missing, empty := base, base, base
	failed.ListFailed = true
	missing.Missing = "gone"
	empty.Comparison = &service.Comparison{TotalCommits: 0}

	missingBase := missing
	missingBase.MissingBase = true

	for name, c := range map[string]struct {
		data   view.PullCompareData
		reason string
	}{
		"list failed":  {failed, "Retry loading the branches"},
		"missing head": {missing, "Choose another head branch"},
		"missing base": {missingBase, "Choose another base branch"},
		"no commits":   {empty, "Choose a head branch with new commits"},
	} {
		d := c.data
		out := renderHTML(t, PullCompareFragment(&d))
		if strings.Contains(out, "Comparing ") {
			t.Errorf("%s: the comparing line repeats a state the summary already explains:\n%s", name, out)
		}
		if got := pullCompareReason(&d); got != c.reason {
			t.Errorf("%s: button reason = %q, want %q", name, got, c.reason)
		}
	}

	out := renderHTML(t, PullCompareFragment(&failed))
	for _, want := range []string{"The branches couldn&#39;t be loaded.", ">Retry<", `hx-get="/acme/widgets/pulls/new/compare"`, `hx-include="#base_branch, #head_branch, #head_repo"`} {
		if !strings.Contains(out, want) {
			t.Errorf("listing failure misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(renderHTML(t, PullCompareFragment(&missing)), ">Retry<") {
		t.Error("a missing branch can't be fixed by retrying")
	}
}

func TestPullNew_EmptyRepositoryLinksToPushInstructions(t *testing.T) {
	out := renderHTML(t, PullNew(view.PullNewData{Owner: "acme", RepoName: "widgets"}))
	if !strings.Contains(out, `href="/acme/widgets"`) || !strings.Contains(out, "See push instructions") {
		t.Errorf("the empty-repository card needs a way forward:\n%s", out)
	}
}

func TestPullNew_RejectedSubmitIsNotRepeatedByTheSummary(t *testing.T) {
	data := view.PullNewData{Error: "Pick a base and head branch that exist.", Preview: &view.PullCompareData{Missing: "gone"}}
	if !pullNewErrorShown(data) {
		t.Error("with no branches the form and its summary aren't drawn, so the alert is the only message")
	}
	data.Branches = []service.BranchInfo{{Name: "main"}}
	if pullNewErrorShown(data) {
		t.Error("the summary already names the missing branch")
	}
	data.Preview = &view.PullCompareData{Comparison: &service.Comparison{TotalCommits: 1}}
	if !pullNewErrorShown(data) {
		t.Error("an error the summary doesn't cover must show")
	}
}

func TestPullCompareFragment_MissingBranchSitsUnderItsPicker(t *testing.T) {
	data := &view.PullCompareData{Owner: "acme", RepoName: "widgets", Base: "gone", HeadLabel: "feature", Missing: "gone", MissingBase: true}
	out := renderHTML(t, PullCompareFragment(data))
	summary := out[:strings.Index(out, `id="compare-changes"`)]
	if strings.Contains(summary, "There's no branch") {
		t.Errorf("the summary repeats the missing base:\n%s", summary)
	}
	if !strings.Contains(out, `<p id="base_branch-error" class="text-[12px] text-destructive" hx-swap-oob="true">There's no branch <span class="font-mono">gone</span>`) {
		t.Errorf("the missing base is not under the Base picker:\n%s", out)
	}
	if !strings.Contains(out, `<p id="head_branch-error" class="text-[12px] text-destructive" hidden hx-swap-oob="true"></p>`) {
		t.Errorf("the head picker's error is not cleared:\n%s", out)
	}
	if init := pullCompareInit(data); !strings.Contains(init, `id === "base_branch"`) || !strings.Contains(init, `getElementById("base_branch")?.focus()`) {
		t.Errorf("init does not mark and focus the base picker: %s", init)
	}
}

func TestPullNew_MissingBaseMarksTheBasePickerInvalid(t *testing.T) {
	branches := []service.BranchInfo{{Name: "main"}, {Name: "feature"}}
	out := renderHTML(t, PullNew(view.PullNewData{
		Owner: "acme", RepoName: "widgets", Base: "gone", Head: "feature", Branches: branches,
		Preview: &view.PullCompareData{Base: "gone", Missing: "gone", MissingBase: true},
	}))
	base := selectTag(t, out, "base_branch")
	if !strings.Contains(base, `aria-invalid="true"`) || !strings.Contains(base, `aria-describedby="base_branch-error"`) {
		t.Errorf("Base select is not marked invalid: %s", base)
	}
	head := selectTag(t, out, "head_branch")
	if strings.Contains(head, `aria-invalid="`) {
		t.Errorf("Head select is marked invalid for a missing base: %s", head)
	}
}

func selectTag(t *testing.T, out, id string) string {
	t.Helper()
	tag := regexp.MustCompile(`<select[^>]*id="` + id + `"[^>]*>`).FindString(out)
	if tag == "" {
		t.Fatalf("no select %s", id)
	}
	return tag
}
