package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestTopicAndActivityPagersSayHowManyPages(t *testing.T) {
	if got := view.PageCount(41, 20); got != 3 {
		t.Errorf("PageCount(41, 20) = %d, want 3", got)
	}
	if got := view.PageCount(0, 20); got != 0 {
		t.Errorf("an empty list has no pages, got %d", got)
	}
	activity := render(t, pages.Activity(view.ActivityData{
		Username: "a", Events: []model.Event{{ID: 1, EventType: "push", ActorName: "a", CreatedAt: time.Now()}}, Filter: "all", Page: 1, HasMore: true, NextURL: "?page=2", TotalPages: 3,
		ScopeCounts: map[string]int{"all": 25},
	}))
	if !strings.Contains(activity, "Page 1 of 3") {
		t.Errorf("activity pager should show the total")
	}
}
