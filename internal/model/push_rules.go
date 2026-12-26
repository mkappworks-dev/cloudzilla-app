package model

import "time"

const (
	MaxPushRuleFileBytes    = 2 << 30
	MaxProtectedPaths       = 100
	MaxCommitMessagePattern = 500
)

type PushRules struct {
	RepoID int64 `json:"-"`
	// 0 is no limit.
	MaxFileBytes         int64             `json:"max_file_bytes"`
	ProtectedPaths       []string          `json:"protected_paths"`
	Allowances           []BranchAllowance `json:"allowlist"`
	CommitMessagePattern string            `json:"commit_message_pattern"`
	AllowAdminBypass     bool              `json:"allow_admin_bypass"`
	UpdatedAt            *time.Time        `json:"updated_at"`
}
