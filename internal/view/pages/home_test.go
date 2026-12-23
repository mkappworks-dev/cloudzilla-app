package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestHome_HeadsTheSignedInPageOverviewAndLinksTheProfile(t *testing.T) {
	out := render(t, pages.Home(view.HomeData{BasePage: view.BasePage{CurrentUser: &middleware.Claims{Username: "alice"}}}))
	_, main, _ := strings.Cut(out, "<main")
	for _, want := range []string{">Overview</h1>", `href="/alice"`, "View your profile"} {
		if !strings.Contains(main, want) {
			t.Errorf("home lacks %q", want)
		}
	}
}

func TestHome_SignedOutKeepsRepositoriesAndNoProfileLink(t *testing.T) {
	out := render(t, pages.Home(view.HomeData{}))
	if !strings.Contains(out, ">Repositories</h1>") {
		t.Error("signed-out home lost its heading")
	}
	if strings.Contains(out, "View your profile") {
		t.Error("signed-out home links to a profile")
	}
}
