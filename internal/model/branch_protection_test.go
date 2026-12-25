package model

import (
	"slices"
	"testing"
)

func TestStringSlice_ReadsBackWhatItWrote(t *testing.T) {
	for _, want := range []StringSlice{{}, {"ci/build"}, {"ci/unit tests", "ci/test (1.27, linux)"}, {`a"b`, `c\d`, "{e}", ""}} {
		v, err := want.Value()
		if err != nil {
			t.Fatal(err)
		}
		var got StringSlice
		if err := got.Scan(v); err != nil || !slices.Equal(got, want) {
			t.Errorf("Scan(%v) = %q, %v; want %q", v, got, err, want)
		}
	}
}

func TestStringSlice_ReadsUnquotedElements(t *testing.T) {
	var got StringSlice
	if err := got.Scan(`{ci/build,"ci/unit tests"}`); err != nil || !slices.Equal(got, StringSlice{"ci/build", "ci/unit tests"}) {
		t.Errorf("got %q, %v", got, err)
	}
}
