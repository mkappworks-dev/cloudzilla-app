package components

import (
	"strconv"
	"strings"
)

type BlockerKind string

const (
	BlockerDraft            BlockerKind = "draft"
	BlockerConflicts        BlockerKind = "conflicts"
	BlockerChangesRequested BlockerKind = "changes_requested"
	BlockerFailingChecks    BlockerKind = "failing_checks"
	BlockerReviewRequired   BlockerKind = "review_required"
	BlockerWaitingOnChecks  BlockerKind = "waiting_on_checks"
	BlockerResolvedThreads  BlockerKind = "resolved_threads"
	BlockerSignedCommits    BlockerKind = "signed_commits"
	BlockerCodeOwners       BlockerKind = "code_owner_review"
	BlockerMergeList        BlockerKind = "merge_list"
	BlockerPushRules        BlockerKind = "push_rules"
	BlockerNeedsRestack     BlockerKind = "needs_restack"
	BlockerBelow            BlockerKind = "blocked_below"
)

type RuleBlock struct {
	Kind  BlockerKind
	Label string
	// LinkText is the part of Label that links to Href.
	LinkText, Href string
	LinksHash      bool
}

type Blocker struct {
	Kind  BlockerKind
	Label string
	Href  string
}

func (b Blocker) MustFix() bool {
	switch b.Kind {
	case BlockerConflicts, BlockerFailingChecks, BlockerChangesRequested, BlockerNeedsRestack:
		return true
	}
	return false
}

// Most urgent first: the first item must be the merge box's first-match state. A draft leads the list and the others
// follow, since the box shows a draft's conflicts and checks too.
func MergeBlockers(d MergeabilityBoxData, pullURL string) []Blocker {
	box := pullURL + "#merge-box"
	var out []Blocker
	if d.Draft {
		out = append(out, Blocker{BlockerDraft, "Draft", box})
	}
	restack := d.NeedsRestack || d.Stack.rewritten()
	if restack {
		out = append(out, Blocker{BlockerNeedsRestack, "Needs restack", box})
	}
	if d.UpToDate {
		return out
	}
	if d.HasConflicts && !restack {
		label := "Conflicts"
		if d.BaseBranch != "" {
			label = "Conflicts with " + conflictBase(d)
		}
		out = append(out, Blocker{BlockerConflicts, label, box})
	}
	if d.ChangesRequested {
		out = append(out, Blocker{BlockerChangesRequested, changesRequestedLabel(d.Blockers), box})
	}
	if d.FailingChecks > 0 {
		out = append(out, Blocker{BlockerFailingChecks, countLabel(d.FailingChecks, "failing check", "failing checks"), d.ChecksURL})
	}
	if d.RequiredReviews > d.ApprovedReviews {
		out = append(out, Blocker{BlockerReviewRequired,
			strconv.Itoa(d.ApprovedReviews) + " of " + strconv.Itoa(d.RequiredReviews) + " approvals", box})
	}
	if waiting := d.RequiredChecks - d.PassingChecks - d.FailingChecks; waiting > 0 {
		out = append(out, Blocker{BlockerWaitingOnChecks, "Waiting on " + countLabel(waiting, "check", "checks"), d.ChecksURL})
	}
	for _, b := range d.RuleBlocks {
		label := b.Label
		if b.Kind == BlockerPushRules {
			label = "Refused by push rules"
		}
		out = append(out, Blocker{b.Kind, label, box})
	}
	if n := d.Stack.BlockedBelow; n != 0 {
		out = append(out, Blocker{BlockerBelow, "#" + strconv.Itoa(n) + " below can't merge", box})
	}
	return out
}

func countLabel(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func changesRequestedLabel(by []BlockingReview) string {
	switch len(by) {
	case 0:
		return "Changes requested"
	case 1, 2:
		names := make([]string, len(by))
		for i, b := range by {
			names[i] = b.Reviewer
		}
		return strings.Join(names, " and ") + " requested changes"
	default:
		return by[0].Reviewer + " and " + strconv.Itoa(len(by)-1) + " others requested changes"
	}
}
