package view

import (
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view/timefmt"
)

// MirrorBanner is the strip a pull mirror's repo page opens with.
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

// MirrorSettings is the settings page's pull-mirror section. It never
// holds the token, only whether one is stored.
type MirrorSettings struct {
	RemoteURL, AuthUsername string
	HasToken                bool
	Intervals               []IntervalOption
	LastSynced, NextSync    string
	Failing                 bool
	LastError               string
	APIURL, SyncURL         string
}

// MirrorRemoteLabel shows a remote URL without its scheme or .git suffix.
func MirrorRemoteLabel(remote string) string {
	label := remote
	if i := strings.Index(label, "://"); i >= 0 {
		label = label[i+3:]
	}
	return strings.TrimSuffix(label, ".git")
}

// Ago is t relative to now in its largest unit, rounded: "5 minutes ago".
func Ago(t time.Time) string {
	d := time.Since(t)
	if d < time.Minute {
		return "just now"
	}
	return timefmt.Span(d) + " ago"
}

// In is a future t relative to now: "in 6 hours".
func In(t time.Time) string { return timefmt.In(t) }

// Span is a duration in words: "1 hour", "40 minutes".
func Span(d time.Duration) string { return timefmt.Span(d) }
