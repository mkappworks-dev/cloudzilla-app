package components

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func renderMergeBox(t *testing.T, d MergeabilityBoxData) string {
	t.Helper()
	var buf bytes.Buffer
	if err := MergeabilityBox(d).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	return buf.String()
}

func conflictedBoxData() MergeabilityBoxData {
	return MergeabilityBoxData{
		CanWrite: true, PatchURL: "/api/repos/o/r/pulls/7", HasConflicts: true,
		BaseBranch: "main", HeadBranch: "feature", ConflictPaths: []string{"a.txt"},
	}
}

func TestMergeabilityBox_OffersResolveConflictsAboveTheCommandSteps(t *testing.T) {
	d := conflictedBoxData()
	d.CanResolveConflicts, d.ResolveURL = true, "/o/r/pulls/7/resolve-conflicts"
	out := renderMergeBox(t, d)
	for _, want := range []string{`href="/o/r/pulls/7/resolve-conflicts"`, "Resolve conflicts", "git merge origin/main"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Index(out, "Resolve conflicts") > strings.Index(out, "git merge origin/main") {
		t.Errorf("the button comes after the command steps")
	}
}

func TestMergeabilityBox_WithoutTheButtonItStillShowsTheSteps(t *testing.T) {
	d := conflictedBoxData()
	d.ResolveNote = "The head branch is in a fork, which Cloudzilla never writes to, so the conflicts can't be resolved here."
	out := renderMergeBox(t, d)
	if strings.Contains(out, "resolve-conflicts") {
		t.Errorf("a link to the resolver is rendered with CanResolveConflicts unset")
	}
	for _, want := range []string{"Cloudzilla never writes to", "git merge origin/main"} {
		if !strings.Contains(strings.ReplaceAll(out, "&#39;", "'"), want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestMergeabilityBox_DraftWithConflictsOffersTheButtonToo(t *testing.T) {
	d := conflictedBoxData()
	d.Draft, d.CanResolveConflicts, d.ResolveURL = true, true, "/o/r/pulls/7/resolve-conflicts"
	if out := renderMergeBox(t, d); !strings.Contains(out, "Resolve conflicts") {
		t.Errorf("a draft with conflicts is not offered the resolver")
	}
}
