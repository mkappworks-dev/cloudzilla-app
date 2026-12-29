package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestBlob_PhoneMenuCarriesTheActionsHiddenBelowSm(t *testing.T) {
	t.Parallel()
	out := renderPage(t, pages.Blob(view.BlobData{
		Path: "main.go", BlameURL: "/o/r/blame/main/main.go", EditURL: "/o/r/edit/main/main.go",
		CanEdit: true, CanDelete: true,
	}))
	menu := out[strings.Index(out, `aria-label="More actions"`):]
	menu = menu[:strings.Index(menu, "</header>")]
	for _, want := range []string{
		`href="/o/r/blame/main/main.go" role="menuitem"`,
		`href="/o/r/edit/main/main.go" role="menuitem"`,
		`role="separator"`,
		"document.getElementById(&#39;blob-delete-dialog&#39;).showModal()",
	} {
		if !strings.Contains(menu, want) {
			t.Errorf("menu missing %q in:\n%s", want, menu)
		}
	}
	if !strings.Contains(out, `<div class="sm:hidden">`) {
		t.Error("menu wrapper not sm:hidden")
	}
	toolbar := out[strings.Index(out, `id="blob-heading"`):strings.Index(out, `aria-label="More actions"`)]
	if n := strings.Count(toolbar, "max-sm:hidden"); n != 2 {
		t.Errorf("want Blame and the group of Edit and Delete max-sm:hidden in the toolbar, got %d", n)
	}
	if !strings.Contains(out, `aria-controls="file-tree"`) {
		t.Error("blob header missing the Files toggle")
	}
}

func TestBlob_PhoneMenuAbsentWithNothingToHide(t *testing.T) {
	t.Parallel()
	out := renderPage(t, pages.Blob(view.BlobData{Path: "a.bin", IsBinary: true}))
	if strings.Contains(out, `aria-label="More actions"`) {
		t.Error("binary read-only blob should have no More actions menu")
	}
}
