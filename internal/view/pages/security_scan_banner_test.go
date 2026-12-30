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
	cases := []struct {
		name           string
		data           view.SecretAlertsData
		want           string
		button, usable bool
	}{
		{"finished", view.SecretAlertsData{HistoryCheckedAt: time.Now(), CanScan: true}, checked, true, true},
		{"pending or running", view.SecretAlertsData{HistoryScanning: true, CanScan: true}, scanning, true, false},
		{"failed", view.SecretAlertsData{HistoryFailed: true, CanScan: true}, failed, true, true},
		{"left something out", view.SecretAlertsData{HistoryIncomplete: true, CanScan: true}, partial, true, true},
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
			_, form, button := strings.Cut(out, `action="/o/r/security/scan"`)
			form, _, _ = strings.Cut(form, "</form>")
			if button != c.button || button && strings.Contains(form, " disabled type=") == c.usable {
				t.Errorf("button = %v, want %v, usable = %v:\n%s", button, c.button, c.usable, form)
			}
		})
	}
}
