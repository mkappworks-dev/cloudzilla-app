package fragments

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestExploreSubnav_TabsAndActive(t *testing.T) {
	for active, label := range map[string]string{"repositories": "Repositories", "gists": "Gists"} {
		var buf bytes.Buffer
		if err := ExploreSubnav(view.ExploreSubnavInfo{Active: active}).Render(context.Background(), &buf); err != nil {
			t.Fatalf("render: %v", err)
		}
		out := buf.String()
		if !strings.Contains(out, `href="/explore"`) || !strings.Contains(out, `href="/gists"`) {
			t.Errorf("%s: expected links to /explore and /gists", active)
		}
		if got := strings.Count(out, `aria-current="page"`); got != 1 {
			t.Fatalf("%s: %d current tabs, want 1", active, got)
		}
		cur := out[strings.Index(out, `aria-current="page"`):]
		if !strings.Contains(cur[:strings.Index(cur, "</a>")], label) {
			t.Errorf("active %q should mark the %q tab", active, label)
		}
	}
}
