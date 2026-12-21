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

func TestIssueNew_AppliedTemplateChipIsMarkedAndCarriedOnSubmit(t *testing.T) {
	out := render(t, pages.IssueNew(view.IssueNewData{
		Owner: "alice", RepoName: "r", ShowForm: true,
		Templates:        []service.IssueTemplate{{Slug: "bug", Name: "Bug report"}, {Slug: "feature", Name: "Feature request"}},
		TemplateConfig:   service.IssueTemplateConfig{BlankIssuesEnabled: true},
		SelectedTemplate: "bug",
	}))
	if n := strings.Count(out, `aria-current="true"`); n != 1 {
		t.Fatalf("want one applied template, got %d", n)
	}
	bug := out[strings.Index(out, `href="?template=bug"`):]
	if !strings.HasPrefix(bug[:strings.Index(bug, ">")], `href="?template=bug" aria-current="true"`) {
		t.Errorf("the Bug report chip should be the applied one: %s", bug[:200])
	}
	if !strings.Contains(out, `name="template" value="bug"`) {
		t.Error("the form should carry the applied template so a failed submit keeps it marked")
	}

	blank := render(t, pages.IssueNew(view.IssueNewData{
		Owner: "alice", RepoName: "r", ShowForm: true,
		Templates:      []service.IssueTemplate{{Slug: "bug", Name: "Bug report"}},
		TemplateConfig: service.IssueTemplateConfig{BlankIssuesEnabled: true},
	}))
	if !strings.Contains(blank, `href="?blank=1" title="Start from an empty body" aria-current="true"`) {
		t.Error("with no template applied, Blank issue is the marked chip")
	}
}

func TestIssueNew_TemplateChipsCanAskBeforeDroppingEdits(t *testing.T) {
	data := view.IssueNewData{
		Owner: "alice", RepoName: "r", ShowForm: true,
		Templates:        []service.IssueTemplate{{Slug: "bug", Name: "Bug report"}, {Slug: "feature", Name: "Feature request"}},
		SelectedTemplate: "bug",
	}
	out := render(t, pages.IssueNew(data))
	for _, want := range []string{"/static/issue-new.js", "data-template-chip", `data-confirm-title="Switch to Feature request?"`} {
		if !strings.Contains(out, want) {
			t.Errorf("form is missing %s", want)
		}
	}
	if strings.Contains(out, "data-edited") {
		t.Error("a fresh form counts as edited")
	}
	data.Error = "title is required"
	if !strings.Contains(render(t, pages.IssueNew(data)), "data-edited") {
		t.Error("a form sent back with the typed text must count as edited")
	}
}
