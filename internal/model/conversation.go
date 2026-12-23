package model

import "time"

// ConversationCounts covers a pull request's general comments, review summaries and threads with a published comment.
type ConversationCounts struct {
	Total            int
	Unresolved       int
	UnresolvedOnCode int
	// LastCommentAt is zero without a comment.
	LastCommentAt time.Time
}
