package view_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestDeleteCommentNote_SaysWhatElseGoes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		on     string
		first  bool
		others int
		want   string
	}{
		{"the only comment", "", true, 0, "ada’s comment is removed for everyone. It is the only one, so the conversation goes with it."},
		{"the first with replies", "", true, 2, "ada’s comment is removed for everyone. Its replies stay."},
		{"a reply", "", false, 2, "ada’s comment is removed for everyone."},
		{"on code", "a.go:3", true, 1, "ada’s comment on a.go:3 is removed for everyone. Its replies stay."},
	} {
		if got := view.DeleteCommentNote("ada", tc.on, tc.first, tc.others); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
