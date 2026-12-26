package components

import (
	"strings"
	"testing"
)

func TestMergeabilityBox_PushRulesBlockOffersNoMerge(t *testing.T) {
	d := MergeabilityBoxData{
		Mergeable: true, Ahead: 1, CanWrite: true, CanSquash: true, CanFastForward: true, PatchURL: "/p",
		RuleBlocks: []RuleBlock{{Kind: BlockerPushRules, Label: `protected path: ci.yml, changed in 3f9a2c1, matches "ci.yml"`}},
	}
	out := renderBox(t, d)
	for _, want := range []string{">Blocked by push rules<", "protected path: ci.yml", "disabled"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in %s", want, out)
		}
	}
	if strings.Contains(out, "merge_strategy") || strings.Contains(out, "Enable auto-merge") {
		t.Error("a merge the push rules refuse is offered")
	}
	if got := MergeBlockers(d, "/o/r/pulls/1"); len(got) != 1 || got[0].Label != "Refused by push rules" {
		t.Errorf("blockers = %+v", got)
	}
}

func behindRow(out string) string {
	i := strings.Index(out, "behind the base branch")
	return out[strings.LastIndex(out[:i], "<li"):i]
}

func TestMergeabilityBox_BehindRowIsAPassOnlyWhenNotBehind(t *testing.T) {
	d := MergeabilityBoxData{Mergeable: true, Ahead: 3, Behind: 0}
	if row := behindRow(renderBox(t, d)); !strings.Contains(row, "text-success") {
		t.Errorf("an up-to-date branch should show the check: %s", row)
	}
	d.Behind = 7
	row := behindRow(renderBox(t, d))
	if strings.Contains(row, "text-success") || strings.Contains(row, "text-warning") || !strings.Contains(row, "text-muted-foreground") {
		t.Errorf("a branch 7 behind should show the muted note icon: %s", row)
	}
	if !strings.Contains(renderBox(t, d), "7 behind the base branch · Updating the branch is optional") {
		t.Errorf("a behind row should say it doesn't block")
	}
	d.Behind = 0
	if strings.Contains(renderBox(t, d), "is optional") {
		t.Errorf("an up-to-date branch has nothing to note")
	}
}

func rowContaining(out, text string) string {
	i := strings.LastIndex(out, text)
	if i < 0 {
		return ""
	}
	return out[max(strings.LastIndex(out[:i], "<li"), 0):i]
}

func TestMergeabilityBox_UnresolvedThreadsLinksToTheFirstThread(t *testing.T) {
	d := MergeabilityBoxData{Mergeable: true, Ahead: 1, UnresolvedThreads: 2, FilesURL: "/o/r/pulls/3/files", FirstUnresolvedThreadID: 42}
	out := renderBox(t, d)
	if !strings.Contains(out, `href="/o/r/pulls/3/files#thread-42"`) || !strings.Contains(out, "Resolving them is optional") {
		t.Errorf("the note should link to the thread and say it doesn't block: %s", out)
	}
	d.FirstUnresolvedThreadID = 0
	if !strings.Contains(renderBox(t, d), `href="/o/r/pulls/3/files"`) {
		t.Errorf("without a thread id the note links to the Files tab")
	}
}

func TestMergeabilityBox_BlockingRowsAreRedAndNotesAreNot(t *testing.T) {
	conflicts := renderBox(t, MergeabilityBoxData{HasConflicts: true, Ahead: 1, Behind: 2})
	if row := rowContaining(conflicts, "This branch has conflicts"); !strings.Contains(row, "text-destructive") || strings.Contains(row, "text-warning") {
		t.Errorf("the conflict row should use the destructive icon: %s", row)
	}
	if row := behindRow(conflicts); strings.Contains(row, "text-destructive") {
		t.Errorf("the behind row stays a note beside a conflict: %s", row)
	}
	ruled := renderBox(t, MergeabilityBoxData{Mergeable: true, Ahead: 1, RuleBlocks: []RuleBlock{{Kind: BlockerSignedCommits, Label: "Commit 3f9a2c1 is not verified"}}})
	if row := rowContaining(ruled, "Commit 3f9a2c1"); !strings.Contains(row, "text-destructive") {
		t.Errorf("a failing rule should use the destructive icon: %s", ruled)
	}
}

func TestMergeabilityBox_UnresolvedThreadsNoteUnlessARuleBlocks(t *testing.T) {
	d := MergeabilityBoxData{Mergeable: true, Ahead: 1, UnresolvedThreads: 2}
	out := renderBox(t, d)
	if !strings.Contains(out, `data-merge-note="unresolved-threads"`) || !strings.Contains(out, "2 unresolved threads") {
		t.Errorf("expected the unresolved threads note: %s", out)
	}
	if !strings.Contains(out, mergeTitle(d, mergeStateOf(d))) {
		t.Errorf("the note must not change the merge state: %s", out)
	}

	d.RuleBlocks = []RuleBlock{{Kind: BlockerResolvedThreads, Label: "2 unresolved conversations"}}
	out = renderBox(t, d)
	if strings.Contains(out, "data-merge-note") || !strings.Contains(out, "2 unresolved conversations") {
		t.Errorf("a blocking rule row replaces the note: %s", out)
	}

	d.RuleBlocks, d.UnresolvedThreads = nil, 0
	if strings.Contains(renderBox(t, d), "data-merge-note") {
		t.Errorf("no threads, no note")
	}
}

func TestMergeabilityBox_ClosePullRequestIsNotRed(t *testing.T) {
	out := renderBox(t, MergeabilityBoxData{CanWrite: true, Mergeable: true, Ahead: 1, PatchURL: "/p"})
	i := strings.Index(out, ">Close pull request</button>")
	if i < 0 {
		t.Fatalf("no Close pull request button")
	}
	if tag := out[strings.LastIndex(out[:i], "<button"):i]; strings.Contains(tag, "destructive") {
		t.Errorf("closing is reversible, so the trigger isn't red: %s", tag)
	}
}
