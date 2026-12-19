package view

import (
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// IssuesData holds template data for the issue list page.
type IssuesData struct {
	BasePage
	Repo         model.Repository
	Issues       []model.Issue
	PinnedIssues []model.Issue
	Owner        string
	RepoName     string
	IssueLabels  map[int64][]model.Label
	// IssueAssignees is filled only when Bulk is set.
	IssueAssignees map[int64][]model.User
	CommentCounts  map[int64]int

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

	// Bulk is set when the viewer can triage: the rows get checkboxes and the list a selection bar.
	Bulk *components.BulkSelectData
}

// IssueDetailData holds template data for the issue detail page.
type IssueDetailData struct {
	BasePage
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
	CreatedAt   time.Time
	Body        string
	BodyHTML    string
	CanWrite    bool
	Editing     bool
}

type IssueNewData struct {
	BasePage
	Repo      model.Repository
	Owner     string
	RepoName  string
	Templates []service.IssueTemplate
	// TemplateConfig is the repository's ISSUE_TEMPLATE/config.yml; BlankIssuesEnabled is forced on when there are no templates.
	TemplateConfig service.IssueTemplateConfig
	// Selected is the pre-filled body when a specific template was chosen.
	Selected string
	// SelectedTemplate is the applied template's slug; empty on a blank issue.
	SelectedTemplate string
	// ShowForm is true when the form should be shown (vs. the template chooser).
	ShowForm bool
	CanWrite bool
	Error    string
	// Title is what the user typed, kept across a failed submit; TitleError sits on the title field.
	Title      string
	TitleError string
	// Sidebar metadata picker options — populated only when CanWrite.
	Collaborators []string
	Labels        []model.Label
	Milestones    []model.Milestone
	RepoPulls     []LinkedPull
	// PresetAssignees (usernames) and PresetLabels (label IDs) start selected: the chosen template's front matter.
	PresetAssignees []string
	PresetLabels    []string
}

// Fragment data structs
// IssueDetailFragData holds template data for the issue detail HTMX fragment.
type IssueDetailFragData struct {
	Issue    model.Issue
	Owner    string
	Repo     string
	BodyHTML string
}

// Label sidebar fragments
// IssueLabelSidebarData holds template data for the issue label sidebar HTMX fragment.
type IssueLabelSidebarData struct {
	Owner       string
	RepoName    string
	IssueNumber int
	Labels      []model.Label
	AllLabels   []model.Label
	CanWrite    bool
}

// Assignee sidebar fragments
// IssueAssigneeSidebarData holds template data for the issue assignee sidebar HTMX fragment.
type IssueAssigneeSidebarData struct {
	Owner         string
	RepoName      string
	IssueNumber   int
	Assignees     []model.User
	Collaborators []string
	CanWrite      bool
}
