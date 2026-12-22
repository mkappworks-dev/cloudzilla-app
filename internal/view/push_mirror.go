package view

// Never holds a token, only whether one is stored.
type PushMirrorSettings struct {
	APIURL    string
	Mirrors   []PushMirrorRow
	Intervals []IntervalOption
	Limit     int
	Disabled  bool
}

func (s PushMirrorSettings) AtLimit() bool { return len(s.Mirrors) >= s.Limit }

type PushMirrorRow struct {
	ID                                   string
	RemoteURL, RemoteLabel, AuthUsername string
	HasToken, KeepDivergentRefs          bool
	SyncOnPush                           bool
	Intervals                            []IntervalOption
	IntervalLabel                        string
	LastSynced, NextSync                 string
	// Note is the diverged-refs line of a sync that succeeded, not an error.
	Failing bool
	Error   string
	Note    string
	Synced  bool
	URL     string
	SyncURL string
}
