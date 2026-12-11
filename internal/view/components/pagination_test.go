package components

import (
	"context"
	"strings"
	"testing"
)

const (
	prevLink     = `<a href="/x?page=2"`
	nextLink     = `<a href="/x?page=4"`
	prevDisabled = `aria-disabled="true">← Previous</span>`
	nextDisabled = `aria-disabled="true">Next →</span>`
)

func TestPager(t *testing.T) {
	cases := []struct {
		name          string
		page, total   int
		prev, next    string
		want, notWant []string
	}{
		{"known total", 3, 9, "/x?page=2", "/x?page=4", []string{"Page 3 of 9", prevLink, nextLink, `aria-label="Pagination"`}, []string{"aria-disabled"}},
		{"unknown total", 3, 0, "/x?page=2", "/x?page=4", []string{"Page 3<", prevLink, nextLink}, []string{" of ", "aria-disabled"}},
		{"first page", 1, 5, "", "/x?page=4", []string{"Page 1 of 5", prevDisabled, nextLink}, []string{nextDisabled}},
		{"last page", 5, 5, "/x?page=2", "", []string{"Page 5 of 5", prevLink, nextDisabled}, []string{prevDisabled}},
		{"unknown total, last page", 4, 0, "/x?page=2", "", []string{"Page 4<", prevLink, nextDisabled}, nil},
		{"single known page", 1, 1, "", "", nil, []string{"<nav", "Page"}},
		{"single unknown page", 1, 0, "", "", nil, []string{"<nav", "Page"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := renderString(t, context.Background(), Pager(tc.page, tc.total, tc.prev, tc.next))
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("want %q in %s", w, out)
				}
			}
			for _, w := range tc.notWant {
				if strings.Contains(out, w) {
					t.Errorf("unexpected %q in %s", w, out)
				}
			}
			if tc.want == nil && strings.TrimSpace(out) != "" {
				t.Errorf("want nothing, got %s", out)
			}
		})
	}
}
