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

func TestBadgeVariants_Look(t *testing.T) {
	looks := map[BadgeVariant]string{
		BadgeSuccess:     "bg-success/15 text-success border-success/30",
		BadgeDone:        "text-[hsl(270_60%_50%)] dark:text-[hsl(270_70%_70%)] bg-[hsl(270_70%_50%/0.15)] border-[hsl(270_70%_50%/0.30)]",
		BadgeDestructive: "bg-destructive/15 text-destructive border-destructive/30",
		BadgeWarning:     "bg-warning/15 text-warning border-warning/30",
		BadgeChanged:     "bg-blue-700/85 text-white dark:bg-blue-300/90 dark:text-blue-950 border-transparent",
		BadgeNew:         "bg-primary/80 text-primary-foreground border-transparent",
		BadgeNeutral:     "bg-foreground/8 text-foreground/75 border-foreground/15",
		BadgeOutline:     "border-foreground/25 text-foreground",
	}
	for variant, look := range looks {
		if out := renderHTML(t, Badge(variant)); !strings.Contains(out, "h-[22px] px-2 text-xs "+look+`"`) {
			t.Errorf("%s: %s", variant, out)
		}
		if out := renderHTML(t, SmallBadge(variant)); !strings.Contains(out, "h-[18px] px-1.5 text-[10px] "+look+`"`) {
			t.Errorf("small %s: %s", variant, out)
		}
	}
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
		if out := renderHTML(t, IssueStateBadge(tt.state, tt.reason)); !strings.Contains(out, badgeVariantClass(tt.variant)) {
			t.Errorf("%s/%s is not %s: %s", tt.state, tt.reason, tt.variant, out)
		}
	}
}

func TestPriorityBadge_Variants(t *testing.T) {
	for priority, variant := range map[string]BadgeVariant{"P0": BadgeDestructive, "P1": BadgeWarning, "P2": BadgeNeutral, "P3": BadgeOutline} {
		if out := renderHTML(t, PriorityBadge(priority)); !strings.Contains(out, badgeVariantClass(variant)) {
			t.Errorf("%s is not %s: %s", priority, variant, out)
		}
	}
}
