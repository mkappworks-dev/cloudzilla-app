// Package runnerapi holds the JSON bodies of the runner protocol under /api/runner/, shared by the server's handlers
// and cz-runner so the two cannot drift.
package runnerapi

import "github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"

const (
	// The server fails a Job after 60 s of silence.
	HeartbeatEverySeconds = 10
	MaxClaimWaitSeconds   = 30
)

// Protocol is what this build of cz-runner understands. 0, a runner that sends none, ignores the JobSpec fields added
// since and would run a Job without its services. 1 knows services, caches, outputs and the Workflow token.
const Protocol = 1

type RegisterRequest struct {
	Name    string   `json:"name"`
	Labels  []string `json:"labels"`
	Version string   `json:"version"`
}

type RegisterResponse struct {
	RunnerID int64  `json:"runner_id"`
	Token    string `json:"token"`
}

type ClaimRequest struct {
	Labels   []string `json:"labels"`
	Protocol int      `json:"protocol"`
}

type StepSpec struct {
	ID               string            `json:"id,omitempty"`
	Position         int               `json:"position"`
	Name             string            `json:"name"`
	Run              string            `json:"run"`
	Shell            string            `json:"shell"`
	WorkingDirectory string            `json:"working_directory"`
	Env              map[string]string `json:"env"`
	If               string            `json:"if"`
	TimeoutMinutes   int               `json:"timeout_minutes"`
}

type ArtifactSpec struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Secrets is empty for a fork Run.
type JobSpec struct {
	JobID          int64             `json:"job_id"`
	RunID          int64             `json:"run_id"`
	RunNumber      int               `json:"run_number"`
	Name           string            `json:"name"`
	Repository     string            `json:"repository"`
	CloneURL       string            `json:"clone_url"`
	SHA            string            `json:"sha"`
	Ref            string            `json:"ref"`
	RunsOn         []string          `json:"runs_on"`
	Container      string            `json:"container"`
	TimeoutMinutes int               `json:"timeout_minutes"`
	Env            map[string]string `json:"env"`
	GitHub         map[string]string `json:"github"`
	Matrix         map[string]string `json:"matrix"`
	Needs          map[string]string `json:"needs"`
	// By Job id. A Job whose outputs are all empty can be missing.
	NeedsOutputs map[string]map[string]string `json:"needs_outputs,omitempty"`
	// Name to template, which the runner resolves after the last Step.
	Outputs   map[string]string `json:"outputs,omitempty"`
	Inputs    map[string]any    `json:"inputs,omitempty"`
	Steps     []StepSpec        `json:"steps"`
	Artifacts []ArtifactSpec    `json:"artifacts"`
	Services  []ServiceSpec     `json:"services,omitempty"`
	Caches    []CacheSpec       `json:"caches,omitempty"`
	Secrets   map[string]string `json:"secrets,omitempty"`
	// The per-job token: read-only, bound to this repo and Job, dead when the Job ends.
	Token string `json:"token"`
	// WorkflowToken is the one a Step may read; Permissions says what it may do.
	WorkflowToken string               `json:"workflow_token,omitempty"`
	Permissions   jobgrant.Permissions `json:"permissions,omitempty"`
}

type HeartbeatResponse struct {
	Continue bool `json:"continue"`
}

type StepRequest struct {
	Status string `json:"status"`
}

type FinishRequest struct {
	Result  string `json:"result"`
	Message string `json:"message"`
	// At most MaxOutputBytes of names and values, with no NUL byte.
	Outputs map[string]string `json:"outputs,omitempty"`
}

const MaxOutputBytes = 1 << 20

const MaxLogChunkBytes = 1 << 20

type LogResponse struct {
	Truncated bool `json:"truncated"`
}

type ArtifactResponse struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
}
