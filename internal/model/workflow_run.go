package model

import (
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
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
	CreatedAt  time.Time      `db:"created_at"`
	StartedAt  *time.Time     `db:"started_at"`
	FinishedAt *time.Time     `db:"finished_at"`
}

type WorkflowJob struct {
	ID            int64             `db:"id"`
	RunID         int64             `db:"run_id"`
	Attempt       int               `db:"attempt"`
	JobKey        string            `db:"job_key"`
	Name          string            `db:"name"`
	StatusContext string            `db:"status_context"`
	Matrix        map[string]string `db:"matrix"`
	Needs         []string          `db:"needs"`
	IfExpr        string            `db:"if_expr"`
	FailFast      bool              `db:"fail_fast"`
	RunsOn        []string          `db:"runs_on"`
	Container     string            `db:"container"`
	Env           map[string]string `db:"env"`
	Artifacts     []WorkflowArtifactSpec
	Services      []runnerapi.ServiceSpec `db:"services"`
	Caches        []runnerapi.CacheSpec   `db:"caches"`
	Permissions   map[string]string       `db:"permissions"`
	// Name to template. The values can be 1 MiB, so they are read only where they are used.
	Outputs map[string]string `db:"outputs"`
	// The runnerapi.Protocol a runner needs to run it.
	RunnerProtocol int        `db:"runner_protocol"`
	OutputBytes    int        `db:"output_bytes"`
	TimeoutMins    int        `db:"timeout_minutes"`
	Status         CIStatus   `db:"status"`
	Message        string     `db:"message"`
	RunnerID       *int64     `db:"runner_id"`
	LeaseUntil     *time.Time `db:"lease_until"`
	HeartbeatAt    *time.Time `db:"heartbeat_at"`
	CreatedAt      time.Time  `db:"created_at"`
	QueuedAt       *time.Time `db:"queued_at"`
	StartedAt      *time.Time `db:"started_at"`
	FinishedAt     *time.Time `db:"finished_at"`
}

// JobClaim is who asks for a Job. A nil RepoID or OrgID does not limit it.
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
