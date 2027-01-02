package model

import (
	"slices"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
)

// A Run is never skipped, a Step is never waiting.
type CIStatus string

const (
	CIStatusWaiting   CIStatus = "waiting"
	CIStatusQueued    CIStatus = "queued"
	CIStatusRunning   CIStatus = "running"
	CIStatusSuccess   CIStatus = "success"
	CIStatusFailure   CIStatus = "failure"
	CIStatusCancelled CIStatus = "cancelled"
	CIStatusSkipped   CIStatus = "skipped"
)

func (s CIStatus) Finished() bool {
	switch s {
	case CIStatusSuccess, CIStatusFailure, CIStatusCancelled, CIStatusSkipped:
		return true
	}
	return false
}

const (
	RunEventPush     = "push"
	RunEventPull     = "pull_request"
	RunEventDispatch = "workflow_dispatch"
	RunEventSchedule = "schedule"
	RunEventQueue    = "merge_group"
)

type WorkflowSchedule struct {
	ID           int64
	RepoID       int64
	WorkflowPath string
	Cron         string
	NextRunAt    time.Time
}

type WorkflowRun struct {
	ID              int64    `db:"id"`
	RepoID          int64    `db:"repo_id"`
	Number          int      `db:"number"`
	WorkflowPath    string   `db:"workflow_path"`
	WorkflowName    string   `db:"workflow_name"`
	WorkflowContent string   `db:"workflow_content"`
	Event           string   `db:"event"`
	Ref             string   `db:"ref"`
	SHA             string   `db:"sha"`
	PullRequestID   *int64   `db:"pull_request_id"`
	Attempt         int      `db:"attempt"`
	Status          CIStatus `db:"status"`
	NoSecrets       bool     `db:"no_secrets"`
	ConcurrencyGrp  string   `db:"concurrency_group"`
	CancelInProg    bool     `db:"cancel_in_progress"`
	TriggerUserID   *int64   `db:"trigger_user_id"`
	CancelledBy     *int64   `db:"cancelled_by"`
	Error           string   `db:"error"`
	// Strings, bools, float64s and nils; nil unless workflow_dispatch started the Run.
	Inputs     map[string]any `db:"inputs"`
	Starters   []int64        `db:"starters"`
	CreatedAt  time.Time      `db:"created_at"`
	StartedAt  *time.Time     `db:"started_at"`
	FinishedAt *time.Time     `db:"finished_at"`
	// Set while the Run has no Jobs because its sources are still being fetched.
	FetchingSince *time.Time `db:"fetching_since"`
	// Only somebody on all of these Invite lists sees the Run: its branch's, or its pull request's.
	Lists []int64
}

func (r *WorkflowRun) Private() bool { return len(r.Lists) > 0 }

// RunSource is a file that a uses: value of the Run stands for.
type RunSource struct {
	// The file's repository and commit that holds the value; empty for the Run's own.
	Parent, Written string
	// All empty for the Run's own repository and commit.
	Host, Owner, Repo, SHA string
	Ref                    string
	// Empty until the source is fetched.
	File      string
	Content   []byte
	SameOwner bool
	RepoID    int64
}

// A waiting Run is a fork pull request's, which a writer approves as a whole, or one held at an environment's gate.
func (r *WorkflowRun) AwaitsApproval() bool { return r.Status == CIStatusWaiting && r.NoSecrets }

func (r *WorkflowRun) AwaitsDeployment() bool { return r.Status == CIStatusWaiting && !r.NoSecrets }

func (r *WorkflowRun) StartedBy(userID int64) bool {
	return r.TriggerUserID != nil && *r.TriggerUserID == userID || slices.Contains(r.Starters, userID)
}

