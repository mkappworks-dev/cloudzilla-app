package model

import "time"

type CIEnvironment struct {
	ID     int64
	RepoID int64
	Name   string
	CIEnvironmentRules
	Secrets   int
	CreatedAt time.Time
	UpdatedAt time.Time
}

type CIEnvironmentRules struct {
	WaitMinutes int
	// Stays set when deleted accounts empty Reviewers, so the environment is then closed to everyone.
	RequireReview     bool
	Reviewers         []BranchAllowance
	BlockSelfApproval bool
	AllowAdminBypass  bool
	RestrictRefs      bool
	BranchPatterns    []string
	TagPatterns       []string
}

// A wait timer alone doesn't count: it delays a writer's Workflow, which then still reads the secrets.
func (r CIEnvironmentRules) OpenToWriters() bool { return !r.RequireReview && !r.RestrictRefs }

type DeploymentDecision string

const (
	DeploymentApproved DeploymentDecision = "approved"
	DeploymentRejected DeploymentDecision = "rejected"
	// A repository administrator deployed without a review and without the wait.
	DeploymentBypassed DeploymentDecision = "bypassed"
)

type DeploymentReview struct {
	ID            int64
	RunID         int64
	Attempt       int
	EnvironmentID *int64
	Environment   string
	UserID        *int64
	// Empty once the account is deleted.
	Username  string
	Decision  DeploymentDecision
	Comment   string
	CreatedAt time.Time
}
