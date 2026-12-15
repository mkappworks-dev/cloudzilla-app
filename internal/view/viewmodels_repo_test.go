package view

import (
	"reflect"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestExpandRecentReleases_OpensDraftsAndTheNewestThreePublished(t *testing.T) {
	kinds := []bool{false, true, false, false, false, true, false, false}
	rels := make([]ReleaseView, len(kinds))
	for i, draft := range kinds {
		rels[i] = ReleaseView{Release: model.Release{IsDraft: draft}}
	}

	ExpandRecentReleases(rels)

	got := make([]bool, len(rels))
	for i, r := range rels {
		got[i] = r.Expanded
	}
	want := []bool{true, true, true, true, false, true, false, false}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expanded = %v, want %v", got, want)
	}
}
