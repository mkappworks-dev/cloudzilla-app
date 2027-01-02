package model

import (
	"fmt"
	"slices"
	"time"
)

type PRState string

const (
	PRStateOpen   PRState = "open"
	PRStateClosed PRState = "closed"
	PRStateMerged PRState = "merged"
)

type PullRequest struct {
	ID                int64      `db:"id"            json:"id"`
	RepoID            int64      `db:"repo_id"       json:"repo_id"`
	Number            int        `db:"number"        json:"number"`
	AuthorID          int64      `db:"author_id"     json:"author_id"`
	AuthorName        string     `db:"author_name"   json:"author_name,omitempty"`
	Title             string     `db:"title"         json:"title"`
	Body              string     `db:"body"          json:"body"`
	State             PRState    `db:"state"         json:"state"`
	HeadBranch        string     `db:"head_branch"   json:"head_branch"`
	BaseBranch        string     `db:"base_branch"   json:"base_branch"`
	MilestoneID       *int64     `db:"milestone_id"  json:"milestone_id,omitempty"`
	CreatedAt         time.Time  `db:"created_at"    json:"created_at"`
	UpdatedAt         time.Time  `db:"updated_at"    json:"updated_at"`
	MergedAt          *time.Time `db:"merged_at"     json:"merged_at"`
	ClosedAt          *time.Time `db:"closed_at"     json:"closed_at"`
	IsDraft           bool       `db:"is_draft"             json:"is_draft"`
	DraftAt           *time.Time `db:"draft_at"             json:"draft_at,omitempty"`
	AutoMergeEnabled  bool       `db:"auto_merge_enabled"   json:"auto_merge_enabled"`
	AutoMergeStrategy string     `db:"auto_merge_strategy"  json:"auto_merge_strategy,omitempty"`
	HeadSHA           string     `db:"head_sha"             json:"head_sha,omitempty"`
	// The repository the head branch lives in; nil once that repository is gone.
	HeadRepoID *int64 `db:"head_repo_id" json:"-"`
	// Set by GetByID, GetByNumber and Create when the head branch is not in the base repository.
	CrossRepo bool `db:"-" json:"-"`
	// The head's "owner/name" when it differs from the base, set by GetByID, GetByNumber and Create only.
	HeadRepo string `db:"-" json:"head_repo,omitempty"`
	// Marks a head repository the viewer can't read, whose name is withheld.
	HeadRepoHidden bool `db:"-" json:"head_repo_hidden,omitempty"`
	// The user who armed auto-merge, read by GetByID and GetByNumber only.
	AutoMergeBy *int64 `db:"auto_merge_by" json:"-"`
	// Who let the people who write to the base push to the head branch, nil when it is off; read by GetByID and
	// GetByNumber only.
	MaintainerEditsBy *int64 `db:"maintainer_edits_by" json:"-"`
	// Set by HeadGrantService.Show for the people who may know it.
	AllowMaintainerEdits *bool `db:"-" json:"allow_maintainer_edits,omitempty"`
	// AutoMergePublishTo is the invite list they agreed to show private commits to, 0 for everybody, nil for nobody.
	AutoMergePublishTo *int64 `json:"-"`
	// AutoMergeHeadSHA is the one commit that auto-merge may merge when CrossRepo is set, and is empty otherwise. Read by
	// GetByID and GetByNumber only.
	AutoMergeHeadSHA string `db:"-" json:"-"`
	// The base tip and head tip the merge saw, read by GetByID and GetByNumber only. Both are empty for a PR merged
	// before they were recorded and not rebuilt since.
	MergedBaseSHA string `db:"-" json:"-"`
	MergedHeadSHA string `db:"-" json:"-"`
	// Base's tip right after the merge, empty for a PR merged before it was recorded.
	MergedCommitSHA string `db:"-" json:"-"`
	// Nil when the query that filled this row didn't read them, which RefView.SeesPull takes for hidden.
	Lists *PullLists `db:"-" json:"private,omitempty"`
	// The Stack fields are read by GetByID and GetByNumber only, and written by StackService only.
	StackID       *int64 `db:"stack_id" json:"-"`
	StackPosition int    `db:"stack_position" json:"-"`
	// StackBaseSHA is the Parent head this member was last built on; empty on the Bottom of the stack.
	StackBaseSHA string `db:"stack_base_sha" json:"-"`
	// NeedsRestack outlives the Stack: a pull request whose Stack dissolved before it could be restacked keeps it.
	NeedsRestack  bool   `db:"needs_restack" json:"-"`
	RestackReason string `db:"restack_reason" json:"-"`
	// OwnBase is where this pull request's own changes start when BaseBranch isn't the branch below it, set on the
	// copy of a Stack member that is checked against the Bottom's base. The merge rules read its commits from there.
	OwnBase string `db:"-" json:"-"`
	// MergedPulls are the numbers a merge of a Stack member merged, Bottom first; set on that merge's result only.
	MergedPulls []int `db:"-" json:"merged_pulls,omitempty"`

	// Set only by queries that can return another repo's pull requests.
	RepoOwner string `db:"-" json:"repo_owner,omitempty"`
	RepoName  string `db:"-" json:"repo_name,omitempty"`

	ImportedAuthor    string `db:"-" json:"imported_author,omitempty"`
	ImportedAccountID int64  `db:"-" json:"-"`
}

// Private reports whether an Invite list is known to hide the pull request.
func (p *PullRequest) Private() bool { return p.Lists != nil && p.Lists.Hidden() }

func (p *PullRequest) IsAuthor(userID int64) bool {
	return slices.Contains(p.Authors(), userID)
}

func (p *PullRequest) Authors() []int64 {
	return slices.DeleteFunc([]int64{p.AuthorID, p.ImportedAccountID}, func(id int64) bool { return id == 0 })
}

func (p *PullRequest) IgnoresVerdict(r PullReview) bool {
	return p.State != PRStateMerged && p.ImportedAccountID != 0 && r.AuthorID == p.ImportedAccountID &&
		(r.State == PRReviewApproved || r.State == PRReviewChangesRequested)
}

// Names the head in the base repository: the branch, or for a pull request from another repository the ref that holds a
// copy of its head commit.
func (p *PullRequest) HeadRef() string {
	if p.CrossRepo {
		return fmt.Sprintf("refs/pull/%d/head", p.Number)
	}
	return p.HeadBranch
}
