package pages

import (
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestActivityDay_MatchesTheRelativeTimeOnTheRow(t *testing.T) {
	now := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		age  time.Duration
		want string
	}{
		{23 * time.Hour, "Today"},
		{24 * time.Hour, "Yesterday"},
		{48 * time.Hour, "Earlier this week"},
		{7 * 24 * time.Hour, "Older"},
	} {
		if got := activityDay(now.Add(-tc.age), now); got != tc.want {
			t.Errorf("activityDay(-%s) = %q, want %q", tc.age, got, tc.want)
		}
	}
}

func TestAttentionGroups_SplitAtThreeDaysAndFollowTheSort(t *testing.T) {
	old := service.AttentionItem{Title: "old", WaitingSince: time.Now().Add(-73 * time.Hour)}
	fresh := service.AttentionItem{Title: "fresh", WaitingSince: time.Now().Add(-71 * time.Hour)}

	for sortBy, want := range map[string][2]string{"overdue": {"old", "fresh"}, "oldest": {"old", "fresh"}, "newest": {"fresh", "old"}} {
		got := attentionGroups([]service.AttentionItem{fresh, old}, sortBy)
		if len(got) != 2 || got[0].Items[0].Title != want[0] || got[1].Items[0].Title != want[1] {
			t.Errorf("%s: groups = %+v, want %v", sortBy, got, want)
		}
	}
	if got := attentionGroups([]service.AttentionItem{fresh}, "overdue"); len(got) != 1 || got[0].Key != "recent" {
		t.Errorf("an empty group should not show: %+v", got)
	}
}
