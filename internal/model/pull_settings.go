package model

// PullSettings are a repository's pull request merge options.
type PullSettings struct {
	AllowFastForward    bool `json:"allow_fast_forward"`
	AllowMergeCommit    bool `json:"allow_merge_commit"`
	AllowSquashMerge    bool `json:"allow_squash_merge"`
	AllowRebaseMerge    bool `json:"allow_rebase_merge"`
	DeleteBranchOnMerge bool `json:"delete_branch_on_merge"`
}

// AllowsStrategy reports whether strategy ("ff", "merge", "squash" or "rebase") may merge a pull request. Anything
// else is a fast-forward, as in the merge path.
func (p PullSettings) AllowsStrategy(strategy string) bool {
	switch strategy {
	case "merge":
		return p.AllowMergeCommit
	case "squash":
		return p.AllowSquashMerge
	case "rebase":
		return p.AllowRebaseMerge
	default:
		return p.AllowFastForward
	}
}

// AllowsAny reports whether at least one merge method is enabled.
func (p PullSettings) AllowsAny() bool {
	return p.AllowFastForward || p.AllowMergeCommit || p.AllowSquashMerge || p.AllowRebaseMerge
}
