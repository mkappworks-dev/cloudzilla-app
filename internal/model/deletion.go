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

// DeletableConversation is what a deletion needs to know of an item, and all the audit log keeps of it.
type DeletableConversation struct {
	ID         int64
	RepoID     int64
	Kind       string // A ThreadKind* value.
	Number     int
	Title      string
	AuthorName string
	Hidden     bool
}

// DeletionCleanup is the work a deletion leaves outside the database.
type DeletionCleanup struct {
	RepoID  int64    `json:"-"`
	Kind    string   `json:"-"`
	Number  int      `json:"-"`
	Objects []string `json:"objects,omitempty"`
}

func (c DeletionCleanup) Empty() bool { return len(c.Objects) == 0 }
