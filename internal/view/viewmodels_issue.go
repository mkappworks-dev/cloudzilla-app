package view

import (
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

type IssuesData struct {
	BasePage
	Repo           model.Repository
	Issues         []model.Issue
	PinnedIssues   []model.Issue
	Owner          string
	RepoName       string
	IssueLabels    map[int64][]model.Label
	IssueAssignees map[int64][]model.User
	CommentCounts  map[int64]int
	Milestones     map[int64]model.Milestone // by ID
	Query          string                    // the free text, marked in titles

	StateFilter  string
	OpenTabURL   string
	ClosedTabURL string
	Filter       components.ListFilterData
	ClearURL     string

	Page       int
	TotalPages int
	PrevURL    string
	NextURL    string

	RepoEmpty   bool // no item in any state: the toolbar is hidden
	OpenCount   int
	ClosedCount int

	Bulk    *components.BulkSelectData
	Confirm components.ConfirmFactors // For Bulk.DeleteURL.
}

type IssueDetailData struct {
	BasePage
	Commenting         components.ContributionNotice
	Repo               model.Repository
	Issue              model.Issue
	Comments           []RenderedComment
	Events             []model.IssueEvent
	Owner              string
	RepoName           string
	BodyHTML           string
	Labels             []model.Label
	Assignees          []model.User
	AllLabels          []model.Label
	Milestone          *model.Milestone
	AllMilestones      []model.Milestone
	LinkedPRs          []model.PullRequest
	RepoPulls          []model.PullRequest
	Collaborators      []string
	CanWrite           bool
	CanManage          bool
	Confirm            components.ConfirmFactors
	Deletion           DeletionStanding
	ThreadSubscription ThreadSubscriptionData
}

type IssuePrioritySidebarData struct {
	Owner       string
	RepoName    string
	IssueNumber int
	Priority    *string
	CanWrite    bool
}

type LinkedPull struct {
	Number    int
	Title     string
	State     string
	OtherRepo string
}

type IssueLinkedPullsSidebarData struct {
	Owner       string
	RepoName    string
	IssueNumber int
	Linked      []LinkedPull
	AllPulls    []LinkedPull
	CanWrite    bool
}

type IssueBodyCardData struct {
	Owner       string
	RepoName    string
	IssueNumber int
	AuthorName  string
	Imported    string
	CreatedAt   time.Time
	Body        string
	BodyHTML    string
	CanWrite    bool
	Editing     bool
}

type IssueNewData struct {
	BasePage
	Repo           model.Repository
	Owner          string
	RepoName       string
	Templates      []service.IssueTemplate
	TemplateConfig service.IssueTemplateConfig
	// Selected is the pre-filled body when a specific template was chosen.
	Selected         string
	SelectedTemplate string
	ShowForm         bool
	CanWrite         bool
	Error            string
	Title            string
	TitleError       string
	Collaborators    []string
	Labels           []model.Label
	Milestones       []model.Milestone
	RepoPulls        []LinkedPull
	// PresetAssignees are usernames, PresetLabels label IDs.
	PresetAssignees []string
	PresetLabels    []string
}

type IssueDetailFragData struct {
	Issue    model.Issue
	Owner    string
	Repo     string
	BodyHTML string
}

type IssueLabelSidebarData struct {
	Owner       string
	RepoName    string
	IssueNumber int
	Labels      []model.Label
	AllLabels   []model.Label
	CanWrite    bool
}

type IssueAssigneeSidebarData struct {
	Owner         string
	RepoName      string
	IssueNumber   int
	Assignees     []model.User
	Collaborators []string
	CanWrite      bool
}
