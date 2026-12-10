package service

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestPaletteNumber(t *testing.T) {
	for q, want := range map[string]int{"351": 351, "0": 0, "-4": 0, "12a": 0, "fix": 0, "99999999999": 0} {
		if got := paletteNumber(q); got != want {
			t.Errorf("paletteNumber(%q) = %d, want %d", q, got, want)
		}
	}
}

func TestInterleaveIssues_AlternatesAndCaps(t *testing.T) {
	issues := []model.Issue{{Number: 1}, {Number: 2}, {Number: 3}}
	pulls := []model.PullRequest{{Number: 11}, {Number: 12}, {Number: 13}}
	got := interleaveIssues(issues, pulls, 5)
	var order []int
	for _, g := range got {
		order = append(order, g.Number)
	}
	want := []int{1, 11, 2, 12, 3}
	if len(order) != len(want) {
		t.Fatalf("got %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("got %v, want %v", order, want)
		}
	}
	if !got[1].Pull || got[0].Pull {
		t.Errorf("Pull flag wrong: %+v", got[:2])
	}
}
