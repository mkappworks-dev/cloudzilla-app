package model

import "time"

// Worst first.
const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityModerate = "moderate"
	SeverityLow      = "low"
	SeverityUnknown  = "unknown"
)

type Advisory struct {
	ID          int64      `db:"id"           json:"id"`
	OSVID       string     `db:"osv_id"       json:"osv_id"`
	Summary     string     `db:"summary"      json:"summary"`
	Severity    string     `db:"severity"     json:"severity"`
	PublishedAt *time.Time `db:"published_at" json:"published_at,omitempty"`
	ModifiedAt  *time.Time `db:"modified_at"  json:"modified_at,omitempty"`
}

type AdvisoryAffected struct {
	ID         int64           `db:"id"          json:"id"`
	AdvisoryID int64           `db:"advisory_id" json:"advisory_id"`
	PackageMgr string          `db:"package_mgr" json:"package_mgr"`
	Package    string          `db:"package"     json:"package"`
	Ranges     []AdvisoryRange `db:"ranges"      json:"ranges"`
	Versions   []string        `db:"versions"    json:"versions"`
}

// Type is SEMVER or ECOSYSTEM.
type AdvisoryRange struct {
	Type   string          `json:"type"`
	Events []AdvisoryEvent `json:"events"`
}

// Holds exactly one of its fields, as an OSV range event does.
type AdvisoryEvent struct {
	Introduced   string `json:"introduced,omitempty"`
	Fixed        string `json:"fixed,omitempty"`
	LastAffected string `json:"last_affected,omitempty"`
	Limit        string `json:"limit,omitempty"`
}

// Affected holds the entries of one sync.
type AdvisoryDocument struct {
	Advisory Advisory
	Affected []AdvisoryAffected
}

// The last sync of one package manager's advisories.
type AdvisoryFeed struct {
	PackageMgr    string    `db:"package_mgr"    json:"package_mgr"`
	SyncedAt      time.Time `db:"synced_at"      json:"synced_at"`
	AdvisoryCount int       `db:"advisory_count" json:"advisory_count"`
	Source        string    `db:"source"         json:"source"`
}

type AffectedAdvisory struct {
	Advisory Advisory
	Affected AdvisoryAffected
}

type PackageRef struct {
	PackageMgr string
	Package    string
}
