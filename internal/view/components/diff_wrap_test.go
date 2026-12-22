package components

import (
	"os"
	"strings"
	"testing"
)

// The wrap rules, the script and the cells meet only through class names, so a rename in one breaks wrapping silently.
func TestDiffWrapClassesAreStyledAndScripted(t *testing.T) {
	css, err := os.ReadFile("../../../tailwind/input.css")
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile("../../../cmd/server/frontend/static/diff-wrap.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, class := range []string{"diff-code", "diff-text", "diff-join", "diff-indent"} {
		if !strings.Contains(string(css), "."+class) {
			t.Errorf("tailwind/input.css has no rule for .%s", class)
		}
		if !strings.Contains(string(js), class) {
			t.Errorf("diff-wrap.js doesn't use .%s", class)
		}
	}
}
