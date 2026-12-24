package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestMilestoneDetail_CompleteMilestoneOffersClose(t *testing.T) {
	data := view.MilestoneDetailData{
		Owner: "o", RepoName: "r", CanWrite: true, Tab: "issues", State: "closed", Page: 1, TotalPages: 1,
		Milestone:        model.Milestone{Number: 3, Title: "v1", State: "open"},
		IssueClosedCount: 1,
	}
	out := render(t, pages.MilestoneDetail(data))
	if !strings.Contains(out, "All done") || strings.Count(out, `name="action" value="close"`) != 2 {
		t.Errorf("a complete open milestone should say All done with its own Close: %s", out)
	}

	data.IssueOpenCount = 1
	if out := render(t, pages.MilestoneDetail(data)); strings.Contains(out, "All done") {
		t.Error("a milestone with open work is not done")
	}
	data.IssueOpenCount, data.Milestone.State = 0, "closed"
	if out := render(t, pages.MilestoneDetail(data)); strings.Contains(out, "All done") {
		t.Error("a closed milestone needs no Close prompt")
	}
}

func TestMilestones_RowMenuHoldsEditAndClose(t *testing.T) {
	out := render(t, pages.Milestones(view.MilestonesData{
		Owner: "o", RepoName: "r", CanWrite: true,
		OpenMilestones:   []model.Milestone{{Number: 1, Title: "v1", State: "open", ClosedCount: 2}},
		ClosedMilestones: []model.Milestone{{Number: 2, Title: "v0", State: "closed"}},
	}))
	for _, want := range []string{`href="/o/r/milestones/1?edit=1"`, "Close milestone", "Reopen milestone", `name="return" value="list"`, "Ready to close", "relative z-10 has-[[aria-expanded=true]]:z-30"} {
		if !strings.Contains(out, want) {
			t.Errorf("milestone list is missing %q", want)
		}
	}
}

func TestMilestones_ClosedRowDimsOnlyItsTitle(t *testing.T) {
	out := render(t, pages.Milestones(view.MilestonesData{
		Owner: "o", RepoName: "r",
		ClosedMilestones: []model.Milestone{{Number: 2, Title: "v0", State: "closed", OpenCount: 3, ClosedCount: 1}},
	}))
	if strings.Contains(out, "opacity-70") {
		t.Error("a closed row fades its open count along with its title")
	}
	for _, want := range []string{"line-through text-muted-foreground", "25% · 1 closed · 3 open"} {
		if !strings.Contains(out, want) {
			t.Errorf("closed milestone row is missing %q", want)
		}
	}
}

func TestMilestones_RowDescriptionIsPlainText(t *testing.T) {
	out := render(t, pages.Milestones(view.MilestonesData{
		Owner: "o", RepoName: "r",
		OpenMilestones: []model.Milestone{{Number: 1, Title: "v1", State: "open", Description: "**Past its date**, see [the plan](/x)"}},
	}))
	if !strings.Contains(out, ">Past its date, see the plan</p>") {
		t.Error("the milestone row shows Markdown syntax")
	}
}

func TestMilestones_RowSaysItsDate(t *testing.T) {
	past, future := time.Date(2020, 5, 5, 0, 0, 0, 0, time.UTC), time.Date(2990, 6, 6, 0, 0, 0, 0, time.UTC)
	row := func(m model.Milestone) string {
		data := view.MilestonesData{Owner: "o", RepoName: "r", OpenMilestones: []model.Milestone{m}}
		if m.State == "closed" {
			data.OpenMilestones, data.ClosedMilestones = nil, data.OpenMilestones
		}
		out := render(t, pages.Milestones(data))
		return out[strings.Index(out, "<ol"):strings.Index(out, "</ol>")]
	}
	for name, tc := range map[string]struct {
		m            model.Milestone
		want, absent []string
	}{
		"overdue": {model.Milestone{State: "open", DueDate: &past}, []string{"Overdue", "May 5, 2020", "No issues or pull requests"}, []string{"progressbar", "Actions for"}},
		"due":     {model.Milestone{State: "open", DueDate: &future, OpenCount: 1}, []string{"Due ", "Jun 6, 2990", "progressbar"}, []string{"Overdue"}},
		"no date": {model.Milestone{State: "open"}, []string{"No due date"}, []string{"<time"}},
		"closed":  {model.Milestone{State: "closed", DueDate: &past, ClosedAt: &future}, []string{"Closed ", "Jun 6, 2990"}, []string{"Overdue", "May 5, 2020"}},
	} {
		out := row(tc.m)
		for _, w := range tc.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: missing %q in %s", name, w, out)
			}
		}
		for _, w := range tc.absent {
			if strings.Contains(out, w) {
				t.Errorf("%s: unexpected %q in %s", name, w, out)
			}
		}
	}
}

func TestProjects_EmptyBoardSaysSoAndAReaderHasNoMenu(t *testing.T) {
	board := service.ProjectListView{}
	board.ID, board.Name = 4, "Roadmap"
	out := render(t, pages.Projects(view.ProjectsData{Owner: "o", RepoName: "r", OpenCount: 1, StateFilter: "open", Items: []service.ProjectListView{board}}))
	if !strings.Contains(out, "No items") || strings.Contains(out, "progressbar") {
		t.Error("a board with no cards says so instead of drawing an empty bar")
	}
	if strings.Contains(out, "Actions for project") {
		t.Error("a reader sees no menu")
	}
}
