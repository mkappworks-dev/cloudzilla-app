package model

import (
	"encoding/json"
	"time"
)

type InviteList struct {
	ID     int64
	RepoID int64
	// Nil once the creator's account is deleted; administrators manage the list from then on.
	CreatedBy *int64
	CreatedAt time.Time
}

type PrivateBranch struct {
	ID        int64
	RepoID    int64
	Name      string
	ListID    int64
	CreatedBy *int64
	CreatedAt time.Time
	DeletedAt *time.Time
}

// PullLists says which Invite lists hide a pull request. A nil side is visible.
type PullLists struct {
	Head *int64
	Base *int64
}

// Hidden takes lists that were never read for hidden.
func (l *PullLists) Hidden() bool { return l == nil || l.Head != nil || l.Base != nil }

// HiddenFromBase reports whether people who see the base branch may not see the pull request.
func (l *PullLists) HiddenFromBase() bool {
	return l == nil || l.Head != nil && (l.Base == nil || *l.Head != *l.Base)
}

// MarshalJSON shows the API that a pull request is private, and not on which lists.
func (l *PullLists) MarshalJSON() ([]byte, error) { return json.Marshal(l.Hidden()) }

func (l *PullLists) UnmarshalJSON([]byte) error { return nil }
