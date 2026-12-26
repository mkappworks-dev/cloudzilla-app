package components

import (
	"strings"
	"testing"
)

func boxPart(t *testing.T, out, tag string) string {
	t.Helper()
	i, j := strings.Index(out, "<"+tag), strings.Index(out, "</"+tag+">")
	if i < 0 || j < i {
		t.Fatalf("no <%s> in %s", tag, out)
	}
	return out[i:j]
}

func TestMergeabilityBox_HeaderNamesEverythingStillNeeded(t *testing.T) {
	codeOwner := RuleBlock{Kind: BlockerCodeOwners, Label: "Needs code owner approval: @ada"}
	signed := RuleBlock{Kind: BlockerSignedCommits, Label: "Commit abc1234 is not verified"}
	for _, tc := range []struct {
		name string
		set  func(*MergeabilityBoxData)
		want string
	}{
		{"approval", func(d *MergeabilityBoxData) { d.RequiredReviews, d.ApprovedReviews = 2, 1 }, "It can merge after 1 more approval."},
		{"checks", func(d *MergeabilityBoxData) { d.RequiredChecks, d.PassingChecks = 6, 4 }, "It can merge after 2 more passing checks."},
		{"all three", func(d *MergeabilityBoxData) {
			d.RequiredReviews, d.RequiredChecks, d.RuleBlocks = 2, 1, []RuleBlock{codeOwner}
		}, "It can merge after 2 more approvals, 1 more passing check and 1 more branch requirement."},
		{"a member below", func(d *MergeabilityBoxData) {
			d.RequiredReviews, d.Stack.BlockedBelow = 1, 340
		}, "It can merge after 1 more approval, once #340 is ready."},
		{"one rule", func(d *MergeabilityBoxData) { d.RuleBlocks = []RuleBlock{signed} }, "The branch protection rule on main has 1 requirement left to meet."},
		{"two rules", func(d *MergeabilityBoxData) { d.RuleBlocks = []RuleBlock{signed, codeOwner} }, "The branch protection rule on main has 2 requirements left to meet."},
		{"failing", func(d *MergeabilityBoxData) { d.RequiredChecks, d.FailingChecks = 2, 1 }, "Merging is blocked until every required check passes."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := writerBox()
			d.BaseBranch = "main"
			tc.set(&d)
			if got := boxPart(t, renderBox(t, d), "header"); !strings.Contains(got, ">"+tc.want+"<") {
				t.Errorf("want %q in %s", tc.want, got)
			}
		})
	}
}

func armedBox() MergeabilityBoxData {
	d := writerBox()
	d.AutoMergeEnabled, d.AutoMergeStrategy, d.AutoMergeByName = true, "squash", "ada"
	return d
}

func TestMergeabilityBox_ArmedSaysWhatItWaitsFor(t *testing.T) {
	const how = ">Auto-merge is on: squash and merge, turned on by ada.<"
	d := armedBox()
	d.RequiredReviews, d.ApprovedReviews = 2, 1
	for _, canWrite := range []bool{true, false} {
		d.CanWrite = canWrite
		header := boxPart(t, renderBox(t, d), "header")
		if !strings.Contains(header, ">Will merge after 1 more approval<") || !strings.Contains(header, how) || strings.Contains(header, "warning") {
			t.Errorf("write=%v: want a neutral waiting header: %s", canWrite, header)
		}
	}

	d = armedBox()
	d.Stack.BlockedBelow = 340
	if header := boxPart(t, renderBox(t, d), "header"); !strings.Contains(header, ">Will merge once #340 is ready<") {
		t.Errorf("want the member below named: %s", header)
	}

	d = armedBox()
	d.RuleBlocks = []RuleBlock{{Kind: BlockerMergeList, Label: "You're not on this branch's merge list"}}
	if header := boxPart(t, renderBox(t, d), "header"); !strings.Contains(header, ">Will merge automatically<") {
		t.Errorf("the viewer's own merge list entry is not what auto-merge waits for: %s", header)
	}
}

func TestMergeabilityBox_ArmedButStuckKeepsTheProblemInTheHeader(t *testing.T) {
	for want, set := range map[string]func(*MergeabilityBoxData){
		"Merge conflicts":   func(d *MergeabilityBoxData) { d.HasConflicts, d.Mergeable = true, false },
		"Changes requested": func(d *MergeabilityBoxData) { d.ChangesRequested = true },
		"Checks failing":    func(d *MergeabilityBoxData) { d.RequiredChecks, d.FailingChecks = 1, 1 },
		"Needs restack":     func(d *MergeabilityBoxData) { d.NeedsRestack = true },
		"Blocked by push rules": func(d *MergeabilityBoxData) {
			d.RuleBlocks = []RuleBlock{{Kind: BlockerPushRules, Label: "file too large: a.bin"}}
		},
	} {
		d := armedBox()
		set(&d)
		out := renderBox(t, d)
		if header := boxPart(t, out, "header"); !strings.Contains(header, ">"+want+"<") || strings.Contains(header, "Auto-merge") {
			t.Errorf("want %q in the header: %s", want, header)
		}
		if footer := boxPart(t, out, "footer"); !strings.Contains(footer, "Auto-merge is on") || !strings.Contains(footer, "Disable auto-merge") {
			t.Errorf("%s: the footer says auto-merge is on: %s", want, footer)
		}
	}
}

func TestMergeabilityBox_OnlyMergingIsGreen(t *testing.T) {
	for _, one := range []bool{true, false} {
		d := writerBox()
		if one {
			d.CanFastForward, d.CanThreeWayMerge = false, false
		}
		if footer := boxPart(t, renderBox(t, d), "footer"); !strings.Contains(footer, "bg-success-fill") {
			t.Errorf("one method=%v: merging is green: %s", one, footer)
		}
		d.RequiredReviews = 1
		footer := boxPart(t, renderBox(t, d), "footer")
		if !strings.Contains(footer, "Enable auto-merge") || strings.Contains(footer, "bg-success-fill") {
			t.Errorf("one method=%v: enabling auto-merge is not green: %s", one, footer)
		}
	}
}

func TestMergeabilityBox_ReaderIsToldAutoMergeIsOnUnderAProblem(t *testing.T) {
	d := armedBox()
	d.CanWrite, d.HasConflicts, d.Mergeable = false, true, false
	if footer := boxPart(t, renderBox(t, d), "footer"); !strings.Contains(footer, "Auto-merge is on") || strings.Contains(footer, "Disable") {
		t.Errorf("want the state without the action: %s", footer)
	}
}

func TestMergeabilityBox_ArmedWithAStrategyThatNoLongerFitsPromisesNothing(t *testing.T) {
	d := armedBox()
	d.AutoMergeStrategy, d.CanFastForward, d.Behind = "ff", false, 1
	if header := boxPart(t, renderBox(t, d), "header"); strings.Contains(header, "Will merge") {
		t.Errorf("a fast-forward can't land on a base that moved: %s", header)
	}
}

func TestMergeabilityBox_RuleHeaderNamesTheMemberBelowToo(t *testing.T) {
	d := writerBox()
	d.BaseBranch, d.Stack.BlockedBelow = "main", 340
	d.RuleBlocks = []RuleBlock{{Kind: BlockerCodeOwners, Label: "Needs code owner approval: @ada"}}
	want := "The branch protection rule on main has 1 requirement left to meet, and #340 isn&#39;t ready."
	if header := boxPart(t, renderBox(t, d), "header"); !strings.Contains(header, want) {
		t.Errorf("want %q in %s", want, header)
	}
}
