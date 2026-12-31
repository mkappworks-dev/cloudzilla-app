package components

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func renderHTML(t *testing.T, c templ.Component) string {
	t.Helper()
	var buf bytes.Buffer
	if err := c.Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestIssueStateBadge_Variants(t *testing.T) {
	for _, tt := range []struct {
		state, reason string
		variant       BadgeVariant
	}{
		{"open", "", BadgeSuccess},
		{"closed", "completed", BadgeDone},
		{"closed", "not_planned", BadgeNeutral},
	} {
		if out := renderHTML(t, IssueStateBadge(tt.state, tt.reason)); !strings.Contains(out, BadgeColorClass(tt.variant)) {
			t.Errorf("%s/%s is not %s: %s", tt.state, tt.reason, tt.variant, out)
		}
	}
}

func TestPriorityBadge_Variants(t *testing.T) {
	for priority, variant := range map[string]BadgeVariant{"P0": BadgeDestructive, "P1": BadgeWarning, "P2": BadgeNeutral, "P3": BadgeOutline} {
		if out := renderHTML(t, PriorityBadge(priority)); !strings.Contains(out, BadgeColorClass(variant)) {
			t.Errorf("%s is not %s: %s", priority, variant, out)
		}
	}
}
