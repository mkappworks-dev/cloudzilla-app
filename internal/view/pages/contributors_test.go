package pages_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestContributors_NoLineChangesShowsDash(t *testing.T) {
	data := view.ContributorsData{Repo: &model.Repository{Name: "widgets", OwnerName: "ada"}, Rows: []service.ContributorWithTimeline{
		{Username: "modeonly", Commits: 1, Timeline: []int{1}},
		{Username: "adds", Commits: 2, Additions: 5, Timeline: []int{2}},
	}}
	var sb strings.Builder
	if err := pages.Contributors(data).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	if n := strings.Count(out, `aria-label="No line changes"`); n != 1 {
		t.Errorf("want one 'No line changes' dash, got %d", n)
	}
	if !strings.Contains(out, "+5") {
		t.Error("a contributor with additions lost its +N")
	}
}
