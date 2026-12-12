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
	// The next three are branch protection rules beyond reviews and checks.
	BlockerResolvedThreads BlockerKind = "resolved_threads"
	BlockerSignedCommits   BlockerKind = "signed_commits"
	BlockerCodeOwners      BlockerKind = "code_owner_review"
	BlockerMergeList       BlockerKind = "merge_list"
)

// RuleBlock is a branch protection rule holding the merge back, with the sentence the merge box and strip show for it.
type RuleBlock struct {
	Kind  BlockerKind
	Label string
}

type Blocker struct {
	Kind  BlockerKind
	Label string
	Href  string
}

// MergeBlockers lists what holds the merge back, most urgent first. Its first item is the merge box's first-match
// state; a draft, an up-to-date branch and a ready one stop the list early exactly where the box stops.
func MergeBlockers(d MergeabilityBoxData, pullURL string) []Blocker {
	box := pullURL + "#merge-box"
	if d.Draft {
		return []Blocker{{BlockerDraft, "Draft", box}}
	}
	if d.UpToDate {
		return nil
	}
	var out []Blocker
	if d.HasConflicts {
		label := "Conflicts"
		if d.BaseBranch != "" {
			label = "Conflicts with " + d.BaseBranch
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
		out = append(out, Blocker{b.Kind, b.Label, box})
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
