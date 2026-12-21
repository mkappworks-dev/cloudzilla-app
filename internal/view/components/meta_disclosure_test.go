package components

import (
	"strings"
	"testing"
)

func TestMetaSummaryNamesWhatIsSetAndCountsTheRest(t *testing.T) {
	who, labels, milestone := MetaGroup{Empty: "No assignees"}, MetaGroup{Empty: "No labels"}, MetaGroup{Empty: "No milestone"}
	if got := MetaSummary(who, labels, milestone); got != "None set" {
		t.Errorf("nothing set: %q", got)
	}
	who.Value = MetaNames([]string{"ada", "bo", "cy"})
	if got := MetaSummary(who, labels, milestone); got != "ada, bo +1 · 2 not set" {
		t.Errorf("one set: %q", got)
	}
	labels.Value = "bug"
	if got := MetaSummary(who, labels, milestone); got != "ada, bo +1 · bug · No milestone" {
		t.Errorf("all but one set: %q", got)
	}
}

func TestIssueListRowKeepsTheLockInTheTitle(t *testing.T) {
	out := render(t, IssueListRow(IssueListRowData{Title: "Secret plan", Private: true}))
	title, _, _ := strings.Cut(out[strings.Index(out, "<p "):], "</p>")
	if !strings.Contains(title, `aria-label="Private"`) || !strings.Contains(title, "Secret plan") {
		t.Errorf("the lock is not inside the title: %s", title)
	}
}
