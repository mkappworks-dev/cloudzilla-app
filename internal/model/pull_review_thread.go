package model

import "time"

type PullReviewThread struct {
	ID       int64  `db:"id"              json:"id"`
	PullID   int64  `db:"pull_id"         json:"pull_id"`
	RepoID   int64  `db:"repo_id"         json:"repo_id"`
	Path     string `db:"path"            json:"path"`
	DiffSide string `db:"diff_side"       json:"diff_side"`
	// StartLine is 0 unless the thread covers several lines, StartLine to Line.
	StartLine      int        `db:"start_line"      json:"start_line,omitempty"`
	Line           int        `db:"line"            json:"line"`
	AnchorBlob     string     `db:"anchor_blob"     json:"-"`
	StartedByID    int64      `db:"started_by_id"   json:"started_by_id"`
	StartedByName  string     `db:"started_by_name" json:"started_by_name"`
	OutdatedAt     *time.Time `db:"outdated_at" json:"outdated_at,omitempty"`
	ResolvedByID   *int64     `db:"resolved_by_id"   json:"resolved_by_id,omitempty"`
	ResolvedByName string     `db:"resolved_by_name" json:"resolved_by_name,omitempty"`
	ResolvedAt     *time.Time `db:"resolved_at"      json:"resolved_at,omitempty"`
	CreatedAt      time.Time  `db:"created_at"       json:"created_at"`
}

func (t PullReviewThread) FirstLine() int { return firstLine(t.StartLine, t.Line) }

func (t PullReviewThread) Resolved() bool { return t.ResolvedAt != nil }
