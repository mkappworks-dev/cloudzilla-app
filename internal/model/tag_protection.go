package model

import "time"

type TagProtection struct {
	ID      int64  `json:"id"`
	RepoID  int64  `json:"repo_id"`
	Pattern string `json:"pattern"`
	// With an empty CreateAllowances this admits nobody but Workflows, when they are allowed, and an admin bypass.
	RestrictCreation bool `json:"restrict_creation"`
	AllowWorkflows   bool `json:"allow_workflows"`
	AllowAdminBypass bool `json:"allow_admin_bypass"`
	// On update, nil leaves the stored list alone and an empty slice clears it.
	CreateAllowances []BranchAllowance `json:"create_allowlist"`
	MoveAllowances   []BranchAllowance `json:"move_allowlist"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

const (
	AllowanceTagCreate AllowanceKind = "create"
	AllowanceTagMove   AllowanceKind = "move"
)
