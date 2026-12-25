package model

import "time"

type PullLineComment struct {
	ID         int64  `db:"id"              json:"id"`
	PullID     int64  `db:"pull_id"         json:"pull_id"`
	RepoID     int64  `db:"repo_id"         json:"repo_id"`
	AuthorID   int64  `db:"author_id"       json:"author_id"`
	AuthorName string `db:"author_name"     json:"author_name"`
	ThreadID   int64  `db:"thread_id"       json:"thread_id"`
	Path       string `db:"path"            json:"path"`
	DiffSide   string `db:"diff_side"       json:"diff_side"`
	StartLine  int    `db:"start_line"      json:"start_line,omitempty"`
	Line       int    `db:"line"            json:"line"`
	// The blob the new thread's line number refers to; used only when the comment starts a thread.
	AnchorBlob     string     `db:"-"              json:"-"`
	Body           string     `db:"body"            json:"body"`
	IsSuggestion   bool       `db:"is_suggestion"   json:"is_suggestion"`
	SuggestionBody string     `db:"suggestion_body" json:"suggestion_body"`
	AppliedAt      *time.Time `db:"applied_at"  json:"applied_at,omitempty"`
	AppliedSHA     string     `db:"applied_sha" json:"applied_sha,omitempty"`
	AppliedBy      string     `db:"applied_by"  json:"applied_by,omitempty"`
	// PendingReviewID is set while only the author can see the comment; ReviewID once a review has published it.
	PendingReviewID *int64 `db:"pending_review_id" json:"pending_review_id,omitempty"`
	ReviewID        *int64 `db:"review_id"         json:"review_id,omitempty"`
	// Asks Create to add the comment to the author's pending review.
	StartPending  bool      `db:"-" json:"-"`
	ResolveThread bool      `db:"-" json:"-"`
	CreatedAt     time.Time `db:"created_at"      json:"created_at"`
	UpdatedAt     time.Time `db:"updated_at"      json:"updated_at"`

	// Where it was written, as login@host, also once claimed; empty in lists and for anything written here.
	ImportedAuthor string `db:"-" json:"imported_author,omitempty"`
}

func firstLine(startLine, line int) int {
	if startLine > 0 {
		return startLine
	}
	return line
}

func (c PullLineComment) FirstLine() int { return firstLine(c.StartLine, c.Line) }

func (c PullLineComment) IsPending() bool { return c.PendingReviewID != nil }
