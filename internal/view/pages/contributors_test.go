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
	// The lines column and the phone row below the name each carry one; CSS shows one at a time.
	if n := strings.Count(out, `aria-label="No line changes"`); n != 2 {
		t.Errorf("want one 'No line changes' dash per layout, got %d", n)
	}
	if n := strings.Count(out, `<span class="text-success">+5</span>`); n != 2 {
		t.Errorf("want +5 in the lines column and the phone row, got %d", n)
	}
	if !strings.Contains(out, `<div class="sm:hidden mt-1.5`) {
		t.Error("no phone row under the contributor's name")
	}
	if !strings.Contains(out, "+5") {
		t.Error("a contributor with additions lost its +N")
	}
}
