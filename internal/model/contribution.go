package model

import "time"

type ContributionAction string

const (
	ContributePulls       ContributionAction = "pull_requests"
	ContributeIssues      ContributionAction = "issues"
	ContributeDiscussions ContributionAction = "discussions"
	ContributeComments    ContributionAction = "comments"
)

var ContributionActions = []ContributionAction{ContributePulls, ContributeIssues, ContributeDiscussions, ContributeComments}

// CommentSubject is what a comment or a reaction goes on.
type CommentSubject struct {
	Kind CommentSubjectKind
	ID   int64
}

type CommentSubjectKind int

const (
	OnIssue CommentSubjectKind = iota
	OnPull
	OnDiscussion
	OnComment
	OnReply
)

type ContributionLevel string

const (
	ContributionEveryone ContributionLevel = "everyone"
	ContributionApproved ContributionLevel = "approved"
	ContributionWriters  ContributionLevel = "writers"
)

func (l ContributionLevel) Valid() bool {
	return l == ContributionEveryone || l == ContributionApproved || l == ContributionWriters
}

type ContributionLevels struct {
	PullRequests ContributionLevel
	Issues       ContributionLevel
	Discussions  ContributionLevel
	Comments     ContributionLevel
}

// Must match the column defaults of repo_contribution_levels.
func DefaultContributionLevels() ContributionLevels {
	return ContributionLevels{
		PullRequests: ContributionEveryone, Issues: ContributionEveryone,
		Discussions: ContributionWriters, Comments: ContributionEveryone,
	}
}

func (l ContributionLevels) Valid() bool {
	return l.PullRequests.Valid() && l.Issues.Valid() && l.Discussions.Valid() && l.Comments.Valid()
}

// An action it doesn't know gets the strictest level.
func (l ContributionLevels) Of(a ContributionAction) ContributionLevel {
	switch a {
	case ContributePulls:
		return l.PullRequests
	case ContributeIssues:
		return l.Issues
	case ContributeDiscussions:
		return l.Discussions
	case ContributeComments:
		return l.Comments
	}
	return ContributionWriters
}

func (l ContributionLevels) UsesApproved() bool {
	return l.PullRequests == ContributionApproved || l.Issues == ContributionApproved ||
		l.Discussions == ContributionApproved || l.Comments == ContributionApproved
}

// ContributionStanding is what a repository's Contributions settings say about one account.
type ContributionStanding struct {
	Levels   ContributionLevels
	Approved bool
	Banned   bool
}

type ApprovedContributor struct {
	ID int64
	BranchAllowance
	// How many people a team has.
	Members int
	// Empty when the account that added it is gone.
	AddedBy   string
	CreatedAt time.Time
}

type RepoBan struct {
	UserID    int64
	Username  string
	BannedBy  string
	CreatedAt time.Time
}
