package pages_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestSecurityAlerts_HistoryScanStates(t *testing.T) {
	const scanning, failed, partial, checked = "Scanning existing history", "stopped on an error", "History scan incomplete", "history was last checked"
	const ended = `The last scan ended <time datetime="2026-11-03T10:00:00Z">`
	lastRun := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name           string
		data           view.SecretAlertsData
		want           string
		button, usable bool
	}{
		{"finished", view.SecretAlertsData{HistoryCheckedAt: time.Now(), CanScan: true}, checked, true, true},
		{"pending or running", view.SecretAlertsData{HistoryScanning: true, CanScan: true}, scanning, true, false},
		{"failed", view.SecretAlertsData{HistoryFailed: true, CanScan: true}, failed, true, true},
		{"left something out", view.SecretAlertsData{HistoryIncomplete: true, HistoryCheckedAt: lastRun, CanScan: true}, partial, true, true},
		{"somebody who cannot start one", view.SecretAlertsData{HistoryIncomplete: true}, partial, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var sb strings.Builder
			c.data.State, c.data.ScanURL = "open", "/o/r/security/scan"
			if err := pages.SecurityAlerts(c.data).Render(context.Background(), &sb); err != nil {
				t.Fatal(err)
			}
			out := sb.String()
			for _, text := range []string{scanning, failed, partial, checked} {
				if got := strings.Contains(out, text); got != (text == c.want) {
					t.Errorf("%q shown = %v", text, got)
				}
			}
			if got := strings.Contains(out, ended); got != (c.data.HistoryIncomplete && !c.data.HistoryCheckedAt.IsZero()) {
				t.Errorf("the date of an incomplete scan shown = %v", got)
			}
			_, form, button := strings.Cut(out, `hx-post="/o/r/security/scan"`)
			form, _, _ = strings.Cut(form, "</form>")
			if button != c.button || button && strings.Contains(form, " disabled type=") == c.usable {
				t.Errorf("button = %v, want %v, usable = %v:\n%s", button, c.button, c.usable, form)
			}
			if button && !strings.Contains(form, `data-toast="History scan queued"`) {
				t.Errorf("no confirmation:\n%s", form)
			}
		})
	}
}
