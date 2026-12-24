package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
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

func TestHome_SignedOutHasNoPersonalSections(t *testing.T) {
	out := render(t, pages.Home(view.HomeData{PublicRepos: []model.Repository{{OwnerName: "acme", Name: "w"}}, TotalPublic: 1}))
	for _, bad := range []string{"To review", "Commit activity", `href="/repos"`} {
		if strings.Contains(out, bad) {
			t.Errorf("signed-out home contains %q", bad)
		}
	}
	if !strings.Contains(out, "Public repositories") {
		t.Error("signed-out home lacks its list heading")
	}
}

func TestHome_ATabThatFailedToLoadIsNotAllClear(t *testing.T) {
	out := render(t, pages.Home(view.HomeData{
		BasePage: view.BasePage{CurrentUser: &middleware.Claims{Username: "alice"}}, LoadWarnings: []string{"x"},
		Work: []view.HomeWorkTab{{ID: "review", Label: "To review", Unavailable: true, Empty: "No one is waiting."}},
	}))
	if strings.Contains(out, "all clear") || strings.Contains(out, "No one is waiting.") || !strings.Contains(out, "unavailable") {
		t.Error("a list that failed to load reads as empty")
	}
}
