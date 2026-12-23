package model

import "time"

type ConversationCounts struct {
	Total            int
	Unresolved       int
	UnresolvedOnCode int
	LastCommentAt    time.Time
	// New counts the comments the viewer has not seen.
	New int
	// FirstVisit is set until the viewer's browser records that they opened the pull request.
	FirstVisit bool
}

// ConversationReads is what a viewer has seen of a pull request. Its rule must match CommentStore.CountConversations.
type ConversationReads struct {
	ViewerID int64
	// Since is their first visit, or the pull request's creation for its author; zero before a first visit.
	Since    time.Time
	Comments map[int64]time.Time
	Threads  map[int64]time.Time
}

func (r ConversationReads) IsNew(authorID int64, at, seen time.Time) bool {
	if seen.IsZero() {
		seen = r.Since
	}
	return authorID != r.ViewerID && !seen.IsZero() && at.After(seen)
}
