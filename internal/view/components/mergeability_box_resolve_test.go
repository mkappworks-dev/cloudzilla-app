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
		CanWrite: true, PatchURL: "/api/v1/repos/o/r/pulls/7", HasConflicts: true,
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

func TestConflictPushCommands_NameThePathsWithoutAPlaceholder(t *testing.T) {
	d := conflictedBoxData()
	d.ConflictPaths = []string{"a.txt", "docs/it's here.md"}
	got := conflictPushCommands(d)
	want := "git add -- \\\n  a.txt \\\n  'docs/it'\\''s here.md'\ngit commit --no-edit\ngit push origin feature"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	d.ConflictPaths = nil
	if got := conflictPushCommands(d); !strings.HasPrefix(got, "git add -u\n") {
		t.Errorf("unrelated histories: got %q", got)
	}
}

func TestMergeabilityBox_ConflictStepsCopyNoPlaceholder(t *testing.T) {
	out := renderMergeBox(t, conflictedBoxData())
	if strings.Contains(out, "&lt;files&gt;") || strings.Contains(out, "<files>") {
		t.Error("a copyable step still holds a <files> placeholder")
	}
	for _, want := range []string{`id="conflict-merge-commands"`, `id="conflict-push-commands"`, "git add -- a.txt"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestCommandCard_WrapsAndSaysCopiedOnItsOwnButton(t *testing.T) {
	out := renderMergeBox(t, conflictedBoxData())
	if strings.Contains(out, "overflow-x-auto whitespace-pre ") || !strings.Contains(out, "whitespace-pre-wrap") {
		t.Error("a long command should wrap, not scroll out of sight")
	}
	if !strings.Contains(out, `data-copy="git fetch origin
git switch feature
git merge origin/main"`) {
		t.Error("the copy source should hold the exact commands, one per line")
	}
	if strings.Contains(out, "absolute right-full") {
		t.Error("the copied confirmation should not float over the step title")
	}
}
