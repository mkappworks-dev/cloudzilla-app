package pages

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestGistFileStats_CountsLinesLikeABlob(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, content, want string
	}{
		{"empty", "", "0 lines · 0 B"},
		{"trailing newline", "package main\n\nfunc main() {}\n", "3 lines · 29 B"},
		{"no trailing newline", "a\nb", "2 lines · 3 B"},
		{"single line", "a\n", "1 line · 2 B"},
		{"blank lines only", "\n\n", "2 lines · 2 B"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := gistFileStats(tt.content); got != tt.want {
				t.Errorf("gistFileStats(%q) = %q, want %q", tt.content, got, tt.want)
			}
		})
	}
}

func TestGistLabel_PrefersDescriptionThenFirstFilename(t *testing.T) {
	t.Parallel()
	files := []model.GistFile{{Filename: "main.go"}, {Filename: "go.mod"}}
	if got := gistLabel(model.Gist{ID: "ABC", Description: "Retry helper"}, files); got != "Retry helper" {
		t.Errorf("description first: got %q", got)
	}
	if got := gistLabel(model.Gist{ID: "ABC"}, files); got != "main.go" {
		t.Errorf("first filename next: got %q", got)
	}
	if got := gistLabel(model.Gist{ID: "ABC"}, nil); got != "ABC" {
		t.Errorf("id as the last resort: got %q", got)
	}
}
