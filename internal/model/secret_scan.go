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

type SecretHistoryScan struct {
	// "pending", "running", "failed" or "done".
	State string
	// Whether a finished scan left something out.
	Incomplete bool
	// When the last run ended, which for a finished scan is when it finished.
	LastRun *time.Time
}

type SecretScanProgress struct {
	// Nil before the first commit.
	Next       *SecretScanPosition
	Incomplete bool
}

// SecretScanPosition is stored as JSON. Every commit that sorts before it by time and then hash is done.
type SecretScanPosition struct {
	Time   int64  `json:"time"`
	Commit string `json:"commit"`
	// The way to an entry inside the commit's tree: its index in each directory from the root down.
	Entries []int `json:"entries,omitempty"`
	// The directories read of this commit so far.
	Visits   int `json:"visits,omitempty"`
	Failures int `json:"failures,omitempty"`
	// Runs that began here and ended without recording anything, which is how a stopped process looks. The one under way
	// counts too.
	Crashes int `json:"crashes,omitempty"`
	// Like Crashes, but for runs that did not get as far as reading: listing the history comes first.
	ListCrashes int `json:"list_crashes,omitempty"`
}

type SecretRecheck struct {
	Pending    bool
	Closed     int
	FinishedAt *time.Time
}
