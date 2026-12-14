package components

import (
	"strings"
	"testing"
)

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
	if strings.Contains(row, "text-success") || !strings.Contains(row, "text-warning") {
		t.Errorf("a branch 7 behind should show the warning icon: %s", row)
	}
}

func TestMergeabilityBox_UnresolvedThreadsNoteUnlessARuleBlocks(t *testing.T) {
	d := MergeabilityBoxData{Mergeable: true, Ahead: 1, UnresolvedThreads: 2}
	out := renderBox(t, d)
	if !strings.Contains(out, `data-merge-note="unresolved-threads"`) || !strings.Contains(out, "2 unresolved threads") {
		t.Errorf("expected the unresolved threads note: %s", out)
	}
	if !strings.Contains(out, mergeTitle(mergeStateOf(d))) {
		t.Errorf("the note must not change the merge state: %s", out)
	}

	d.RuleBlocks = []RuleBlock{{BlockerResolvedThreads, "2 unresolved conversations"}}
	out = renderBox(t, d)
	if strings.Contains(out, "data-merge-note") || !strings.Contains(out, "2 unresolved conversations") {
		t.Errorf("a blocking rule row replaces the note: %s", out)
	}

	d.RuleBlocks, d.UnresolvedThreads = nil, 0
	if strings.Contains(renderBox(t, d), "data-merge-note") {
		t.Errorf("no threads, no note")
	}
}
