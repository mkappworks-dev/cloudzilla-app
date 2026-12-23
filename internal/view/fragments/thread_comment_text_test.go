package fragments

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestThreadCommentText_MarksAnAppliedSuggestion(t *testing.T) {
	now := time.Now()
	for _, applied := range []*time.Time{nil, &now} {
		var b strings.Builder
		c := view.RenderedLineComment{PullLineComment: model.PullLineComment{IsSuggestion: true, SuggestionBody: "x", AppliedAt: applied}}
		if err := ThreadCommentText(view.ConversationViewer{}, view.UnresolvedThreadItem{Comments: []view.RenderedLineComment{c}}, 0).Render(t.Context(), &b); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(b.String(), ">Applied<"); got != (applied != nil) {
			t.Errorf("applied %v: badge shown = %v", applied != nil, got)
		}
	}
}
