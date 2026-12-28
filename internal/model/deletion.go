package model

import "time"

type DeletedConversation struct {
	RepoID    int64
	Kind      string // A ThreadKind* value.
	Number    int
	WasHidden bool
	DeletedBy string // Empty once the account is gone.
	DeletedAt time.Time
}
