package view

import (
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// A commit status of an external CI adds "error" and "pending" on top.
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
	// Badge is a pill next to the title: "Approval required" or "Invalid workflow".
	Badge        string
	BadgeWarning bool
	// Note is a warning under the title, such as the label no runner has.
	Note string
	// Trigger is "Push by daisy"; PullNumber and PullURL replace its first words when the Run came from a pull request.
	Trigger    string
	PullNumber int
	PullURL    string
	PullBy     string
	Ref        string
	SHA        string
	SHAURL     string
	Duration   string
	When       string
	CanApprove bool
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
}

type ParseFailureBanner struct {
	File string
	URL  string
	SHA  string
	Ref  string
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
	// HasRuns is true once the repo has any Run, so an empty page with filters means "no match".
	HasRuns bool
	// Legacy is the /checks page of an Instance with CI off: statuses only, no filters or controls.
	Legacy    bool
	RepoCIOff bool
	CanWrite  bool
	CanManage bool
	// NoRunner is true when no runner can serve the repo; only a manager sees the hint.
	NoRunner bool
	Dispatch *DispatchData
	Failure  *ParseFailureBanner
	// HasWorkflowFiles says the default branch holds a workflow file; the handler looks only when there are no Runs.
	HasWorkflowFiles bool
	// NewWorkflowURL opens Add a file at .cloudzilla/workflows/ci.yml on the default branch; empty for a reader.
	NewWorkflowURL string
}

// With no Runs and no filter set, the filters would narrow an empty list, so the page leaves them out.
func (d ActionsData) NothingToFilter() bool {
	return !d.Legacy && d.Filter.Source != SourceStatuses && !d.Filter.Active() && !d.HasRuns && d.PrevURL == ""
}

// The page then leads with adding a workflow, not Run workflow.
func (d ActionsData) NoWorkflows() bool { return d.NothingToFilter() && !d.HasWorkflowFiles }

type JobView struct {
	ID       int64
	Name     string
	Status   string
	Duration string
	URL      string
	Selected bool
	Stage    int
}

const (
	// LogWindowStep is how many lines Load earlier and Load later add; LogWindowFirst is the window a page opens on.
	LogWindowStep  = 1000
	LogWindowFirst = 5000
)

type LogLine struct {
	No    int
	Spans []LogSpan
	Error bool
	// Time is when the server received the line's chunk (HH:MM:SS, empty when unknown); SameTime marks a line that
	// shares it with the line above.
	Time     string
	SameTime bool
}

type StepView struct {
	Position int
	Name     string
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

// FileLine is a line of the workflow file, with the parse error that points at it.
type FileLine struct {
	No    int
	Text  string
	Error string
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
	Ref          string
	SHA          string
	SHAURL       string
	Timing       string
	Attempt      int
	On           string

	CanWrite  bool
	ListURL   string
	CancelURL string
	RerunURL  string
	// RerunFailed is the default re-run: only Jobs that failed or were cancelled.
	RerunFailed bool
	// RerunFailedLabel names the kinds of Job RerunFailed covers, such as "Re-run failed and cancelled jobs".
	RerunFailedLabel string
	ApproveURL       string
	CanCancel        bool
	CanRerun         bool
	CanApprove       bool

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

type JobDetail struct {
	ID   int64
	Name string
	// StatusContext is the commit status the Job reports, such as ci/lint.
	StatusContext string
	Status        string
	StatusLabel   string
	Subtitle      string
	Live          bool
	Message       string
	// Placeholder is the text shown instead of a log: why nothing ran, or that it is waiting.
	Placeholder       string
	PlaceholderDetail string
	// NoRunner names the label no online runner has, when that is why the Job is queued.
	NoRunner string
	// NoLogNote says why a finished Job's Steps have no output; Steps still list with their status.
	NoLogNote    string
	SettingsURL  string
	Steps        []StepView
	DownloadURL  string
	TailURL      string
	TruncatedMsg string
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