type WorkflowJob struct {
	ID             int64             `db:"id"`
	RunID          int64             `db:"run_id"`
	Attempt        int               `db:"attempt"`
	JobKey         string            `db:"job_key"`
	Name           string            `db:"name"`
	StatusContext  string            `db:"status_context"`
	Matrix         map[string]string `db:"matrix"`
	Needs          []string          `db:"needs"`
	IfExpr         string            `db:"if_expr"`
	FailFast       bool              `db:"fail_fast"`
	RunsOn         []string          `db:"runs_on"`
	Container      string            `db:"container"`
	Env            map[string]string `db:"env"`
	Artifacts      []WorkflowArtifactSpec
	Services       []runnerapi.ServiceSpec `db:"services"`
	Caches         []runnerapi.CacheSpec   `db:"caches"`
	Permissions    map[string]string       `db:"permissions"`
	Outputs        map[string]string       `db:"outputs"`
	Frames         []runnerapi.FrameSpec   `db:"frames"`
	Actions        []JobAction             `db:"actions"`
	RunnerProtocol int                     `db:"runner_protocol"`
	OutputBytes    int                     `db:"output_bytes"`
	TimeoutMins    int                     `db:"timeout_minutes"`
	Status         CIStatus                `db:"status"`
	Message        string                  `db:"message"`
	RunnerID       *int64                  `db:"runner_id"`
	LeaseUntil     *time.Time              `db:"lease_until"`
	HeartbeatAt    *time.Time              `db:"heartbeat_at"`
	CreatedAt      time.Time               `db:"created_at"`
	QueuedAt       *time.Time              `db:"queued_at"`
	StartedAt      *time.Time              `db:"started_at"`
	FinishedAt     *time.Time              `db:"finished_at"`

	EnvironmentExpr    string `db:"environment_expr"`
	EnvironmentURLExpr string `db:"environment_url_expr"`
	// The resolved name, set at the gate and kept after the environment is deleted, which clears EnvironmentID.
	Environment    string     `db:"environment"`
	EnvironmentURL string     `db:"environment_url"`
	EnvironmentID  *int64     `db:"environment_id"`
	GateAt         *time.Time `db:"gate_at"`

	// Set on a Job that calls a Workflow. No runner claims it: it runs while its called Jobs do.
	Call *workflow.Call `db:"call"`
	// Of a calling Job, once it was released.
	CallInputs map[string]any `db:"call_inputs"`
	// The name of the calling Job. The Job's own key, name and needs start with it.
	Parent string `db:"parent"`
	// Names in the called file to those of the repository's secrets, where an empty one is the Workflow token. Nil means
	// that the Job may read them all.
	SecretNames    map[string]string `db:"secret_names"`
	CacheNamespace string            `db:"cache_namespace"`
	// The repositories of the Workflows it was reached through.
	Workflows []JobAction `db:"workflows"`
}

func (j *WorkflowJob) keyPrefix() string {
	if j.Parent == "" {
		return ""
	}
	return j.Parent + workflow.CallSeparator
}

// ShortKey is how the Job's own file writes the key of a Job it needs.
func (j *WorkflowJob) ShortKey(key string) string { return strings.TrimPrefix(key, j.keyPrefix()) }

// JobAction is a repository whose files the Job's runner downloads.
type JobAction struct {
	// Zero for an outside source.
	RepoID int64  `json:"repo_id,omitempty"`
	Host   string `json:"host,omitempty"`
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	SHA    string `json:"sha"`
}

// RunnableJobs leaves out the Jobs that only call a Workflow.
func RunnableJobs(jobs []WorkflowJob) []WorkflowJob {
	return slices.DeleteFunc(slices.Clone(jobs), func(j WorkflowJob) bool { return j.Call != nil })
}

func (j *WorkflowJob) AtGate() bool { return j.Status == CIStatusWaiting && j.GateAt != nil }

// ReviewMessage starts the message of a Job that waits for a decision and not only for a timer.
const ReviewMessage = "Waiting for review: "

func (j *WorkflowJob) AwaitsReview() bool {
	return j.AtGate() && strings.HasPrefix(j.Message, ReviewMessage)
}

type JobClaim struct {
	Labels        []string
	Protocol      int
	RunnerID      *int64
	RepoID, OrgID *int64
}

type WorkflowArtifactSpec struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type WorkflowStep struct {
	ID         int64             `db:"id"`
	JobID      int64             `db:"job_id"`
	StepID     string            `db:"step_id"`
	Position   int               `db:"position"`
	Name       string            `db:"name"`
	Run        string            `db:"run"`
	Shell      string            `db:"shell"`
	WorkingDir string            `db:"working_directory"`
	Env        map[string]string `db:"env"`
	IfExpr     string            `db:"if_expr"`
	TimeoutMin int               `db:"timeout_minutes"`
	Frame      int               `db:"frame"`
	Status     CIStatus          `db:"status"`
	StartedAt  *time.Time        `db:"started_at"`
	FinishedAt *time.Time        `db:"finished_at"`
	FirstLine  int               `db:"log_first_line"`
	LastLine   int               `db:"log_last_line"`
}

// Event "manual" is a workflow_dispatch Run.
type RunFilter struct {
	WorkflowPath string
	Branch       string
	Status       CIStatus
	Event        string
}

type RunFacets struct {
	Workflows []RunWorkflow
	Branches  []string
}

type RunWorkflow struct{ Path, Name string }
