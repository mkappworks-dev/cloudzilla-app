package fragments

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestReactionBar_SelectedReactionIsPressedAndOutlined(t *testing.T) {
	var buf bytes.Buffer
	reactions := []model.ReactionSummary{{Emoji: "+1", Count: 2, UserReacted: true}, {Emoji: "heart", Count: 1}}
	if err := ReactionBar("/r", "reactions-1", reactions, true).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	for _, want := range []string{`aria-pressed="true"`, `aria-pressed="false"`, "border-primary ring-1 ring-primary", `title="Add reaction"`, `React</summary>`} {
		if !strings.Contains(out, want) {
			t.Errorf("reaction bar missing %q", want)
		}
	}
}
