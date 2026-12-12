package model

import (
	"database/sql/driver"
	"fmt"
	"strings"
	"time"
)

// StringSlice is a []string that scans from / writes to a PostgreSQL TEXT[] literal.
type StringSlice []string

func (s *StringSlice) Scan(src any) error {
	if src == nil {
		*s = nil
		return nil
	}
	var raw string
	switch v := src.(type) {
	case string:
		raw = v
	case []byte:
		raw = string(v)
	default:
		return fmt.Errorf("StringSlice: unsupported source type %T", src)
	}
	// strip surrounding braces
	raw = strings.TrimSpace(raw)
	if raw == "{}" {
		*s = []string{}
		return nil
	}
	raw = strings.TrimPrefix(raw, "{")
	raw = strings.TrimSuffix(raw, "}")
	// naive split — context names must not contain commas (consistent with PostgreSQL context naming)
	*s = strings.Split(raw, ",")
	return nil
}

func (s StringSlice) Value() (driver.Value, error) {
	if len(s) == 0 {
		return "{}", nil
	}
	return "{" + strings.Join(s, ",") + "}", nil
}

type BranchProtection struct {
	ID                  int64       `db:"id"                    json:"id"`
	RepoID              int64       `db:"repo_id"               json:"repo_id"`
	Pattern             string      `db:"pattern"               json:"pattern"`
	RequireReviewCount  int         `db:"require_review_count"  json:"require_review_count"`
	RequireStatusChecks StringSlice `db:"require_status_checks" json:"require_status_checks"`
	BlockForcePush      bool        `db:"block_force_push"      json:"block_force_push"`
	RequirePullRequest  bool        `db:"require_pull_request"  json:"require_pull_request"`
	// IgnoreStaleApprovals counts only approvals given on the pull request's current head commit.
	IgnoreStaleApprovals bool `db:"ignore_stale_approvals" json:"ignore_stale_approvals"`
	// RequireResolvedThreads blocks a merge while a review thread is unresolved.
	RequireResolvedThreads bool `db:"require_resolved_threads" json:"require_resolved_threads"`
	// RequireSignedCommits needs every new commit on a push, and every commit a pull request brings, to be verified.
	RequireSignedCommits bool `db:"require_signed_commits" json:"require_signed_commits"`
	// RequireCodeOwnerReview needs an approval from an owner of each changed file, per CODEOWNERS on the base branch.
	RequireCodeOwnerReview bool `db:"require_code_owner_review" json:"require_code_owner_review"`
	// AllowAdminBypass lets a repository admin skip every rule here, on push and merge.
	AllowAdminBypass bool `db:"allow_admin_bypass" json:"allow_admin_bypass"`
	// RestrictPushes and RestrictMerges are set when the matching list was saved non-empty. They stay set if deleted users
	// or teams empty the list, so the branch is then closed to everyone but an admin bypass rather than open to all.
	RestrictPushes bool `db:"restrict_pushes"  json:"restrict_pushes"`
	RestrictMerges bool `db:"restrict_merges"  json:"restrict_merges"`
	// PushAllowances and MergeAllowances list who may push or merge while the matching restriction is set.
	// On update, nil leaves the stored list alone and an empty slice clears it.
	PushAllowances  []BranchAllowance `db:"-" json:"push_allowlist"`
	MergeAllowances []BranchAllowance `db:"-" json:"merge_allowlist"`
	CreatedAt       time.Time         `db:"created_at"            json:"created_at"`
	UpdatedAt       time.Time         `db:"updated_at"            json:"updated_at"`
}

// BranchAllowance is one entry of a push or merge allowlist: a user, or a team of the repository's organization.
type BranchAllowance struct {
	UserID *int64 `json:"-"`
	TeamID *int64 `json:"-"`
	// Name is the username, or "org/team-slug" for a team.
	Name string `json:"name"`
	Team bool   `json:"team"`
}

// AllowanceKind says which action an allowlist restricts.
type AllowanceKind string

const (
	AllowancePush  AllowanceKind = "push"
	AllowanceMerge AllowanceKind = "merge"
)
