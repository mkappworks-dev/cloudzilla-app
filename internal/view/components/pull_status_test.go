package components

import (
	"context"
	"strings"
	"testing"
)

func TestPullStatus_StackMenuReadsFromTheTopDown(t *testing.T) {
	out := renderString(t, context.Background(), PullStatus(testChain(), CIBadge{}, nil))
	assertOrder(t, out, "Stack 2 of 3", `href="/o/r/pulls/342"`, "Draft", `aria-current="page"`, "Add scopes", "This pull request", `href="/o/r/pulls/340"`, "Open", "main")
	if strings.Contains(out, `href="/o/r/pulls/341"`) {
		t.Error("the page's own pull request links to itself")
	}
}

func TestPullStatus_OrdersStackCIBlocked(t *testing.T) {
	out := renderString(t, context.Background(), PullStatus(testChain(), CIBadge{State: "success", Href: "/run"},
		[]Blocker{{BlockerReviewRequired, "1 of 2 approvals", "/p#merge-box"}}))
	assertOrder(t, out, "Stack 2 of 3", "CI passed", "Blocked: 1 of 2 approvals")
}

func TestPullStatus_NamesTheOnlyBlockerAndLinksToIt(t *testing.T) {
	tests := []struct {
		name    string
		blocker Blocker
		red     bool
	}{
		{"must be fixed", Blocker{BlockerFailingChecks, "1 failing check", "/p/checks"}, true},
		{"only waits", Blocker{BlockerWaitingOnChecks, "Waiting on 2 checks", "/p/checks"}, false},
		{"only waits, in the box", Blocker{BlockerResolvedThreads, "2 unresolved conversations", "/p#merge-box"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out := renderString(t, context.Background(), PullStatus(nil, CIBadge{}, []Blocker{{BlockerDraft, "Draft", "/p"}, tc.blocker}))
			assertOrder(t, out, `href="`+tc.blocker.Href+`"`, "Blocked: "+tc.blocker.Label)
			if strings.Contains(out, "<details") || strings.Contains(out, ">+") {
				t.Errorf("one blocker opens a list: %s", out)
			}
			if got := strings.Contains(out, "text-destructive"); got != tc.red {
				t.Errorf("red = %v, want %v", got, tc.red)
			}
		})
	}
}

func TestPullStatus_NamesOneToFixBeforeOneThatWaits(t *testing.T) {
	out := renderString(t, context.Background(), PullStatus(nil, CIBadge{}, []Blocker{
		{BlockerDraft, "Draft", "/p#merge-box"},
		{BlockerReviewRequired, "1 of 2 approvals", "/p#merge-box"},
		{BlockerChangesRequested, "ada requested changes", "/p#merge-box"},
		{BlockerSignedCommits, "Commit abc1234 is not verified", "/p#merge-box"},
	}))
	assertOrder(t, out, `aria-label="Blocked: ada requested changes and 2 more"`, "Blocked: ada requested changes", "+2",
		"ada requested changes", "1 of 2 approvals", "Commit abc1234 is not verified")
	if strings.Contains(out, "Draft") {
		t.Error("the list repeats that it is a draft")
	}
}

func TestPullStatusCount(t *testing.T) {
	draft := Blocker{BlockerDraft, "Draft", "/p"}
	conflicts := Blocker{BlockerConflicts, "Conflicts", "/p"}
	ci := CIBadge{State: "success"}
	tests := []struct {
		name     string
		stack    *StackChain
		ci       CIBadge
		blockers []Blocker
		want     int
	}{
		{"nothing", nil, CIBadge{}, nil, 0},
		{"CI on a draft", nil, ci, []Blocker{draft}, 1},
		{"CI and a blocker", nil, ci, []Blocker{draft, conflicts}, 2},
		{"all three", testChain(), ci, []Blocker{conflicts}, 3},
	}
	for _, tc := range tests {
		if got := PullStatusCount(tc.stack, tc.ci, tc.blockers); got != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, got, tc.want)
		}
	}
}
