package view

import (
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// ApplyChangeDialog is for the revert of a pull request when Pull is set, and for a commit otherwise.
type ApplyChangeDialog struct {
	URL    string
	Pull   int
	Commit string
	Pick   bool
	Author string
	// MergeParent is the commit a merge commit is compared with.
	MergeParent string
	// Private says that the new branch will be private.
	Private  bool
	Branches []service.BranchInfo
	// Target is empty until somebody picks it.
	Target              string
	Title, Body, Branch string
}

// ApplyChangeError has the last four fields for a conflict only.
type ApplyChangeError struct {
	Message                 string
	Conflicts               []string
	Target, Branch, Command string
}

// RevertURL is the dialog that reverts the pull request, or empty when the viewer can't or its merge wasn't recorded.
func (d PullDetailData) RevertURL() string {
	p := d.Pull
	recorded := p.MergedCommitSHA != "" && p.MergedHeadSHA != "" && p.MergedBaseSHA != ""
	if p.State != model.PRStateMerged || !recorded || !d.CanWrite || d.Repo.ContentReadOnly() {
		return ""
	}
	return fmt.Sprintf("/fragments/%s/%s/pulls/%d/revert", d.Owner, d.RepoName, p.Number)
}
