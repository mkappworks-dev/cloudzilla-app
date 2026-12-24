package components

import (
	"context"
	"strings"
	"testing"
)

func testChain() *StackChain {
	return &StackChain{RepoPath: "/o/r", Base: "main", Current: 341, Members: []StackChainMember{
		{Number: 340, Title: "Scopes table"}, {Number: 341, Title: "Add scopes"}, {Number: 342, Title: "Badges", Draft: true},
	}}
}

func assertOrder(t *testing.T, out string, want ...string) {
	t.Helper()
	at := 0
	for _, w := range want {
		i := strings.Index(out[at:], w)
		if i < 0 {
			t.Fatalf("%q missing or out of order in %s", w, out)
		}
		at += i + len(w)
	}
}

func TestStackSection_ReadsFromTheTopDownToTheBase(t *testing.T) {
	ctx := context.Background()
	out := renderString(t, ctx, StackSection(testChain()))
	assertOrder(t, out, "Stack", "2 of 3", `href="/o/r/pulls/342"`, `aria-label="Draft"`, `aria-current="page"`, "Add scopes", `href="/o/r/pulls/340"`, "main")
	if strings.Contains(out, `href="/o/r/pulls/341"`) {
		t.Error("the page's own pull request links to itself")
	}
	if got := renderString(t, ctx, StackSection(nil)); got != "" {
		t.Errorf("without a stack = %q, want nothing", got)
	}
}

func TestStackSection_MarksTheMembersPastTheNeighbours(t *testing.T) {
	c := &StackChain{RepoPath: "/o/r", Base: "main", Current: 4}
	for n := 1; n <= 9; n++ {
		c.Members = append(c.Members, StackChainMember{Number: n, Title: "t"})
	}
	out := renderString(t, context.Background(), StackSection(c))
	assertOrder(t, out, `data-stack-more="above" hidden`, `/pulls/9"`, "#6<", "#5<", "#4<", "#3<", "#2<", "#1<", `data-stack-more="below" hidden`, "main")
	if above, below := strings.Count(out, `data-stack-far="above"`), strings.Count(out, `data-stack-far="below"`); above != 4 || below != 2 {
		t.Errorf("%d above and %d below can fold, want 4 and 2", above, below)
	}
}

func TestPullTableRow_StackChip(t *testing.T) {
	row := PullTableRowData{OwnerName: "o", RepoName: "r", Number: 341, Title: "t", State: "open"}
	if out := renderString(t, context.Background(), PullTableRow(row)); strings.Contains(out, `data-row-marker="stack"`) {
		t.Error("an unstacked row has the chip")
	}
	row.Stack = StackPlace{Position: 2, Numbers: []int{340, 341, 342}}
	out := renderString(t, context.Background(), PullTableRow(row))
	assertOrder(t, out, `title="Stack: #340 ← #341 ← #342"`, "2/3")
}

func stackedBox() MergeabilityBoxData {
	d := writerBox()
	d.BaseBranch = "main"
	d.Stack = MergeStack{RepoPath: "/o/r", Above: []int{342}, Rows: []MergeStackRow{
		{Number: 340, Title: "Scopes table", Note: "1 approval · 6/6 checks"}, {Number: 341, Title: "Add scopes"},
	}}
	return d
}

func TestMergeabilityBox_StackReady(t *testing.T) {
	d := stackedBox()
	out := renderBox(t, d)
	assertOrder(t, out, "Ready to merge 2 pull requests", "the pull request below it, in order, into main", `href="/o/r/pulls/340"`, "1 approval · 6/6 checks",
		"Add scopes · this pull request", `href="/o/r/pulls/342"`, "stays open and is restacked")
	defKey, defLabel := defaultMergeStrategy(d)
	if defKey == "" || !strings.Contains(out, defLabel+" 2") || !strings.Contains(out, "2 pull requests merged") {
		t.Errorf("the button and toast don't count the pull requests: %s", out)
	}
	plain := renderBox(t, writerBox())
	for _, absent := range []string{"Stack merge order", "2 pull requests", "/restack", "cz stack sync"} {
		if strings.Contains(plain, absent) {
			t.Errorf("an unstacked pull request's box has %q", absent)
		}
	}
}

