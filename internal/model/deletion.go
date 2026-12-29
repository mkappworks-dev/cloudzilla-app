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
	AuthorID   int64
	AuthorName string
	Hidden     bool
	// AskedBy is whose request was waiting when the item was deleted, or 0.
	AskedBy int64
	// Pull is what the audit log keeps of a pull request, and nil until it is deleted.
	Pull *DeletedPull
}

type DeletionRequestState string

const (
	DeletionWaiting  DeletionRequestState = "waiting"
	DeletionDeclined DeletionRequestState = "declined"
)

const MaxDeletionTextLen = 500

// DeletionRequest is an author's wish to have an item deleted. There is one for each item at most.
type DeletionRequest struct {
	RepoID        int64
	Kind          string // A ThreadKind* value.
	Number        int
	RequestedBy   int64
	RequesterName string
	Reason        string
	State         DeletionRequestState
	Answer        string
	CreatedAt     time.Time
	Title         string // Set in the list of a repository only.
}

type DeletedPull struct {
	Merged      bool
	MergeCommit string // Empty for a merge from before it was recorded.
	Approvers   []string
}

// DeletionCleanup is the work a deletion leaves outside the database.
type DeletionCleanup struct {
	RepoID  int64    `json:"-"`
	Kind    string   `json:"-"`
	Number  int      `json:"-"`
	Objects []string `json:"objects,omitempty"`
	// Commits are the ones recorded for a pull request. What only they reach is forgotten.
	Commits []string `json:"commits,omitempty"`
}

// Empty is never true for a pull request, which has a ref of its own.
func (c DeletionCleanup) Empty() bool { return len(c.Objects) == 0 && c.Kind != ThreadKindPull }
