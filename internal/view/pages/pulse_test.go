package pages

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestHasActivity(t *testing.T) {
	t.Parallel()
	cases := []struct {
		chart []int
		want  bool
	}{
		{nil, false},
		{[]int{0, 0, 0, 0, 0}, false},
		{[]int{0, 0, 2, 0, 0}, true},
	}
	for _, c := range cases {
		if got := hasActivity(c.chart); got != c.want {
			t.Errorf("hasActivity(%v) = %v, want %v", c.chart, got, c.want)
		}
	}
}

func TestPulse_EveryFigureNamesTheSamePeriod(t *testing.T) {
	t.Parallel()
	var sb strings.Builder
	err := Pulse(view.PulseData{
		Owner: "ada", RepoName: "widgets",
		Since:         time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC),
		Until:         time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC),
		CommitsWeekly: []int{1, 0, 0, 2, 0}, IssuesWeekly: []int{0, 1, 0, 0, 0}, PullsWeekly: []int{0, 0, 1, 0, 0},
		Contributors: []service.ContributorWithTimeline{{Username: "ada", Commits: 3}},
	}).Render(context.Background(), &sb)
	if err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	// The heading, three cards, three chart labels (attribute and title) and the contributor list.
	if n := strings.Count(out, "Nov 23 – Dec 22, 2026"); n != 11 {
		t.Errorf("period stated %d times, want 11", n)
	}
	for _, bad := range []string{"last 30 days", "last 5 weeks", "all time"} {
		if strings.Contains(out, bad) {
			t.Errorf("a figure still covers %q", bad)
		}
	}
}
