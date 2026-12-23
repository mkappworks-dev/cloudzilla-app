package pages

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

func TestIssueEventEntryMarksNotPlanned(t *testing.T) {
	ev := model.IssueEvent{Type: model.IssueEventClosed, ActorName: "ada", Reason: model.IssueCloseNotPlanned}
	got := renderPage(t, issueEventEntry("o", "r", ev))
	if !strings.Contains(got, "closed this as not planned") || !strings.Contains(got, "M5.6 5.6l12.8 12.8") || !strings.Contains(got, "bg-muted") {
		t.Errorf("not planned close event lacks verb, slash or muted icon:\n%s", got)
	}
	ev.Reason = model.IssueCloseCompleted
	got = renderPage(t, issueEventEntry("o", "r", ev))
	if strings.Contains(got, "M5.6 5.6l12.8 12.8") || !strings.Contains(got, components.DoneTextClass) || !strings.Contains(got, "closed this as completed") {
		t.Errorf("completed close event changed:\n%s", got)
	}
}
