package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestAdminMode_PageStatesTheSessionLength(t *testing.T) {
	page := func(ttl time.Duration) string {
		return render(t, pages.AdminMode(view.AdminModeData{TTL: ttl, Confirm: components.ConfirmFactors{Password: true}}))
	}
	if out := page(time.Hour); !strings.Contains(out, "for 1 hour.") {
		t.Errorf("the page should name the one-hour session: %s", out)
	}
	if out := page(90 * time.Minute); !strings.Contains(out, "for 2 hours.") {
		t.Errorf("a configured length should show: %s", out)
	}
	if out := page(0); !strings.Contains(out, "for a limited time.") {
		t.Errorf("an unknown length falls back to the old wording")
	}
}
