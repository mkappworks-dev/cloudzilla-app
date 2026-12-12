package view

// PushMirrorSettings is the settings page's push-mirror card. It never holds a
// token, only whether one is stored.
type PushMirrorSettings struct {
	APIURL  string
	Mirrors []PushMirrorRow
	// Intervals are the choices of the add dialog, with the instance default selected.
	Intervals []IntervalOption
	Limit     int
	// Disabled means mirror.enabled is off: nothing would sync, so adding and Sync now are hidden.
	Disabled bool
}

// AtLimit reports whether no more push mirrors can be added.
func (s PushMirrorSettings) AtLimit() bool { return len(s.Mirrors) >= s.Limit }

// PushMirrorRow is one push mirror as the card lists it.
type PushMirrorRow struct {
	ID                                   string
	RemoteURL, RemoteLabel, AuthUsername string
	HasToken, KeepDivergentRefs          bool
	SyncOnPush                           bool
	Intervals                            []IntervalOption
	IntervalLabel                        string
	LastSynced, NextSync                 string
	// Failing is a run of failed syncs; Note is the diverged-refs line of a sync that succeeded.
	Failing bool
	Error   string
	Note    string
	// Synced is true once a sync has succeeded.
	Synced  bool
	URL     string
	SyncURL string
}
