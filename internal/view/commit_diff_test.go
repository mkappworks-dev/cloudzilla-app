package view

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestCollapseByDefault(t *testing.T) {
	hunk := []service.DiffHunk{{Header: "@@"}}
	cases := []struct {
		name string
		f    service.FileDiff
		want bool
	}{
		{"at the threshold", service.FileDiff{Added: 300, Deleted: 100, Hunks: hunk}, false},
		{"one line over", service.FileDiff{Added: 300, Deleted: 101, Hunks: hunk}, true},
		{"binary never collapses", service.FileDiff{IsBinary: true, Added: 5000}, false},
		{"no hunks never collapses", service.FileDiff{Added: 5000}, false},
	}
	for _, c := range cases {
		if got := CollapseByDefault(c.f); got != c.want {
			t.Errorf("%s: CollapseByDefault = %v, want %v", c.name, got, c.want)
		}
	}
}
