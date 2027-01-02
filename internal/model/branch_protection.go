package model

import (
	"database/sql/driver"
	"fmt"
	"strings"
	"time"
)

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
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "{")
	raw = strings.TrimSuffix(raw, "}")
	out := []string{}
	var elem strings.Builder
	quoted, escaped := false, false
	for _, c := range raw {
		switch {
		case escaped:
			elem.WriteRune(c)
			escaped = false
		case c == '\\':
			escaped = true
		case c == '"':
			quoted = !quoted
		case c == ',' && !quoted:
			out = append(out, elem.String())
			elem.Reset()
		default:
			elem.WriteRune(c)
		}
	}
	if raw != "" {
		out = append(out, elem.String())
	}
	*s = out
	return nil
}

var arrayElementEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

func (s StringSlice) Value() (driver.Value, error) {
	quoted := make([]string, len(s))
	for i, e := range s {
		quoted[i] = `"` + arrayElementEscaper.Replace(e) + `"`
	}
	return "{" + strings.Join(quoted, ",") + "}", nil
}

type BranchProtection struct {
	ID                     int64       `db:"id"                    json:"id"`
	RepoID                 int64       `db:"repo_id"               json:"repo_id"`
	Pattern                string      `db:"pattern"               json:"pattern"`
	RequireReviewCount     int         `db:"require_review_count"  json:"require_review_count"`
	RequireStatusChecks    StringSlice `db:"require_status_checks" json:"require_status_checks"`
	BlockForcePush         bool        `db:"block_force_push"      json:"block_force_push"`
	RequirePullRequest     bool        `db:"require_pull_request"  json:"require_pull_request"`
	IgnoreStaleApprovals   bool        `db:"ignore_stale_approvals" json:"ignore_stale_approvals"`
	RequireResolvedThreads bool        `db:"require_resolved_threads" json:"require_resolved_threads"`
	RequireSignedCommits   bool        `db:"require_signed_commits" json:"require_signed_commits"`
	RequireCodeOwnerReview bool        `db:"require_code_owner_review" json:"require_code_owner_review"`
	AllowAdminBypass       bool        `db:"allow_admin_bypass" json:"allow_admin_bypass"`
	// MergeQueue sends every merge through the queue of its branch, which tests MergeQueueBuilds entries at once.
	MergeQueue               bool `db:"merge_queue" json:"merge_queue"`
	MergeQueueBuilds         int  `db:"merge_queue_builds" json:"merge_queue_builds"`
	MergeQueueTimeoutMinutes int  `db:"merge_queue_timeout_minutes" json:"merge_queue_timeout_minutes"`
	// They stay set if deleted users or teams empty the list, so the branch is then closed to everyone but an admin
	// bypass rather than open to all.
	RestrictPushes bool `db:"restrict_pushes"  json:"restrict_pushes"`
	RestrictMerges bool `db:"restrict_merges"  json:"restrict_merges"`
	// Who may push or merge while the matching restriction is set. On update, nil leaves the stored list alone and an
	// empty slice clears it.
	PushAllowances  []BranchAllowance `db:"-" json:"push_allowlist"`
	MergeAllowances []BranchAllowance `db:"-" json:"merge_allowlist"`
	CreatedAt       time.Time         `db:"created_at"            json:"created_at"`
	UpdatedAt       time.Time         `db:"updated_at"            json:"updated_at"`
}

const (
	DefaultMergeQueueBuilds         = 3
	MaxMergeQueueBuilds             = 10
	DefaultMergeQueueTimeoutMinutes = 60
	MinMergeQueueTimeoutMinutes     = 5
	MaxMergeQueueTimeoutMinutes     = 1440
)

type BranchAllowance struct {
	UserID *int64 `json:"-"`
	TeamID *int64 `json:"-"`
	// The username, or "org/team-slug" for a team.
	Name string `json:"name"`
	Team bool   `json:"team"`
}

type AllowanceKind string

const (
	AllowancePush  AllowanceKind = "push"
	AllowanceMerge AllowanceKind = "merge"
)

// OneBranch reports whether the pattern names a branch instead of a glob.
func (bp *BranchProtection) OneBranch() bool { return !strings.ContainsAny(bp.Pattern, `*?[\`) }
