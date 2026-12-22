package view

import "time"

type AdminMirrorsData struct {
	BasePage
	Mirrors     []AdminMirrorRow
	SyncEnabled bool
}

// The upstream credentials are left out on purpose.
type AdminMirrorRow struct {
	Owner, Repo         string
	RemoteURL           string
	Interval            time.Duration
	LastSyncAt          *time.Time
	LastSuccessAt       *time.Time
	NextSyncAt          time.Time
	LastError           string
	ConsecutiveFailures int
	Syncing             bool
}
