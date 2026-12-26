package components

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

var wantState = map[BlockerKind]mergeState{
	BlockerDraft:            mergeDraft,
	BlockerConflicts:        mergeConflicts,
	BlockerChangesRequested: mergeChangesRequested,
	BlockerFailingChecks:    mergeChecksFailing,
	BlockerReviewRequired:   mergeNeedsReview,
	BlockerWaitingOnChecks:  mergeChecksPending,
	BlockerResolvedThreads:  mergeRuleBlocked,
	BlockerSignedCommits:    mergeRuleBlocked,
	BlockerCodeOwners:       mergeRuleBlocked,
	BlockerMergeList:        mergeRuleBlocked,
	BlockerPushRules:        mergeRuleBlocked,
}

func TestMergeBlockers_FirstItemMatchesMergeBoxState(t *testing.T) {
	for bits := 0; bits < 1<<10; bits++ {
		on := func(i int) bool { return bits&(1<<i) != 0 }
		d := MergeabilityBoxData{
			BaseBranch:   "main",
			ChecksURL:    "/o/r/pulls/1/checks",
			CanWrite:     on(8),
			Draft:        on(0),
			Unavailable:  on(1),
			HasConflicts: on(2),
			UpToDate:     on(3),
		}
		if !d.Unavailable {
			d.Mergeable = !d.HasConflicts && !d.UpToDate
		}
		if d.Unavailable && (d.HasConflicts || d.UpToDate) || d.HasConflicts && d.UpToDate {
			continue
		}
		if on(9) {
			d.RuleBlocks = []RuleBlock{{Kind: BlockerCodeOwners, Label: "Needs code owner approval: @ada"}}
		}
		d.ChangesRequested = on(4)
		if on(5) {
			d.FailingChecks, d.RequiredChecks = 1, 2
		}
		if on(6) {
			d.RequiredReviews, d.ApprovedReviews = 2, 1
		}
		if on(7) {
			d.RequiredChecks = max(d.RequiredChecks, 3)
			d.PassingChecks = 1
		}

		name := fmt.Sprintf("%+v", d)
		got := MergeBlockers(d, "/o/r/pulls/1")
		st := mergeStateOf(d)
		switch {
		case len(got) == 0:
			switch st {
			case mergeUnavailable, mergeUpToDate, mergeReady, mergeWaitingMaintainer:
			default:
				t.Errorf("%s: no blockers but the box is in state %d", name, st)
			}
		case d.Unavailable && !d.Draft:
			// The box can't classify an unavailable merge, so the strip still names the other blockers.
			if st != mergeUnavailable {
				t.Errorf("%s: box state %d, want unavailable", name, st)
			}
			for _, b := range got {
				if b.Kind == BlockerConflicts || b.Kind == BlockerDraft {
					t.Errorf("%s: unavailable merge listed %q", name, b.Kind)
				}
			}
		case d.Unavailable:
			if got[0].Kind != BlockerDraft {
				t.Errorf("%s: draft should list Draft first, got %+v", name, got)
			}
		default:
			if want := wantState[got[0].Kind]; want != st {
				t.Errorf("%s: first blocker %q is box state %d, but the box is in %d", name, got[0].Kind, want, st)
			}
		}
		if d.Draft && (len(got) == 0 || got[0].Kind != BlockerDraft) {
			t.Errorf("%s: a draft lists Draft first, got %+v", name, got)
		}
		if d.UpToDate && len(got) != btoi(d.Draft) {
			t.Errorf("%s: up to date lists nothing but Draft, got %+v", name, got)
		}
	}
}

