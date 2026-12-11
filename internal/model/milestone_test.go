package model

import (
	"testing"
	"time"
)

func TestMilestoneOverdue(t *testing.T) {
	due := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		state string
		due   *time.Time
		now   time.Time
		want  bool
	}{
		{"open", &due, time.Date(2026, 12, 10, 23, 59, 0, 0, time.UTC), false},
		{"open", &due, time.Date(2026, 12, 11, 0, 0, 1, 0, time.UTC), true},
		{"closed", &due, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), false},
		{"open", nil, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), false},
	} {
		m := Milestone{State: tc.state, DueDate: tc.due}
		if got := m.Overdue(tc.now); got != tc.want {
			t.Errorf("%s due %v at %v: Overdue = %v, want %v", tc.state, tc.due, tc.now, got, tc.want)
		}
	}
}
