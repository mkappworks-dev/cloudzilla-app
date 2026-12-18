package model

import "time"

// Advisory severities, worst first.
const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityModerate = "moderate"
	SeverityLow      = "low"
	SeverityUnknown  = "unknown"
)

// Advisory is one OSV vulnerability record.
type Advisory struct {
	ID          int64      `db:"id"           json:"id"`
	OSVID       string     `db:"osv_id"       json:"osv_id"`
	Summary     string     `db:"summary"      json:"summary"`
	Severity    string     `db:"severity"     json:"severity"`
	PublishedAt *time.Time `db:"published_at" json:"published_at,omitempty"`
	ModifiedAt  *time.Time `db:"modified_at"  json:"modified_at,omitempty"`
}

// AdvisoryAffected is one package an advisory affects, with the OSV ranges and versions that say which releases.
type AdvisoryAffected struct {
	ID         int64           `db:"id"          json:"id"`
	AdvisoryID int64           `db:"advisory_id" json:"advisory_id"`
	PackageMgr string          `db:"package_mgr" json:"package_mgr"`
	Package    string          `db:"package"     json:"package"`
	Ranges     []AdvisoryRange `db:"ranges"      json:"ranges"`
	Versions   []string        `db:"versions"    json:"versions"`
}

// AdvisoryRange is an OSV range of type SEMVER or ECOSYSTEM.
type AdvisoryRange struct {
	Type   string          `json:"type"`
	Events []AdvisoryEvent `json:"events"`
}

// AdvisoryEvent holds exactly one of its fields, as an OSV range event does.
type AdvisoryEvent struct {
	Introduced   string `json:"introduced,omitempty"`
	Fixed        string `json:"fixed,omitempty"`
	LastAffected string `json:"last_affected,omitempty"`
	Limit        string `json:"limit,omitempty"`
}

// AdvisoryDocument is an advisory with the affected entries of one sync.
type AdvisoryDocument struct {
	Advisory Advisory
	Affected []AdvisoryAffected
}

// AdvisoryFeed records the last sync of one package manager's advisories.
type AdvisoryFeed struct {
	PackageMgr    string    `db:"package_mgr"    json:"package_mgr"`
	SyncedAt      time.Time `db:"synced_at"      json:"synced_at"`
	AdvisoryCount int       `db:"advisory_count" json:"advisory_count"`
	Source        string    `db:"source"         json:"source"`
}

// AffectedAdvisory is an affected entry joined to its advisory, as matching reads it.
type AffectedAdvisory struct {
	Advisory Advisory
	Affected AdvisoryAffected
}

// PackageRef names one package of one package manager.
type PackageRef struct {
	PackageMgr string
	Package    string
}
