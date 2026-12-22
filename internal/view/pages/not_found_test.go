package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestNotFound_SaysItOnceAndOffersSearch(t *testing.T) {
	out := render(t, pages.NotFound(view.BasePage{}))
	main := out[strings.Index(out, "<main"):strings.Index(out, "</main>")]
	if n := strings.Count(main, "404") + strings.Count(strings.ToLower(main), "not found"); n != 2 {
		t.Errorf("want one code and one heading, got %d: %s", n, main)
	}
	for _, want := range []string{`action="/search"`, `name="q"`, `href="/"`} {
		if !strings.Contains(main, want) {
			t.Errorf("not-found page lacks %s", want)
		}
	}
}
