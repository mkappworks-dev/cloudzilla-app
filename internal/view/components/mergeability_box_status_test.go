package components

import (
	"strings"
	"testing"
)

func TestMergeabilityBox_StatesTheNoConflictsFactOnce(t *testing.T) {
	out := renderBox(t, MergeabilityBoxData{CanWrite: true, Mergeable: true, Ahead: 1, BaseBranch: "main", CanSquash: true})
	if got := strings.Count(out, "no conflicts"); got != 1 {
		t.Errorf("no-conflicts stated %d times, want 1: %s", got, out)
	}
}

func TestMergeabilityBox_UpdateBranchSitsInTheBehindRowAndSaysWhatItDoes(t *testing.T) {
	d := MergeabilityBoxData{
		CanWrite: true, Mergeable: true, Ahead: 1, Behind: 2, BaseBranch: "main", HeadBranch: "feat",
		CanSquash: true, CanUpdateBranch: true, PatchURL: "/api/v1/repos/o/r/pulls/1",
	}
	out := renderBox(t, d)
	row := out[strings.Index(out, `data-merge-note="behind"`):]
	row = row[:strings.Index(row, "</li>")]
	for _, want := range []string{"Update branch", "merges", "main", "feat"} {
		if !strings.Contains(row, want) {
			t.Errorf("behind row lacks %q: %s", want, row)
		}
	}
	if strings.Count(out, ">Update branch<") != 1 || strings.Contains(out[strings.Index(out, "<footer"):], "Update branch") {
		t.Errorf("Update branch must appear once, in the row and not the footer")
	}
}

func TestMergeabilityBox_NoChecksConfiguredIsNamed(t *testing.T) {
	if out := renderBox(t, MergeabilityBoxData{Mergeable: true, Ahead: 1, NoChecks: true}); !strings.Contains(out, "No checks configured") {
		t.Errorf("a green box with no checks must say so: %s", out)
	}
	if out := renderBox(t, MergeabilityBoxData{Mergeable: true, Ahead: 1}); strings.Contains(out, "No checks configured") {
		t.Errorf("no note expected when checks exist")
	}
}

func TestMergeabilityBox_DraftWithConflictsOutlinesTheReadyButton(t *testing.T) {
	d := MergeabilityBoxData{CanWrite: true, Draft: true, HasConflicts: true, PatchURL: "/p"}
	out := renderBox(t, d)
	if !strings.Contains(out, "Ready for review") || strings.Contains(out, buttonVariantClass(ButtonDefault)) {
		t.Errorf("a draft with conflicts keeps a neutral Ready for review: %s", out)
	}
	d.HasConflicts = false
	if out := renderBox(t, d); !strings.Contains(out, buttonVariantClass(ButtonDefault)) {
		t.Errorf("a clean draft keeps the solid Ready for review")
	}
}

func TestMergeabilityBox_ConflictNeverCallsTheUpdateOptional(t *testing.T) {
	for _, draft := range []bool{false, true} {
		out := renderBox(t, MergeabilityBoxData{CanWrite: true, Draft: draft, HasConflicts: true, Ahead: 1, Behind: 2})
		if strings.Contains(out, "Updating the branch is optional") || !strings.Contains(out, "Resolving the conflicts also updates the branch") {
			t.Errorf("draft=%v: the behind row must point at the conflict: %s", draft, out)
		}
	}
	if out := renderBox(t, MergeabilityBoxData{Mergeable: true, Ahead: 1, Behind: 2}); !strings.Contains(out, "Updating the branch is optional") {
		t.Errorf("without a conflict the update stays optional")
	}
}

func TestMergeabilityBox_ChecksThatAreNotRequiredGetARow(t *testing.T) {
	for _, tc := range []struct {
		tally    CheckTally
		required int
		want     string
	}{
		{CheckTally{Total: 1, Passed: 1}, 0, "1 check passed"},
		{CheckTally{Total: 2, Passed: 2}, 0, "All 2 checks passed"},
		{CheckTally{Total: 3, Passed: 1, Failed: 1}, 0, "1 of 3 checks failed"},
		{CheckTally{Total: 3, Passed: 1}, 2, "2 of 3 other checks still running"},
	} {
		out := renderBox(t, MergeabilityBoxData{Mergeable: true, Ahead: 1, OtherChecks: tc.tally, RequiredChecks: tc.required, ChecksURL: "/o/r/pulls/1/checks"})
		if !strings.Contains(out, tc.want+"</a> · Not required to merge") || !strings.Contains(out, `href="/o/r/pulls/1/checks"`) {
			t.Errorf("%+v: want %q linked to the Checks tab: %s", tc.tally, tc.want, out)
		}
	}
	if out := renderBox(t, MergeabilityBoxData{Mergeable: true, Ahead: 1}); strings.Contains(out, "other-checks") {
		t.Errorf("no row expected when only required checks ran")
	}
}

func TestMergeabilityBox_ReadyForReviewReloadsAfterTheRequest(t *testing.T) {
	out := renderBox(t, MergeabilityBoxData{CanWrite: true, Draft: true, PatchURL: "/p"})
	if !strings.Contains(out, "Marked ready for review") {
		t.Errorf("the after:request handler was dropped: %s", out)
	}
}
