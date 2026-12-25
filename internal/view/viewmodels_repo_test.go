package view

import (
	"reflect"
	"testing"
)

func TestExpandLatestRelease(t *testing.T) {
	expanded := func(latest ...bool) []bool {
		rels := make([]ReleaseView, len(latest))
		for i, l := range latest {
			rels[i] = ReleaseView{IsLatest: l}
		}
		ExpandLatestRelease(rels)
		got := make([]bool, len(rels))
		for i, r := range rels {
			got[i] = r.Expanded
		}
		return got
	}
	if got := expanded(false, true, false); !reflect.DeepEqual(got, []bool{false, true, false}) {
		t.Errorf("with a latest release: %v", got)
	}
	if got := expanded(false, false); !reflect.DeepEqual(got, []bool{true, false}) {
		t.Errorf("drafts and pre-releases only: %v", got)
	}
	expanded()
}
