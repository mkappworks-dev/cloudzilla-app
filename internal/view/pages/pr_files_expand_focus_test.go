package pages

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

func TestDiffExpansion_FullExpansionTagsTheFirstRowForFocus(t *testing.T) {
	lines := []service.DiffLine{
		{Type: "ctx", Content: "line 4", OldNum: 4, NewNum: 4},
		{Type: "ctx", Content: "line 5", OldNum: 5, NewNum: 5},
	}
	for _, layout := range []string{"unified", "split"} {
		out := renderHTML(t, fragments.DiffExpansion(view.DiffExpansion{Layout: layout, Lines: lines, FocusKey: "expand:k:all"}))
		if n := strings.Count(out, `data-focus-key="expand:k:all"`); n != 1 {
			t.Errorf("%s: focus key on %d rows, want only the first", layout, n)
		}
		if first, key := strings.Index(out, "line 4"), strings.Index(out, "data-focus-key"); key < 0 || key > first {
			t.Errorf("%s: focus key isn't on the first revealed row:\n%s", layout, out)
		}
	}

	rest := view.DiffExpander{Endpoint: "/e", Layout: "unified", Path: "a.go", Blob: "b", Header: "@@ -9 +9 @@", Gap: view.DiffGap{From: 1, To: 3}}
	out := renderHTML(t, fragments.DiffExpansion(view.DiffExpansion{Layout: "unified", Above: &rest, Lines: lines}))
	if strings.Count(out, "data-focus-key") != 1 || !strings.Contains(out, `data-focus-key="`+rest.FocusKey("all")+`"`) {
		t.Errorf("partial expansion: want the focus key only on the remaining row's button:\n%s", out)
	}
}
