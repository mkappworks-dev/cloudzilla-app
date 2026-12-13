package components

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestPullStateCard_Variants(t *testing.T) {
	merged := PullStateCardData{
		State: model.PRStateMerged, HeadBranch: "feat", APIBase: "/api/repos/o/r/pulls/1",
		CommitURL: "/o/r/commit/abcdef1234567", CommitSHA: "abcdef1234567",
	}
	tests := []struct {
		name    string
		mod     func(*PullStateCardData)
		want    []string
		wantNot []string
	}{
		{"merged, branch present", func(d *PullStateCardData) { d.BranchAction, d.CanWrite = "delete", true },
			[]string{"can be deleted", "Delete branch", `href="/o/r/commit/abcdef1234567"`, ">abcdef1<"}, []string{"Restore", "Reopen"}},
		{"merged, branch gone", func(d *PullStateCardData) { d.BranchAction, d.CanWrite = "restore", true },
			[]string{"was deleted", "Restore branch", ">abcdef1<"}, []string{"Delete branch", "Reopen"}},
		{"merged, reader", func(d *PullStateCardData) {},
			[]string{"This pull request is merged.", ">abcdef1<"}, []string{"<button", "Delete branch"}},
		{"merged before the commit was recorded", func(d *PullStateCardData) { d.CommitSHA, d.CommitURL = "", "" },
			[]string{"This pull request is merged."}, []string{"/commit/"}},
		{"closed, writer", func(d *PullStateCardData) { d.State, d.CanWrite, d.CommitSHA = model.PRStateClosed, true, "" },
			[]string{"This pull request is closed.", "Reopen pull request"}, []string{"Delete branch"}},
		{"closed, reader", func(d *PullStateCardData) { d.State, d.CommitSHA = model.PRStateClosed, "" },
			[]string{"This pull request is closed."}, []string{"<button", "Reopen"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := merged
			tc.mod(&d)
			out := renderString(t, context.Background(), PullStateCard(d))
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("missing %q in %s", w, out)
				}
			}
			for _, w := range tc.wantNot {
				if strings.Contains(out, w) {
					t.Errorf("unexpected %q in %s", w, out)
				}
			}
		})
	}
}

func conflictBox(n int, draft bool) MergeabilityBoxData {
	paths := make([]string, n)
	for i := range paths {
		paths[i] = fmt.Sprintf("dir/file%02d.go", i)
	}
	return MergeabilityBoxData{
		CanWrite: true, PatchURL: "/api/repos/o/r/pulls/1", FilesURL: "/o/r/pulls/1/files",
		BaseBranch: "main", HeadBranch: "feat", HasConflicts: true, Draft: draft, ConflictPaths: paths,
	}
}

func TestMergeabilityBox_ListsConflictingPathsLinkedToFiles(t *testing.T) {
	out := renderString(t, context.Background(), MergeabilityBox(conflictBox(2, false)))

	for _, w := range []string{"2 conflicting files", `href="/o/r/pulls/1/files#file-dir%2Ffile00.go"`, ">dir/file01.go<"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
	if strings.Contains(out, "more<") {
		t.Error("an uncapped list says there are more")
	}
}

func TestMergeabilityBox_CapsConflictingPaths(t *testing.T) {
	out := renderString(t, context.Background(), MergeabilityBox(conflictBox(13, false)))

	if !strings.Contains(out, ">dir/file09.go<") || strings.Contains(out, ">dir/file10.go<") {
		t.Errorf("want exactly the first 10 paths listed: %s", out)
	}
	if !strings.Contains(out, "and 3 more") {
		t.Errorf("want \"and 3 more\": %s", out)
	}
}

func TestMergeabilityBox_DraftWithConflictsKeepsResolveSteps(t *testing.T) {
	out := renderString(t, context.Background(), MergeabilityBox(conflictBox(1, true)))

	for _, w := range []string{"Resolve the conflicts on your machine", "git merge origin/main", "Ready for review"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
}
