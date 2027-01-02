package layout_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/layout"
)

func renderBase(t *testing.T, base view.BasePage) string {
	t.Helper()
	var page strings.Builder
	if err := layout.Base(base, "Home").Render(context.Background(), &page); err != nil {
		t.Fatalf("render: %v", err)
	}
	return page.String()
}

func TestBase_HeaderSearchIsThePaletteButton(t *testing.T) {
	html := renderBase(t, view.BasePage{CurrentUser: &middleware.Claims{Username: "alice"}})
	for _, want := range []string{`data-palette-open`, `hidden md:flex`, `Search or jump to…`, `data-palette-mod`} {
		if !strings.Contains(html, want) {
			t.Errorf("header lacks %q", want)
		}
	}
	for _, gone := range []string{`id="topnav-search"`, `x-data="topnavSearch"`, `topnav-suggest`} {
		if strings.Contains(html, gone) {
			t.Errorf("header still has %q", gone)
		}
	}
	if n := strings.Count(html, `data-palette-open`); n != 2 {
		t.Errorf("palette opener rendered %d times, want 2", n)
	}
	if !strings.Contains(html, `data-palette-open aria-label="Search or jump to" aria-keyshortcuts="Control+K /" class="js-only md:hidden`) {
		t.Errorf("phones have no search icon")
	}
}

func TestBase_PaletteRendersOnce(t *testing.T) {
	html := renderBase(t, view.BasePage{CurrentUser: &middleware.Claims{UserID: 7, Username: "alice"}})
	if n := strings.Count(html, `id="command-palette"`); n != 1 {
		t.Errorf("palette dialogs = %d, want 1", n)
	}
	for _, want := range []string{`data-user-id="7"`, `data-title="Your issues"`, `data-title="Toggle theme"`, `data-palette-signout`, `/static/command-palette.js`} {
		if !strings.Contains(html, want) {
			t.Errorf("layout lacks %q", want)
		}
	}
	if strings.Contains(html, `data-title="New repository"`) {
		t.Errorf("palette pages offer creation")
	}
}

func TestBase_PaletteSignedOutHasNoUserID(t *testing.T) {
	html := renderBase(t, view.BasePage{RepoSubnav: &view.RepoSubnavInfo{OwnerName: "o", RepoName: "r"}})
	if strings.Contains(html, `data-user-id`) {
		t.Errorf("signed-out page exposes a user id")
	}
	for _, want := range []string{`data-owner="o"`, `data-repo="r"`, `data-visit-kind="repo"`} {
		if !strings.Contains(html, want) {
			t.Errorf("layout lacks %q", want)
		}
	}
}

func TestBase_PaletteSetupPendingHasNone(t *testing.T) {
	html := renderBase(t, view.BasePage{SetupPending: true})
	if strings.Contains(html, `id="command-palette"`) || strings.Contains(html, `data-palette-open`) {
		t.Errorf("setup-pending page renders the palette")
	}
}

func TestBase_PaletteSectionsStaySmall(t *testing.T) {
	const limit = 8 << 10
	html := renderBase(t, view.BasePage{
		CurrentUser: &middleware.Claims{UserID: 7, Username: "alice", IsSuperadmin: true},
		AdminMode:   &view.AdminModeInfo{}, CIEnabled: true, OwnerContext: "acme", OwnerIsOrg: true,
		RepoSubnav: &view.RepoSubnavInfo{OwnerName: "acme", RepoName: "app", CanWrite: true, CanManage: true, IsMirror: true},
	})
	_, rest, ok := strings.Cut(html, `data-palette-sections`)
	if !ok {
		t.Fatal("no palette sections")
	}
	sections, _, _ := strings.Cut(rest, "</dialog>")
	if len(sections) > limit {
		t.Errorf("palette sections take %d bytes of every page, limit %d", len(sections), limit)
	}
	t.Logf("%d bytes", len(sections))
}
