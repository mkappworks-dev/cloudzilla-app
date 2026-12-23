package model

import "time"

type ConversationCounts struct {
	Total            int
	Unresolved       int
	UnresolvedOnCode int
	LastCommentAt    time.Time
}