func TestMergeabilityBox_StackBlockedBelow(t *testing.T) {
	d := stackedBox()
	d.Stack.BlockedBelow = 340
	d.Stack.Rows[0].Blocker = &Blocker{BlockerFailingChecks, "1 failing check", "/o/r/pulls/340/checks"}
	out := renderBox(t, d)
	assertOrder(t, out, "A pull request below this one can&#39;t merge", "merges together with #340", `href="/o/r/pulls/340/checks"`, "1 failing check", "disabled", "Enable auto-merge")
	if strings.Contains(out, "merge-confirm-dialog") {
		t.Error("a merge that would be refused is offered")
	}
	if b := MergeBlockers(d, "/o/r/pulls/341"); len(b) != 1 || b[0].Kind != BlockerBelow {
		t.Errorf("blockers = %+v, want the one below", b)
	}
}

func TestMergeabilityBox_RestackRows(t *testing.T) {
	behind := stackedBox()
	behind.CanRestack = true
	behind.PatchURL = "/api/p"
	behind.Stack.Behind = &StackBehind{Parent: 340, ParentBranch: "scopes", NewCommits: 2, OwnCommits: 3}
	out := renderBox(t, behind)
	assertOrder(t, out, "Ready to merge", `data-merge-note="out-of-date"`, "2 new commits", "3 commits", "scopes", `hx-post="/api/p/restack"`)
	if strings.Contains(out, "Update branch") || strings.Contains(out, `data-merge-note="behind"`) {
		t.Error("a member above the bottom offers Update branch")
	}

	behind.Stack.Behind.Rewritten = true
	out = renderBox(t, behind)
	assertOrder(t, out, "Needs restack", "was rewritten", `hx-post="/api/p/restack"`)
	if strings.Contains(out, "merge-confirm-dialog") {
		t.Error("a rewritten parent doesn't block the merge")
	}

	// It can outlast the Stack, so nothing else says the pull request was ever in one.
	alone := writerBox()
	alone.NeedsRestack, alone.RestackReason, alone.RestackOnto = true, "conflict in a.txt", "main"
	alone.HasConflicts, alone.Mergeable = true, false
	out = renderBox(t, alone)
	assertOrder(t, out, `data-merge-note="needs-restack"`, "conflict in a.txt", "cz stack sync")
	if strings.Contains(out, "/restack") || strings.Contains(out, "conflicts with") {
		t.Errorf("a viewer who can't restack is offered it, or the conflict is told twice: %s", out)
	}
	if b := MergeBlockers(alone, "/p"); len(b) != 1 || b[0].Kind != BlockerNeedsRestack {
		t.Errorf("blockers = %+v, want needs restack alone", b)
	}
}

func TestMergeabilityBox_StackRowNeverLinksToItsOwnBox(t *testing.T) {
	d := stackedBox()
	d.Stack.Rows[0].Blocker = &Blocker{BlockerReviewRequired, "0 of 1 approvals", "/o/r/pulls/340#merge-box"}
	d.Stack.Rows[1].Blocker = &Blocker{BlockerNeedsRestack, "Needs restack", "/o/r/pulls/341#merge-box"}
	out := renderBox(t, d)
	assertOrder(t, out, `href="/o/r/pulls/340#merge-box"`, "this pull request", "Needs restack")
	if strings.Contains(out, `href="/o/r/pulls/341#merge-box"`) {
		t.Error("the box's own row links to the box it is in")
	}

	d.Stack.Rows[1].Blocker = &Blocker{BlockerFailingChecks, "1 failing check", "/o/r/pulls/341/checks"}
	if out := renderBox(t, d); !strings.Contains(out, `href="/o/r/pulls/341/checks"`) {
		t.Error("the box's own row lost its link to the checks")
	}
}
