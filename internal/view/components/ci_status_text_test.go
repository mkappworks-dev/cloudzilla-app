package components

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// Colour and glyph alone must never carry a CI state: each icon names it in text or an accessible name.
func TestStatusIcon_NamesEveryState(t *testing.T) {
	for state, want := range map[model.CommitStatusState]string{
		model.CommitStatusSuccess: "Success",
		model.CommitStatusFailure: "Failure",
		model.CommitStatusError:   "Error",
		model.CommitStatusPending: "Pending",
	} {
		out := renderToString(t, StatusIcon(state))
		if !strings.Contains(out, `<span class="sr-only">`+want+`:</span>`) {
			t.Errorf("%s: no sr-only text in %s", state, out)
		}
		if !strings.Contains(out, `aria-hidden="true"`) {
			t.Errorf("%s: glyph not hidden from screen readers in %s", state, out)
		}
	}
}

func TestRunStatusIcon_HasAccessibleNameAndTitle(t *testing.T) {
	for _, status := range []string{"queued", "waiting", "running", "success", "failure", "cancelled", "skipped", "pending", "error", ""} {
		label := RunStatusLabel(status)
		out := renderToString(t, RunStatusIcon(status))
		for _, want := range []string{`role="img"`, `aria-label="` + label + `"`, "<title>" + label + "</title>"} {
			if !strings.Contains(out, want) {
				t.Errorf("%q: missing %q in %s", status, want, out)
			}
		}
	}
}

func TestCommitCIBadge_LinkIsNamedByTheState(t *testing.T) {
	for state, label := range map[string]string{"success": "Succeeded", "failure": "Failed", "cancelled": "Cancelled", "running": "Running"} {
		out := renderToString(t, CommitCIBadge(CIBadge{State: state, Href: "/o/r/actions/runs/1"}, 14))
		if !strings.Contains(out, `<a href="/o/r/actions/runs/1"`) || !strings.Contains(out, `aria-label="`+label+`"`) {
			t.Errorf("%s: link has no %q name in %s", state, label, out)
		}
	}
	if out := renderToString(t, CommitCIBadge(CIBadge{}, 14)); out != "" {
		t.Errorf("zero badge rendered %q", out)
	}
}

func TestChecksList_StatesHaveText(t *testing.T) {
	for state, label := range map[string]string{"success": "Succeeded", "failure": "Failed", "error": "Failed", "pending": "Running", "": "Skipped"} {
		out := renderToString(t, ChecksList([]CheckRow{{Context: "ci/x", State: state}}))
		if !strings.Contains(out, `<span class="sr-only">`+label+`</span>`) {
			t.Errorf("%q: no sr-only %q in %s", state, label, out)
		}
	}
}
