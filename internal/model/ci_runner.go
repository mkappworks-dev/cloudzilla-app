package model

import "time"

const (
	RunnerScopeInstance     = "instance"
	RunnerScopeRepository   = "repository"
	RunnerScopeOrganization = "organization"
)

type CIRunner struct {
	ID            int64      `db:"id"`
	Scope         string     `db:"scope"`
	RepoID        *int64     `db:"repo_id"`
	OrgID         *int64     `db:"org_id"`
	Name          string     `db:"name"`
	Labels        []string   `db:"labels"`
	Version       string     `db:"version"`
	Protocol      int        `db:"protocol"`
	LastContactAt *time.Time `db:"last_contact_at"`
	RevokedAt     *time.Time `db:"revoked_at"`
	CreatedBy     *int64     `db:"created_by"`
	CreatedAt     time.Time  `db:"created_at"`
}

type CIRegistrationToken struct {
	ID        int64      `db:"id"`
	Scope     string     `db:"scope"`
	RepoID    *int64     `db:"repo_id"`
	OrgID     *int64     `db:"org_id"`
	CreatedBy *int64     `db:"created_by"`
	CreatedAt time.Time  `db:"created_at"`
	ExpiresAt time.Time  `db:"expires_at"`
	UsedAt    *time.Time `db:"used_at"`
}

type CIRunnerJob struct {
	RunnerID  int64
	JobName   string
	RunNumber int
	Owner     string
	Repo      string
}
