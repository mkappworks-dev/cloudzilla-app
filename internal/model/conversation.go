package model

import "time"

type ConversationCounts struct {
	Total            int
	Unresolved       int
	UnresolvedOnCode int
	LastCommentAt    time.Time
	New              int
	FirstVisit       bool
}

type ConversationReads struct {
	ViewerID int64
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
