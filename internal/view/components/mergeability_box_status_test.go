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
		CanSquash: true, CanUpdateBranch: true, PatchURL: "/api/repos/o/r/pulls/1",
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

func TestMergeabilityBox_DraftWithConflictsDoesNotOfferAGreenReadyButton(t *testing.T) {
	d := MergeabilityBoxData{CanWrite: true, Draft: true, HasConflicts: true, PatchURL: "/p"}
	out := renderBox(t, d)
	if !strings.Contains(out, "Ready for review") || strings.Contains(out, "bg-success-fill text-success-fill-foreground") {
		t.Errorf("a draft with conflicts keeps a neutral Ready for review: %s", out)
	}
	d.HasConflicts = false
	if out := renderBox(t, d); !strings.Contains(out, "bg-success-fill text-success-fill-foreground") {
		t.Errorf("a clean draft keeps the primary Ready for review")
	}
}
