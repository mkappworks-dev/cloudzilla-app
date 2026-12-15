package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestPulls_EmptyTabPointsAtTheStatesThatHoldPullRequests(t *testing.T) {
	out := renderPage(t, pages.Pulls(view.PullsData{
		Owner: "o", RepoName: "r", StateFilter: "open",
		OpenURL: "/o/r/pulls", DraftURL: "/o/r/pulls?state=draft", MergedURL: "/o/r/pulls?state=merged", ClosedURL: "/o/r/pulls?state=closed",
		DraftCount: 1, MergedCount: 3,
	}))
	for _, want := range []string{"No open pull requests.", `href="/o/r/pulls?state=draft"`, ">1 draft<", `href="/o/r/pulls?state=merged"`, ">3 merged<"} {
		if !strings.Contains(out, want) {
			t.Errorf("empty Open tab lacks %q", want)
		}
	}
	if strings.Contains(out, ">0 closed<") {
		t.Errorf("a state with none is not offered")
	}
}

func TestRepoTransfers_EmptyStateHasABreadcrumbAndAWayBack(t *testing.T) {
	out := renderPage(t, pages.RepoTransfers(view.RepoTransfersData{}))
	for _, want := range []string{`aria-label="Breadcrumb"`, `href="/repos"`, "Back to Repositories", "nothing moves until you accept"} {
		if !strings.Contains(out, want) {
			t.Errorf("empty transfers page lacks %q", want)
		}
	}
}

func TestMilestones_EmptyTabsSayWhatToDo(t *testing.T) {
	m := []model.Milestone{{Title: "v1"}}
	noneOpen := renderPage(t, pages.Milestones(view.MilestonesData{Owner: "o", RepoName: "r", CanWrite: true, ClosedMilestones: m}))
	if !strings.Contains(noneOpen, "No open milestones.") || !strings.Contains(noneOpen, `href="/o/r/milestones/new"`) {
		t.Errorf("an empty Open tab offers Create one to a writer: %s", noneOpen)
	}
	readOnly := renderPage(t, pages.Milestones(view.MilestonesData{Owner: "o", RepoName: "r", ClosedMilestones: m}))
	if strings.Contains(readOnly, "Create one") {
		t.Errorf("a reader cannot create a milestone")
	}
	noneClosed := renderPage(t, pages.Milestones(view.MilestonesData{Owner: "o", RepoName: "r", OpenMilestones: m}))
	if !strings.Contains(noneClosed, "No closed milestones. A milestone you close moves here.") {
		t.Errorf("an empty Closed tab says where closed milestones go")
	}
}

func TestRepoFork_NamesTheSourceAndShowsVisibilityAsABadge(t *testing.T) {
	out := renderPage(t, pages.RepoFork(view.RepoForkData{SourceOwner: "ada", SourceName: "engine", Private: true, Owners: []view.ForkOwner{{Name: "grace"}}}))
	for _, want := range []string{`aria-label="Breadcrumb"`, `href="/ada/engine"`, ">Fork<", ">Private<"} {
		if !strings.Contains(out, want) {
			t.Errorf("fork page lacks %q", want)
		}
	}
}
