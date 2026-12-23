package pages

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var tags = regexp.MustCompile(`<[^>]*>`)

func TestStackEventEntry(t *testing.T) {
	const from, to = "a1b2c3d4e5", "9f8e7d6c5b"
	for event, tc := range map[string]struct {
		detail model.StackEventDetail
		want   string
	}{
		model.PullEventStacked:      {model.StackEventDetail{Parent: 340}, "daisy stacked this on #340"},
		model.PullEventUnstacked:    {model.StackEventDetail{}, "This left its stack"},
		model.PullEventBaseChanged:  {model.StackEventDetail{Parent: 340, ParentMerged: true, From: "scopes", To: "main"}, "daisy merged #340 and changed the base from scopes to main"},
		model.PullEventRestacked:    {model.StackEventDetail{From: from, To: to, Onto: "main", Commits: 3, ApprovalsKept: true}, "Restacked 3 commits onto main a1b2c3d → 9f8e7d6 · approvals kept, diff unchanged"},
		model.PullEventNeedsRestack: {model.StackEventDetail{Onto: "main", Reason: "conflict in a.go"}, "Needs restack: it couldn't be replayed onto main (conflict in a.go)"},
	} {
		var b bytes.Buffer
		ev := model.PullEvent{Type: event, ActorName: "daisy", Detail: tc.detail.Encode()}
		if err := stackEventEntry(ev, "/acme/app").Render(context.Background(), &b); err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(strings.Join(strings.Fields(tags.ReplaceAllString(b.String(), "")), " "), "&#39;", "'")
		if !strings.HasPrefix(text, tc.want) {
			t.Errorf("%s = %q, want %q", event, text, tc.want)
		}
	}
}