func TestMergeBlockers_OrderAndLabels(t *testing.T) {
	d := MergeabilityBoxData{
		BaseBranch: "main", Mergeable: false, HasConflicts: true,
		ChangesRequested: true, Blockers: []BlockingReview{{Reviewer: "yumi"}, {Reviewer: "ada"}, {Reviewer: "bo"}},
		FailingChecks: 1, RequiredChecks: 3, PassingChecks: 1,
		RequiredReviews: 2, ApprovedReviews: 1,
		ChecksURL: "/o/r/pulls/1/checks",
	}
	got := MergeBlockers(d, "/o/r/pulls/1")
	want := []Blocker{
		{BlockerConflicts, "Conflicts with main", "/o/r/pulls/1#merge-box"},
		{BlockerChangesRequested, "yumi and 2 others requested changes", "/o/r/pulls/1#merge-box"},
		{BlockerFailingChecks, "1 failing check", "/o/r/pulls/1/checks"},
		{BlockerReviewRequired, "1 of 2 approvals", "/o/r/pulls/1#merge-box"},
		{BlockerWaitingOnChecks, "Waiting on 1 check", "/o/r/pulls/1/checks"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestMergeBlockers_ChangesRequestedNames(t *testing.T) {
	tests := []struct {
		by   []BlockingReview
		want string
	}{
		{nil, "Changes requested"},
		{[]BlockingReview{{Reviewer: "yumi"}}, "yumi requested changes"},
		{[]BlockingReview{{Reviewer: "yumi"}, {Reviewer: "ada"}}, "yumi and ada requested changes"},
	}
	for _, tc := range tests {
		if got := changesRequestedLabel(tc.by); got != tc.want {
			t.Errorf("%v: got %q, want %q", tc.by, got, tc.want)
		}
	}
}

func TestMergeBlockers_RuleBlocksComeLastWithTheirOwnLabel(t *testing.T) {
	d := MergeabilityBoxData{
		BaseBranch: "main", Mergeable: true, CanWrite: true, RequiredReviews: 1, ApprovedReviews: 0,
		RuleBlocks: []RuleBlock{{Kind: BlockerResolvedThreads, Label: "2 unresolved conversations"}, {Kind: BlockerSignedCommits, Label: "Commit abc1234 is not verified"}},
	}
	got := MergeBlockers(d, "/o/r/pulls/1")
	want := []Blocker{
		{BlockerReviewRequired, "0 of 1 approvals", "/o/r/pulls/1#merge-box"},
		{BlockerResolvedThreads, "2 unresolved conversations", "/o/r/pulls/1#merge-box"},
		{BlockerSignedCommits, "Commit abc1234 is not verified", "/o/r/pulls/1#merge-box"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	d.RequiredReviews = 0
	if st := mergeStateOf(d); st != mergeRuleBlocked {
		t.Errorf("state = %d, want mergeRuleBlocked", st)
	}
}

func TestMergeabilityBox_NotOnTheMergeListDisablesMerge(t *testing.T) {
	d := MergeabilityBoxData{
		BaseBranch: "main", Mergeable: true, CanWrite: true, CanFastForward: true,
		RuleBlocks: []RuleBlock{{Kind: BlockerMergeList, Label: "You're not on this branch's merge list"}},
	}
	var sb strings.Builder
	if err := MergeabilityBox(d).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	html := sb.String()
	if !strings.Contains(html, "You&#39;re not on this branch&#39;s merge list") || !strings.Contains(html, `disabled class="h-9 px-4`) {
		t.Errorf("box lacks the merge-list blocker or a disabled Merge button: %s", html)
	}
	if strings.Contains(html, "data-merge-toggle") {
		t.Error("box still offers the merge strategy menu")
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestMergeBlockers_DraftLeadsThenListsTheRest(t *testing.T) {
	d := MergeabilityBoxData{
		BaseBranch: "main", Draft: true, HasConflicts: true,
		ChangesRequested: true, Blockers: []BlockingReview{{Reviewer: "ada"}},
	}
	got := MergeBlockers(d, "/o/r/pulls/1")
	want := []Blocker{
		{BlockerDraft, "Draft", "/o/r/pulls/1#merge-box"},
		{BlockerConflicts, "Conflicts with main", "/o/r/pulls/1#merge-box"},
		{BlockerChangesRequested, "ada requested changes", "/o/r/pulls/1#merge-box"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}
