package view

import (
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view/timefmt"
)

type MirrorBanner struct {
	RemoteURL   string
	RemoteLabel string
	// SyncedAgo is "" before the first sync.
	SyncedAgo string
	Failed    bool
	Error     string
	NextTry   string
	// SyncURL is "" when the viewer can't sync; SettingsURL when they can't manage.
	SyncURL     string
	SettingsURL string
}

// Never holds the token, only whether one is stored.
type MirrorSettings struct {
	RemoteURL, AuthUsername string
	HasToken                bool
	Intervals               []IntervalOption
	LastSynced, NextSync    string
	Failing                 bool
	LastError               string
	APIURL, SyncURL         string
}

func MirrorRemoteLabel(remote string) string {
	label := remote
	if i := strings.Index(label, "://"); i >= 0 {
		label = label[i+3:]
	}
	return strings.TrimSuffix(label, ".git")
}

func Ago(t time.Time) string {
	d := time.Since(t)
	if d < time.Minute {
		return "just now"
	}
	return timefmt.Span(d) + " ago"
}

func In(t time.Time) string { return timefmt.In(t) }

func Span(d time.Duration) string { return timefmt.Span(d) }
