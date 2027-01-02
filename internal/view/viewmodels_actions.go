package view

import (
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

const (
	SourceWorkflows = "workflows"
	SourceStatuses  = "statuses"
)

type RunRow struct {
	Number       int
	URL          string
	Title        string
	WorkflowName string
	Status       string
	Badge        string
	BadgeWarning bool
	Note         string
	Trigger      string
	PullNumber   int
	PullURL      string
	PullBy       string
	Queue        bool
	Ref          string
	SHA          string
	SHAURL       string
	Duration     string
	When         string    // what an unfinished run is doing
	Started      time.Time // set once the run has finished
	CanApprove   bool
}

type ActionsFilter struct {
	Source   string
	Workflow string
	Branch   string
	Status   string
	Event    string
}

func (f ActionsFilter) Active() bool {
	return f.Workflow != "" || f.Branch != "" || f.Status != "" || f.Event != ""
}

type DispatchData struct {
	Workflows []service.DispatchWorkflow
	Branches  []string
	Tags      []string
	Default   string
	Action    string
	FieldsURL string
	// The chosen file name and ref.
	Workflow, Ref string
	Fields        DispatchFields
	Open          bool
}

type DispatchFields struct {
	// The Workflow and ref the fields were drawn for, posted back so that a form whose fields belong to another choice
	// is shown again and not run.
	For    string
	Notice string
	Fields []DispatchField
}

type DispatchField struct {
	Name, Description, Type string
	Value, Error            string
	Required                bool
	Options                 []string
}

type RunInput struct{ Name, Value string }

type ParseFailureBanner struct {
	File string
	URL  string
	SHA  string
	Ref  string
	// The file is fine, but something it uses could not be had.
	SourceError bool
}

type ActionsData struct {
	BasePage
	// Flash is the sentence for a refused control, from a fixed set keyed by ?err=.
	Flash           string
	Owner, RepoName string
	Filter          ActionsFilter
	Facets          model.RunFacets
	Rows            []RunRow
	Commits         []service.CommitChecks
	Page            int
	PrevURL         string
	NextURL         string
	StatusesURL     string
	StatusAPIURL    string
	// Empty while the repository has no environments.
	EnvironmentsURL string
	// HasRuns is true once the repo has any Run, so an empty page with filters means "no match".
	HasRuns bool
	// Legacy is the /checks page of an Instance with CI off: statuses only, no filters or controls.
	Legacy    bool
	RepoCIOff bool
	CanWrite  bool
	CanManage bool
	NoRunner  bool
	Dispatch  *DispatchData
	Failure   *ParseFailureBanner
	// HasWorkflowFiles says the default branch holds a workflow file; the handler looks only when there are no Runs.
	HasWorkflowFiles bool
	NewWorkflowURL   string
}

func (d ActionsData) NothingToFilter() bool {
	return !d.Legacy && d.Filter.Source != SourceStatuses && !d.Filter.Active() && !d.HasRuns && d.PrevURL == ""
}

func (d ActionsData) NoWorkflows() bool { return d.NothingToFilter() && !d.HasWorkflowFiles }

type JobView struct {
	ID     int64
	Name   string
	Status string
	// The environment the Job deploys to; empty until it reaches the gate.
	Environment string
	Duration    string
	URL         string
	Selected    bool
	Stage       int
	// The Jobs of the Workflow it calls, for a Job that is itself no more than the call.
	Called []JobView
}

const (
	LogWindowStep  = 1000
	LogWindowFirst = 5000
)

type LogLine struct {
	No    int
	Spans []LogSpan
	Error bool
	Time  string
}

type StepView struct {
	Position int
	Name     string
	// The actions around it, outermost first.
	Action   string
	Status   string
	Duration string
	Started  string
	Open     bool
	Lines    []LogLine
	// FirstLine and LastLine are the 1-based lines the Step wrote, both 0 when it wrote none. Outside is set when it
	// wrote some and the loaded window holds none of them.
	FirstLine, LastLine int
	Outside             bool
}

type ArtifactRow struct {
	Name, Size, SHA, SHAShort, Expires, URL, Job string
}

type FileLine struct {
	No    int
	Text  string
	Error string
}

// SourceRow is an action or a called Workflow of a Run, named as the file has it.
type SourceRow struct {
	Name string
	URL  string
	SHA  string
	// The source whose file names it; empty for the Run's own files.
	From string
	// By the pull request that waits for approval.
	Changed bool
	Pending bool
}

type ActionsRunData struct {
	BasePage
	Flash           string
	Owner, RepoName string

	Number       int
	Title        string
	WorkflowName string
	WorkflowPath string
	WorkflowURL  string
	Status       string
	StatusLabel  string
	Trigger      string
	PullNumber   int
	PullURL      string
	PullBy       string
	Queue        bool
	Ref          string
	SHA          string
	SHAURL       string
	Timing       string
	Attempt      int
	Inputs       []RunInput
	On           string

	CanWrite         bool
	ListURL          string
	CancelURL        string
	RerunURL         string
	RerunFailed      bool
	RerunFailedLabel string
	ApproveURL       string
	CanCancel        bool
	CanRerun         bool
	CanApprove       bool
	AwaitsApproval   bool
	ReviewURL        string
	Gates            []DeploymentGateView
	Deployments      []DeploymentView

	Sources         []SourceRow
	WorkflowChanged bool
	SourcesUnknown  bool
	// Set while the server fetches outside sources, before the Run has Jobs.
	FetchingURL string
	// Empty once nothing on the page can change by itself.
	PollURL string
	// The Workflow file is fine, but something it uses could not be had.
	SourceError bool

	CancelledNote string
	ParseError    bool
	ErrorSummary  string
	File          []FileLine
	FileURL       string

	Stages    [][]JobView
	Selected  *JobDetail
	Runner    string
	Artifacts []ArtifactRow
}

// DeploymentGateView is one environment that Jobs of the Run wait for.
type DeploymentGateView struct {
	Environment string
	Attempt     int
	Jobs        string
	Sources     []SourceRow
	NeedsReview bool
	// When the timer ends, "" when none runs.
	Until                          string
	ApprovedBy                     string
	Reviewers                      []string
	HasReviewers                   bool
	MayApprove, MayReject, MayPass bool
	OwnRun                         bool
	// How many people may review, and how many of them can't see the Run of a private branch.
	Reviewing, Uninvited int
}

type DeploymentView struct {
	Environment string
	HistoryURL  string
	URL         string
	Decisions   []DeploymentDecisionView
}

type DeploymentDecisionView struct {
	Text    string
	Comment string
	At      time.Time
}

type JobDetail struct {
	ID                int64
	Name              string
	StatusContext     string
	Status            string
	StatusLabel       string
	Subtitle          string
	Live              bool
	Message           string
	Placeholder       string
	PlaceholderDetail string
	NoRunner          string
	OldRunner         string
	NoLogNote         string
	SettingsURL       string
	Steps             []StepView
	DownloadURL       string
	TailURL           string
	TruncatedMsg      string
	// WindowStart and WindowEnd are the line offsets (end exclusive) the page renders out of TotalLines; WindowURL is the
	// route that renders another window.
	WindowStart, WindowEnd, TotalLines int
	WindowURL, SearchURL               string
	// FailureLine is the 1-based line Jump to failure goes to; 0 when the Job did not fail or no Step wrote a line.
	FailureLine int
}

func (j JobDetail) Earlier() bool { return j.WindowStart > 0 }
func (j JobDetail) Later() bool   { return j.WindowEnd < j.TotalLines }

// Holds every Step with its status, but only the lines past the last offset.
type TailData struct {
	Job     int64
	NextURL string
	Steps   []StepView
}
