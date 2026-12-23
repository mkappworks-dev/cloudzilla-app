package model

import "time"

type Comment struct {
	ID      int64  `db:"id"          json:"id"`
	RepoID  int64  `db:"repo_id"     json:"repo_id"`
	IssueID *int64 `db:"issue_id"    json:"issue_id"`
	PullID  *int64 `db:"pull_id"     json:"pull_id"`
	// ParentID is the first comment of the conversation, never another reply.
	ParentID *int64 `db:"parent_id" json:"parent_id,omitempty"`
	// ReviewID and ReviewState, the verdict given with it, are set on a review's summary.
	ReviewID    *int64        `db:"review_id" json:"review_id,omitempty"`
	ReviewState PRReviewState `db:"review_state" json:"review_state,omitempty"`
	// The resolution is that of the conversation the comment starts; a reply has none.
	ResolvedByID   *int64     `db:"resolved_by_id" json:"resolved_by_id,omitempty"`
	ResolvedByName string     `db:"resolved_by_name" json:"resolved_by_name,omitempty"`
	ResolvedAt     *time.Time `db:"resolved_at" json:"resolved_at,omitempty"`
	AuthorID       int64      `db:"author_id"   json:"author_id"`
	AuthorName     string     `db:"author_name" json:"author_name,omitempty"`
	Body           string     `db:"body"        json:"body"`
	DeletedAt      *time.Time `db:"deleted_at" json:"deleted_at,omitempty"`
	CreatedAt      time.Time  `db:"created_at"  json:"created_at"`
	UpdatedAt      time.Time  `db:"updated_at"  json:"updated_at"`
}

func (c Comment) IsReviewSummary() bool { return c.ReviewState != "" }

// SummaryOf reports whether c is the summary r stands on. A later review by the same person keeps the row's ID and
// moves its date, which leaves c a summary of its own.
func (c Comment) SummaryOf(r PullReview) bool {
	return c.ReviewID != nil && *c.ReviewID == r.ID && c.CreatedAt.Equal(r.Date())
}
