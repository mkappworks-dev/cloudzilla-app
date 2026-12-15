package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func TestAccountPullTime_NamesTheMomentTheSortShows(t *testing.T) {
	now := time.Now()
	pr := store.PullListItem{CreatedAt: now.Add(-3 * 24 * time.Hour), UpdatedAt: now.Add(-11 * time.Minute)}
	if got := accountPullTime("", pr); !strings.HasPrefix(got, "opened ") || strings.Contains(got, "minutes") {
		t.Errorf("newest first shows the opening: %q", got)
	}
	if got := accountPullTime("updated", pr); !strings.HasPrefix(got, "updated ") || !strings.Contains(got, "11 minutes") {
		t.Errorf("sorted by update shows the update: %q", got)
	}
}
