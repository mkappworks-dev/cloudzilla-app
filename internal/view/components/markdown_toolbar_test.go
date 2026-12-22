package components

import (
	"strings"
	"testing"
)

func TestMarkdownToolbarMoreMenuHoldsWhatDoesNotFit(t *testing.T) {
	out := render(t, MarkdownEditor("body", "body", "", "Leave a comment", 6))
	bar, menu, ok := strings.Cut(out, `id="body-more"`)
	if !ok || !strings.Contains(bar, `popovertarget="body-more"`) {
		t.Fatal("the More button does not open the menu")
	}
	for _, tool := range mdTools {
		attr := `data-md-action="` + tool.action + `"`
		if !strings.Contains(bar, attr) {
			t.Errorf("%s is missing from the toolbar", tool.action)
		}
		if got, want := strings.Contains(menu, attr), tool.tier != mdToolAlways; got != want {
			t.Errorf("%s in the More menu = %v, want %v", tool.action, got, want)
		}
	}
	if !strings.Contains(menu, "data-saved-replies-toggle") {
		t.Error("saved replies are missing from the More menu")
	}
	assertHas(t, bar, "data-md-attach")
}
