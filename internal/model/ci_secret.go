package model

import "time"

// CISecret is a repo or organization secret (RepoID or OrgID is zero). The sealed value stays in the store; no field here can hold the plaintext.
type CISecret struct {
	ID            int64
	RepoID        int64
	OrgID         int64
	Name          string
	CreatedBy     *int64
	CreatedByName string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}
