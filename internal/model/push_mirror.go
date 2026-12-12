package model

import "time"

// PushMirror copies a repo's branches and tags to a remote.
type PushMirror struct {
	ID           int64
	RepoID       int64
	RemoteURL    string
	AuthUsername string
	// AuthTokenEnc is the token sealed by secretbox; nil when there is none.
	AuthTokenEnc []byte
	// KeepDivergentRefs leaves a remote ref that isn't an ancestor of ours alone instead of overwriting it.
	KeepDivergentRefs   bool
	SyncOnPush          bool
	Interval            time.Duration
	NextSyncAt          time.Time
	LeaseUntil          *time.Time
	LastSyncAt          *time.Time
	LastSuccessAt       *time.Time
	LastError           string
	ConsecutiveFailures int
	CreatedBy           int64
	CreatedAt           time.Time
	UpdatedAt           time.Time

	// Set by lookups that join the repo, so a sync can find it on disk.
	OwnerName string
	RepoName  string
}
