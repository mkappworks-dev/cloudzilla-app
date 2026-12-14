package components

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func TestSelect_OneChevronOneStyleAndOverridesFromCallers(t *testing.T) {
	var buf bytes.Buffer
	c := Select(templ.Attributes{"name": "n", "class": "h-8 text-[13px]", "wrapper": "w-40", "disabled": true})
	if err := c.Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"<svg", "bg-field", "h-8", "text-[13px]", `class="relative w-40"`, `name="n"`, "disabled"} {
		if !strings.Contains(out, want) {
			t.Errorf("select lacks %q: %s", want, out)
		}
	}
	if strings.Contains(out, "h-9") || strings.Contains(out, "wrapper=") {
		t.Errorf("a caller's height replaces the default, and wrapper isn't an attribute: %s", out)
	}
}
