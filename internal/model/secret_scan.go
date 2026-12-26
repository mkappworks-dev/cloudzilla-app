package model

import "time"

const (
	SecretAlertOpen   = "open"
	SecretAlertClosed = "closed"
	// A list filter, not a stored state: open alerts no ref reaches yet.
	SecretAlertBlocked = "blocked"

	SecretResolutionRevoked       = "revoked"
	SecretResolutionFalsePositive = "false_positive"
	SecretResolutionUsedInTests   = "used_in_tests"
	// Unlike the others it does not allow the value: a later finding reopens the alert.
	SecretResolutionRuleChanged = "rule_changed"

	SecretEventFound        = "found"
	SecretEventBlocked      = "blocked"
	SecretEventClosed       = "closed"
	SecretEventReopened     = "reopened"
	SecretEventAllowed      = "allowed"
	SecretEventAutoRevoked  = "auto_revoked"
	SecretEventRuleClosed   = "rule_closed"
	SecretEventRuleReopened = "rule_reopened"

	SecretTypeCloudzillaToken = "cloudzilla_token"
)

type SecretScanAlert struct {
	ID          int64      `db:"id"`
	RepoID      int64      `db:"repo_id"`
	Number      int        `db:"number"`
	SecretType  string     `db:"secret_type"`
	SecretHash  string     `db:"secret_hash"`
	SecretHint  string     `db:"secret_hint"`
	State       string     `db:"state"`
	Resolution  string     `db:"resolution"`
	ResolvedBy  *int64     `db:"resolved_by"`
	ResolvedAt  *time.Time `db:"resolved_at"`
	AutoRevoked bool       `db:"auto_revoked"`
	Incomplete  bool       `db:"incomplete"`
	CreatedAt   time.Time  `db:"created_at"`

	// Derived: no location is on a commit a ref reaches yet.
	Blocked bool `db:"-"`
	// The custom rule's name, also after the rule is deleted; empty for a built-in one.
	RuleName string `db:"-"`
}

// TypeName is a built-in type's ID or a custom rule's name.
func (a SecretScanAlert) TypeName() string {
	if a.RuleName != "" {
		return a.RuleName
	}
	return a.SecretType
}

type SecretScanLocation struct {
	ID         int64  `db:"id"`
	AlertID    int64  `db:"alert_id"`
	CommitSHA  string `db:"commit_sha"`
	FilePath   string `db:"file_path"`
	LineNumber int    `db:"line_number"`
	ReachedRef bool   `db:"reached_ref"`
}

type SecretScanEvent struct {
	ID        int64     `db:"id"`
	AlertID   int64     `db:"alert_id"`
	Kind      string    `db:"kind"`
	ActorID   *int64    `db:"actor_id"`
	Ref       string    `db:"ref"`
	CommitSHA string    `db:"commit_sha"`
	Detail    string    `db:"detail"`
	CreatedAt time.Time `db:"created_at"`
}

// ActorID 0 means no user.
type SecretSighting struct {
	CommitSHA  string
	FilePath   string
	Line       int
	Ref        string
	ActorID    int64
	Incomplete bool
	Detail     string
}

// In these a RepoID of 0 is the instance.
type SecretScanRule struct {
	ID          int64
	RepoID      int64
	Name        string
	Description string
	Expression  string
	TriedDigest string
	CreatedAt   time.Time
}

type SecretRuleMode struct {
	RepoID   int64
	RuleKey  string
	Mode     string
	Enforced bool
}

type SecretScanPath struct {
	RepoID int64
	Glob   string
	Mode   string
}

type SecretRecheck struct {
	Pending bool
	Closed  int
	// Nil before the first one.
	FinishedAt *time.Time
}
