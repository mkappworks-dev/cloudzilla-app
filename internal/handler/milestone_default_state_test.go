package handler

import "testing"

func TestMilestoneDefaultState_FinishedTabOpensOnClosed(t *testing.T) {
	for _, c := range []struct {
		tab                       string
		iOpen, iClosed, pOpen, pC int
		want                      string
	}{
		{"issues", 0, 1, 0, 0, "closed"},
		{"issues", 1, 1, 0, 0, "open"},
		{"issues", 0, 0, 0, 0, "open"},
		{"pulls", 2, 0, 0, 3, "closed"},
		{"pulls", 0, 3, 1, 0, "open"},
	} {
		if got := milestoneDefaultState(c.tab, c.iOpen, c.iClosed, c.pOpen, c.pC); got != c.want {
			t.Errorf("%+v: got %s", c, got)
		}
	}
}
