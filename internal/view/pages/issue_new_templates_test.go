package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestIssueNew_ChooserShowsAbout(t *testing.T) {
	out := render(t, pages.IssueNew(view.IssueNewData{
		Owner:     "alice",
		RepoName:  "r",
		Templates: []service.IssueTemplate{{Slug: "bug", Name: "Bug report", About: "Something is broken"}, {Slug: "q", Name: "Question"}},
	}))
	for _, want := range []string{"Bug report", "Something is broken", "Question"} {
		if !strings.Contains(out, want) {
			t.Errorf("chooser is missing %q", want)
		}
	}
}

func TestIssueNew_PresetsStartSelected(t *testing.T) {
	out := render(t, pages.IssueNew(view.IssueNewData{
		Owner: "alice", RepoName: "r", ShowForm: true, CanWrite: true,
		Title:           "[BUG] ",
		Collaborators:   []string{"bob"},
		PresetAssignees: []string{"bob"},
		PresetLabels:    []string{"7"},
	}))
	for _, want := range []string{`assignees: [&#34;bob&#34;]`, `labels: [&#34;7&#34;]`, `value="[BUG] "`} {
		if !strings.Contains(out, want) {
			t.Errorf("form is missing %s", want)
		}
	}
	plain := render(t, pages.IssueNew(view.IssueNewData{Owner: "alice", RepoName: "r", ShowForm: true, CanWrite: true}))
	if !strings.Contains(plain, "assignees: [], labels: []") {
		t.Error("with no template the pickers must start empty, not null")
	}
}
