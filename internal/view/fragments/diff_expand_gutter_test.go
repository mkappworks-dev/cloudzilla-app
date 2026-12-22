package fragments

import "testing"

// The chevrons share the line-number gutter, which is two columns in a unified diff but one below sm.
func TestGutterWidth_FitsTheGutterAtEveryWidth(t *testing.T) {
	for _, tc := range []struct {
		layout  string
		buttons int
		want    string
	}{
		{"unified", 1, "w-24 max-sm:w-12"},
		{"unified", 2, "w-12 max-sm:w-6"},
		{"split", 1, "w-14"},
		{"split", 2, "w-7"},
	} {
		if got := gutterWidth(tc.layout, tc.buttons); got != tc.want {
			t.Errorf("gutterWidth(%q, %d) = %q, want %q", tc.layout, tc.buttons, got, tc.want)
		}
	}
}
