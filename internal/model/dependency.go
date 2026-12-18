package model

import "time"

// RepoDependency represents a parsed package dependency from a repository manifest.
type RepoDependency struct {
	ID         int64  `db:"id"          json:"id"`
	RepoID     int64  `db:"repo_id"     json:"repo_id"`
	PackageMgr string `db:"package_mgr" json:"package_mgr"`
	Package    string `db:"package"     json:"package"`
	Version    string `db:"version"     json:"version"`
	IsDev      bool   `db:"is_dev"      json:"is_dev"`
	// Pinned is set from the manifest's original text when it names one exact release; Version may have lost the
	// operator that says otherwise.
	Pinned    bool      `db:"pinned"      json:"pinned"`
	UpdatedAt time.Time `db:"updated_at"  json:"updated_at"`
}

// DependencyScan records the commit a repository's dependency rows were read from.
type DependencyScan struct {
	RepoID    int64     `db:"repo_id"    json:"repo_id"`
	CommitSHA string    `db:"commit_sha" json:"commit_sha"`
	Branch    string    `db:"branch"     json:"branch"`
	ScannedAt time.Time `db:"scanned_at" json:"scanned_at"`
}
