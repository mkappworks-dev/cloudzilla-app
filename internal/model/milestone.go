package model

import "time"

// Milestone represents an issue/PR milestone with a due date and progress tracking.
type Milestone struct {
	ID          int64      `db:"id"          json:"id"`
	RepoID      int64      `db:"repo_id"     json:"repo_id"`
	Number      int        `db:"number"      json:"number"`
	Title       string     `db:"title"       json:"title"`
	Description string     `db:"description" json:"description"`
	State       string     `db:"state"       json:"state"`
	DueDate     *time.Time `db:"due_date"    json:"due_date,omitempty"`
	ClosedAt    *time.Time `db:"closed_at"   json:"closed_at,omitempty"`
	CreatedAt   time.Time  `db:"created_at"  json:"created_at"`
	UpdatedAt   time.Time  `db:"updated_at"  json:"updated_at"`
	OpenCount   int        `db:"-"           json:"open_count"`
	ClosedCount int        `db:"-"           json:"closed_count"`
}

// Overdue reports whether an open milestone's due day has passed by now, both taken in UTC.
func (m Milestone) Overdue(now time.Time) bool {
	if m.State != "open" || m.DueDate == nil {
		return false
	}
	due := m.DueDate.UTC()
	return now.UTC().After(time.Date(due.Year(), due.Month(), due.Day()+1, 0, 0, 0, 0, time.UTC))
}
