package model

import "time"

// ClosedAt is nil while the board is open.
type Project struct {
	ID          int64      `db:"id"          json:"id"`
	RepoID      int64      `db:"repo_id"     json:"repo_id"`
	Name        string     `db:"name"        json:"name"`
	Description string     `db:"description" json:"description"`
	CreatedAt   time.Time  `db:"created_at"  json:"created_at"`
	UpdatedAt   time.Time  `db:"updated_at"  json:"updated_at"`
	ClosedAt    *time.Time `db:"closed_at"   json:"closed_at,omitempty"`
}

type ProjectColumn struct {
	ID        int64     `db:"id"         json:"id"`
	ProjectID int64     `db:"project_id" json:"project_id"`
	Name      string    `db:"name"       json:"name"`
	Position  int       `db:"position"   json:"position"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
}

// IssueID and PullID are mutually exclusive, and a card with neither needs a Title (DB CHECK). Note holds the
// description.
type ProjectCard struct {
	ID        int64      `db:"id"          json:"id"`
	ColumnID  int64      `db:"column_id"   json:"column_id"`
	IssueID   *int64     `db:"issue_id"    json:"issue_id,omitempty"`
	PullID    *int64     `db:"pull_id"     json:"pull_id,omitempty"`
	Title     string     `db:"title"       json:"title"`
	Note      string     `db:"note"        json:"note"`
	DueDate   *time.Time `db:"due_date"    json:"due_date,omitempty"`
	Position  int        `db:"position"    json:"position"`
	CreatedAt time.Time  `db:"created_at"  json:"created_at"`

	// Populated via JOIN, not stored columns.
	IssueTitle       string `db:"issue_title"  json:"issue_title,omitempty"`
	IssueNumber      int    `db:"issue_number" json:"issue_number,omitempty"`
	IssueState       string `db:"issue_state"  json:"issue_state,omitempty"`
	IssueCloseReason string `db:"issue_close_reason" json:"issue_close_reason,omitempty"`
	PullTitle        string `db:"pull_title"   json:"pull_title,omitempty"`
	PullNumber       int    `db:"pull_number"  json:"pull_number,omitempty"`
	PullState        string `db:"pull_state"   json:"pull_state,omitempty"`

	// Marks a card whose private issue the viewer may not see; its IssueTitle, IssueNumber, IssueState and
	// IssueCloseReason are then left empty.
	IssueHidden bool `db:"-" json:"issue_hidden,omitempty"`
}

type CardUser struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

// SetCardDetails replaces all of it.
type CardDetails struct {
	Title, Description string
	DueDate            *time.Time
	IssueID, PullID    *int64
	AssigneeIDs        []int64
	LabelIDs           []int64
}

// Set means the request named the field, even to clear it.
type Optional[T any] struct {
	Set   bool
	Value T
}

// Fields that are not Set keep their stored value.
type CardPatch struct {
	Title, Description Optional[string]
	DueDate            Optional[*time.Time]
	IssueID, PullID    Optional[*int64]
	AssigneeIDs        Optional[[]int64]
	LabelIDs           Optional[[]int64]
}

func (p CardPatch) Empty() bool {
	return !p.Title.Set && !p.Description.Set && !p.DueDate.Set && !p.IssueID.Set && !p.PullID.Set &&
		!p.AssigneeIDs.Set && !p.LabelIDs.Set
}

func (p CardPatch) Apply(d CardDetails) CardDetails {
	if p.Title.Set {
		d.Title = p.Title.Value
	}
	if p.Description.Set {
		d.Description = p.Description.Value
	}
	if p.DueDate.Set {
		d.DueDate = p.DueDate.Value
	}
	if p.IssueID.Set {
		d.IssueID = p.IssueID.Value
	}
	if p.PullID.Set {
		d.PullID = p.PullID.Value
	}
	if p.AssigneeIDs.Set {
		d.AssigneeIDs = p.AssigneeIDs.Value
	}
	if p.LabelIDs.Set {
		d.LabelIDs = p.LabelIDs.Value
	}
	return d
}

type CardTarget struct {
	ID     int64  `json:"id"`
	Kind   string `json:"kind"` // "issue" | "pull"
	Number int    `json:"number"`
	Title  string `json:"title"`
	State  string `json:"state"`
}
