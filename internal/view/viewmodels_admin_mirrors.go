package view

import "time"

// AdminMirrorsData is the view model for GET /admin/mirrors.
type AdminMirrorsData struct {
	BasePage
	Mirrors []AdminMirrorRow
	// SyncEnabled is mirror.enabled; when off, no mirror syncs.
	SyncEnabled bool
}

// AdminMirrorRow is one pull mirror. The upstream credentials are left out on purpose.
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
