package components

import (
	"strings"
	"testing"
	"time"
)

func TestPullRowStatusOf_NamesTheFirstBlocker(t *testing.T) {
	for _, tc := range []struct {
		name string
		row  PullTableRowData
		want string
	}{
		{"draft wins over conflicts", PullTableRowData{State: "draft", Conflicts: true}, "Draft"},
		{"merged", PullTableRowData{State: "merged", ReviewState: "approved"}, "Merged"},
		{"closed", PullTableRowData{State: "closed"}, "Closed"},
		{"conflicts win over review", PullTableRowData{State: "open", Conflicts: true, ReviewState: "changes_requested"}, "Conflicts"},
		{"review wins over checks", PullTableRowData{State: "open", ReviewState: "changes_requested", CITotal: 1, CIStatus: "failure"}, "Changes requested"},
		{"failed checks win over approval", PullTableRowData{State: "open", ReviewState: "approved", CITotal: 1, CIStatus: "failure"}, "Checks failed"},
		{"approved, checks unfinished", PullTableRowData{State: "open", ReviewState: "approved", CITotal: 1, CIStatus: "pending"}, "Checks running"},
		{"approved, no checks", PullTableRowData{State: "open", ReviewState: "approved"}, "Approved"},
		{"unreviewed, checks unfinished", PullTableRowData{State: "open", CITotal: 1, CIStatus: "pending"}, "Awaiting review"},
	} {
		if got := PullRowStatusOf(tc.row).Label; got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPullTableRow_SaysEveryFact(t *testing.T) {
	d := PullTableRowData{
		OwnerName: "alice", RepoName: "app", Number: 7, Title: "Add dark mode", Author: "bob", State: "open",
		CIStatus: "failure", CIPassing: 8, CITotal: 12, CommentCount: 5, Unresolved: 2, Query: "dark",
		HeadBranch: "feat/dark", BaseBranch: "main", AtVerb: "opened", At: time.Now().Add(-48 * time.Hour),
		LabelChips: []LabelChipData{{Name: "bug", Color: "#d73a4a"}}, Reviewers: []string{"carol"},
	}
	out := render(t, PullTableRow(d))
	assertHas(t, out, `href="/alice/app/pulls/7"`, `>dark</mark>`, "#7", "bob", "bug", "Checks failed", "8/12", `title="8 of 12 checks passed"`,
		"2 unresolved", `title="feat/dark into main"`, ">Reviewer</span>", "carol", `5 <span class="sr-only">comments</span>`,
		`<span class="lg:sr-only">opened </span>`, "2 days ago")
	assertLacks(t, out, "alice/app #7", `name="ids"`)

	d.ShowRepo = true
	assertHas(t, render(t, PullTableRow(d)), "alice/app #7")

	assertLacks(t, render(t, PullTableRow(PullTableRowData{OwnerName: "o", RepoName: "r", State: "open"})), "data-row-marker", "comment</span>", "comments</span>", "Reviewer")
}

func TestPullTableRow_CheckboxIsOutsideTheLinkedArea(t *testing.T) {
	out := render(t, PullTableRow(PullTableRowData{OwnerName: "o", RepoName: "r", Number: 7, Title: "t", State: "open", SelectID: 40, Bulk: BulkRowState{LabelIDs: []int64{3}}}))
	assertHas(t, out, `value="40"`, `aria-label="Select pull request #7 t"`, `data-labels="3"`)
	if strings.Index(out, `name="ids"`) > strings.Index(out, `class="group relative`) {
		t.Errorf("the title link stretches over the element that holds the checkbox: %s", out)
	}
}

func TestPullTableHead_HeadingsWithAndWithoutTheBulkBar(t *testing.T) {
	reader := render(t, PullTableHead("Merged", nil))
	assertHas(t, reader, "Status", "Reviewers", ">Merged<")
	assertLacks(t, reader, "checkbox", "Select to triage")

	writer := render(t, PullTableHead("Merged", &BulkSelectData{Noun: "pull requests"}))
	assertHas(t, writer, "Status", "Reviewers", ">Merged<", `aria-label="Select all pull requests on this page"`, "Select to triage pull requests in bulk")
}

func TestIssueTableRow_SaysEveryFact(t *testing.T) {
	due := time.Now().Add(-72 * time.Hour)
	d := IssueTableRowData{
		Repo: "alice/app", Number: 7, Title: "Crash on load", Author: "bob", State: "open", Private: true, Query: "crash",
		Labels: []LabelChipData{{Name: "bug", Color: "#d73a4a"}}, Priority: "P1", Milestone: "v1", MilestoneDue: &due,
		Comments: 1, AtVerb: "Opened", At: time.Now().Add(-48 * time.Hour),
	}
	out := render(t, IssueTableRow(d))
	assertHas(t, out, `href="/alice/app/issues/7"`, `>Crash</mark>`, "#7", "bob", "bug", `aria-label="Private"`, "Priority ", "P1",
		"Milestone ", `title="v1, overdue"`, `1 <span class="sr-only">comment</span>`, `<span class="sr-only">Opened </span>`, "2 days ago")
	assertLacks(t, out, "alice/app #7", "opened by", "Completed", `name="ids"`)

	d.ShowRepo = true
	assertHas(t, render(t, IssueTableRow(d)), "alice/app #7", "opened by bob")

	assertLacks(t, render(t, IssueTableRow(IssueTableRowData{Repo: "o/r", State: "open"})), "Priority", "Milestone", "comment")
}

func TestIssueTableRow_ClosedSaysWhy(t *testing.T) {
	assertHas(t, render(t, IssueTableRow(IssueTableRowData{Repo: "o/r", State: "closed", CloseReason: "not_planned"})), "<span>Not planned</span>")
	assertHas(t, render(t, IssueTableRow(IssueTableRowData{Repo: "o/r", State: "closed"})), "<span>Completed</span>")
}
