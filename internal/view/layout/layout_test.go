package layout_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/assets"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/layout"
)

func TestBase_ReferencesAssetsByContentHash(t *testing.T) {
	set, err := assets.New(fstest.MapFS{
		"static/favicon.svg":     {Data: []byte("<svg/>")},
		"static/main.css":        {Data: []byte("body{color:red}")},
		"static/code-themes.css": {Data: []byte(".hl{color:blue}")},
		"static/mermaid.min.js":  {Data: []byte("mermaid")},
		"htmx.min.js":            {Data: []byte("htmx")},
		"alpine.min.js":          {Data: []byte("alpine")},
	})
	if err != nil {
		t.Fatalf("assets.New: %v", err)
	}
	assets.SetDefault(set)
	t.Cleanup(func() { assets.SetDefault(nil) })

	var page strings.Builder
	if err := layout.Base(view.BasePage{}, "Home").Render(context.Background(), &page); err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{
		`href="/static/favicon.svg?v=d4dc56669143034f"`,
		`href="/static/main.css?v=15c42ab7768d955e"`,
		`href="/static/code-themes.css?v=b276a8a300dfde39"`,
		`src="/htmx.min.js?v=dc476210dea6474d"`,
		`src="/alpine.min.js?v=54c5b3dd459d5ef7"`,
		`data-mermaid-src="/static/mermaid.min.js?v=0fbccedd61528383"`,
	} {
		if !strings.Contains(page.String(), want) {
			t.Errorf("layout lacks %s", want)
		}
	}
}

func TestBase_UserMenuLinksAdminForSuperadminOnly(t *testing.T) {
	const adminMenuItem = `href="/admin/settings" role="menuitem"`
	for _, tc := range []struct {
		name       string
		superadmin bool
	}{
		{"superadmin", true},
		{"user", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := view.BasePage{CurrentUser: &middleware.Claims{Username: "alice", IsSuperadmin: tc.superadmin}}
			var page strings.Builder
			if err := layout.Base(base, "Home").Render(context.Background(), &page); err != nil {
				t.Fatalf("render: %v", err)
			}
			if got := strings.Contains(page.String(), adminMenuItem); got != tc.superadmin {
				t.Errorf("user menu links admin = %v, want %v", got, tc.superadmin)
			}
		})
	}
}

func TestBase_HelpLinksPointUpstream(t *testing.T) {
	base := view.BasePage{CurrentUser: &middleware.Claims{Username: "alice"}}
	var page strings.Builder
	if err := layout.Base(base, "Home").Render(context.Background(), &page); err != nil {
		t.Fatalf("render: %v", err)
	}
	html := page.String()
	for _, dead := range []string{`href="/docs"`, `href="/api"`, `href="/changelog"`, `href="/status"`} {
		if strings.Contains(html, dead) {
			t.Errorf("layout links %s, which has no route", dead)
		}
	}
	for _, want := range []string{
		`href="https://github.com/mkappworks-dev/cloudzilla-app/tree/main/docs"`,
		`href="https://github.com/mkappworks-dev/cloudzilla-app/blob/main/docs/api-reference.md"`,
		`href="https://github.com/mkappworks-dev/cloudzilla-app/blob/main/CHANGELOG.md"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("layout lacks %s", want)
		}
	}
}

func TestBase_FooterShowsBuildVersion(t *testing.T) {
	prev := view.Version()
	view.SetVersion("v9.9.9")
	t.Cleanup(func() { view.SetVersion(prev) })

	var page strings.Builder
	if err := layout.Base(view.BasePage{}, "Home").Render(context.Background(), &page); err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(page.String(), "cloudzilla / v9.9.9</p>") {
		t.Errorf("footer lacks the build version v9.9.9")
	}
	if strings.Contains(page.String(), "systems normal") {
		t.Errorf("footer claims a system status nothing measures")
	}
}

func switcherPage(t *testing.T, n int) string {
	t.Helper()
	base := view.BasePage{
		CurrentUser: &middleware.Claims{Username: "alice"},
		RepoSubnav:  &view.RepoSubnavInfo{OwnerName: "alice", RepoName: "r0"},
	}
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("org%03d", i)
		base.UserOrgs = append(base.UserOrgs, view.OrgEntry{Org: model.Organization{Name: name}, Role: model.OrgRoleMember})
		repo := fmt.Sprintf("r%03d", i)
		base.RepoSwitcher = append(base.RepoSwitcher, view.RepoRef{Name: repo, Path: "/alice/" + repo})
	}
	var page strings.Builder
	if err := layout.Base(base, "Home").Render(context.Background(), &page); err != nil {
		t.Fatalf("render: %v", err)
	}
	return page.String()
}

func TestBase_SwitchersWithinLimitHaveNoFilterAndHideNothing(t *testing.T) {
	html := switcherPage(t, 8)
	if strings.Contains(html, "data-switcher-filter") {
		t.Errorf("a list of 8 got a filter field")
	}
	for _, want := range []string{`href="/org007"`, `href="/alice/r007"`, "Your organizations", "All repositories"} {
		if !strings.Contains(html, want) {
			t.Errorf("layout lacks %q", want)
		}
	}
	if strings.Contains(html, "whitespace-nowrap hidden") {
		t.Errorf("an entry within the limit is hidden")
	}
}

func TestBase_SwitchersOverLimitFilterAndHideOverflow(t *testing.T) {
	html := switcherPage(t, 12)
	if got := strings.Count(html, "data-switcher-filter"); got != 2 {
		t.Errorf("filter fields = %d, want 2", got)
	}
	for _, name := range []string{"/org000", "/org007", "/alice/r000", "/alice/r007", "/org008", "/org011", "/alice/r008", "/alice/r011"} {
		if !strings.Contains(html, `href="`+name+`"`) {
			t.Errorf("entry %s is not rendered", name)
		}
	}
	if got := strings.Count(html, "whitespace-nowrap hidden"); got != 8 {
		t.Errorf("hidden entries = %d, want 8 (4 orgs + 4 repos)", got)
	}
	for _, want := range []string{
		"View all 12 organizations", "View all 12 repositories", `data-base="/alice?tab=repositories"`,
		"No organizations match", "No repositories match",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("layout lacks %q", want)
		}
	}
}

func TestBase_RepoSwitcherCountsBeyondTheLoadedNames(t *testing.T) {
	base := view.BasePage{
		CurrentUser:       &middleware.Claims{Username: "alice"},
		RepoSubnav:        &view.RepoSubnavInfo{OwnerName: "alice", RepoName: "r0"},
		RepoSwitcherTotal: 1200,
	}
	for i := 0; i < view.SwitcherRenderCap; i++ {
		repo := fmt.Sprintf("r%03d", i)
		base.RepoSwitcher = append(base.RepoSwitcher, view.RepoRef{Name: repo, Path: "/alice/" + repo})
	}
	var page strings.Builder
	if err := layout.Base(base, "Home").Render(context.Background(), &page); err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(page.String(), "View all 1200 repositories") {
		t.Errorf("switcher link does not count the repos past the loaded names")
	}
}

func TestBase_SwitchersCapRenderedEntries(t *testing.T) {
	html := switcherPage(t, 600)
	if !strings.Contains(html, `href="/alice/r499"`) || strings.Contains(html, `href="/alice/r500"`) {
		t.Errorf("repository list is not capped at 500")
	}
	if !strings.Contains(html, `href="/org499"`) || strings.Contains(html, `href="/org500"`) {
		t.Errorf("organization list is not capped at 500")
	}
	if !strings.Contains(html, "View all 600 repositories") {
		t.Errorf("view-all link lacks the full count")
	}
}

func TestBase_UserMenuAvatarUsesSharedInitials(t *testing.T) {
	base := view.BasePage{CurrentUser: &middleware.Claims{Username: "siteadmin"}}
	var page strings.Builder
	if err := layout.Base(base, "Home").Render(context.Background(), &page); err != nil {
		t.Fatalf("render: %v", err)
	}
	html := page.String()
	trigger := html[strings.Index(html, `aria-label="User menu for siteadmin"`):]
	trigger = trigger[:strings.Index(trigger, "</button>")]
	if !strings.Contains(trigger, ">S</span>") {
		t.Errorf("user menu avatar should show S, got %s", trigger)
	}
}

func TestBase_BellBadgeCapsAt99(t *testing.T) {
	for _, tc := range []struct {
		unread    int
		badge     string
		ariaLabel string
	}{
		{99, ">99</span>", `aria-label="Notifications, 99 unread"`},
		{100, ">99+</span>", `aria-label="Notifications, 99+ unread"`},
		{1492, ">99+</span>", `aria-label="Notifications, 99+ unread"`},
	} {
		t.Run(fmt.Sprint(tc.unread), func(t *testing.T) {
			base := view.BasePage{CurrentUser: &middleware.Claims{Username: "alice"}, UnreadNotifCount: tc.unread}
			var page strings.Builder
			if err := layout.Base(base, "Home").Render(context.Background(), &page); err != nil {
				t.Fatalf("render: %v", err)
			}
			html := page.String()
			bell := html[strings.Index(html, `<a href="/notifications"`):]
			bell = bell[:strings.Index(bell, "</a>")]
			for _, want := range []string{tc.badge, tc.ariaLabel} {
				if !strings.Contains(bell, want) {
					t.Errorf("bell lacks %s: %s", want, bell)
				}
			}
		})
	}
}

func TestBase_CreateMenuOnlyForSignedInUsers(t *testing.T) {
	const trigger = `aria-label="Create new…"`
	for _, tc := range []struct {
		name string
		base view.BasePage
		want bool
	}{
		{"anonymous", view.BasePage{}, false},
		{"setup pending", view.BasePage{CurrentUser: &middleware.Claims{Username: "alice"}, SetupPending: true}, false},
		{"signed in", view.BasePage{CurrentUser: &middleware.Claims{Username: "alice"}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var page strings.Builder
			if err := layout.Base(tc.base, "Home").Render(context.Background(), &page); err != nil {
				t.Fatalf("render: %v", err)
			}
			html := page.String()
			if got := strings.Contains(html, trigger); got != tc.want {
				t.Errorf("create menu present = %v, want %v", got, tc.want)
			}
			if tc.want && !strings.Contains(html, `href="/gists/new"`) {
				t.Errorf("menu lacks the New gist link")
			}
		})
	}
}

func TestBase_AdminModeBannerShowsExpiryAndTimeLeft(t *testing.T) {
	expires := time.Now().Add(2*time.Hour + 10*time.Minute)
	var page strings.Builder
	base := view.BasePage{AdminMode: &view.AdminModeInfo{ExpiresAt: expires}}
	if err := layout.Base(base, "Home").Render(context.Background(), &page); err != nil {
		t.Fatalf("render: %v", err)
	}
	want := expires.UTC().Format("15:04") + " UTC</time> (in 2 hours)"
	if !strings.Contains(page.String(), want) {
		t.Errorf("banner lacks %q", want)
	}
}

func TestBase_UserMenuCarriesExploreAndCreateForPhones(t *testing.T) {
	html := renderBase(t, view.BasePage{
		CurrentUser: &middleware.Claims{Username: "alice"},
		RepoSubnav:  &view.RepoSubnavInfo{OwnerName: "alice", RepoName: "r", AllowIssues: true},
	})
	menu := html[strings.Index(html, `aria-label="User menu for alice"`):]
	for _, want := range []string{
		`href="/explore" role="menuitem" x-on:click="open = false" class="flex items-center gap-2 px-2 py-1.5 rounded-xs hover:bg-accent hover:text-accent-foreground focus:bg-accent focus:text-accent-foreground focus:outline-hidden lg:hidden"`,
		`<div class="sm:hidden">`,
		`href="/alice/r/issues/new"`,
	} {
		if !strings.Contains(menu, want) {
			t.Errorf("user menu lacks %q", want)
		}
	}
}

func TestBase_ShortcutsDialogAndSetting(t *testing.T) {
	alice := &middleware.Claims{Username: "alice"}
	on := renderBase(t, view.BasePage{CurrentUser: alice})
	for _, want := range []string{`id="shortcuts-dialog"`, `data-shortcut-when="[data-shortcut-list]"`, `href="/settings#keyboard"`, "/static/shortcuts.js"} {
		if !strings.Contains(on, want) {
			t.Errorf("signed-in page lacks %q", want)
		}
	}
	if strings.Contains(on, `data-shortcuts="off"`) {
		t.Error("shortcuts off without the setting")
	}
	if off := renderBase(t, view.BasePage{CurrentUser: alice, ShortcutsOff: true}); !strings.Contains(off, `data-shortcuts="off"`) {
		t.Error("setting off doesn't reach <html>")
	}
	if anon := renderBase(t, view.BasePage{}); strings.Contains(anon, `href="/settings#keyboard"`) || !strings.Contains(anon, `id="shortcuts-dialog"`) {
		t.Error("signed-out page should list shortcuts without the settings link")
	}
}

// The avatar menu needs Alpine to open, so a signed-in page also carries a Sign out that works without scripts.
func TestBase_SignOutWithoutScripts(t *testing.T) {
	render := func(base view.BasePage) string {
		var page strings.Builder
		if err := layout.Base(base, "Home").Render(context.Background(), &page); err != nil {
			t.Fatalf("render: %v", err)
		}
		return page.String()
	}
	signedIn := render(view.BasePage{CurrentUser: &middleware.Claims{Username: "alice"}})
	start := strings.Index(signedIn, "<noscript><form")
	if start < 0 {
		t.Fatal("a signed-in page has no no-script Sign out form")
	}
	form := signedIn[start : strings.Index(signedIn[start:], "</noscript>")+start]
	// A visible label: a bare icon in the corner reads as an alert, not as Sign out.
	for _, want := range []string{`method="POST" action="/api/v1/auth/logout"`, `type="submit"`, "</svg> Sign out</button>"} {
		if !strings.Contains(form, want) {
			t.Errorf("no-script Sign out lacks %s: %s", want, form)
		}
	}
	if strings.Contains(render(view.BasePage{}), "/api/v1/auth/logout") {
		t.Error("a signed-out page offers Sign out")
	}
}

// Without JavaScript the stylesheet follows prefers-color-scheme only while <html> has no theme class.
func TestBase_ThemeClassComesFromTheScriptAlone(t *testing.T) {
	var page strings.Builder
	if err := layout.Base(view.BasePage{}, "Home").Render(context.Background(), &page); err != nil {
		t.Fatal(err)
	}
	out := page.String()
	html := out[strings.Index(out, "<html"):]
	html = html[:strings.Index(html, ">")]
	if strings.Contains(html, "class=") {
		t.Errorf("<html> renders a theme class: %s", html)
	}
	if !strings.Contains(out, "classList.add(saved === 'light' || (!saved && systemLight) ? 'light' : 'dark')") {
		t.Error("the head script no longer sets the theme class")
	}
	if !strings.Contains(out, `id="theme-toggle" class="js-only `) {
		t.Error("the theme toggle shows without JavaScript, where it cannot work")
	}
}

// The palette needs scripts, so without them its Ctrl K openers hide and a plain link to the search page stands in.
func TestBase_SearchWithoutScripts(t *testing.T) {
	out := renderBase(t, view.BasePage{})
	openers := regexp.MustCompile(`<button [^>]*data-palette-open[^>]*>`).FindAllString(out, -1)
	if len(openers) != 2 {
		t.Fatalf("want 2 palette openers, got %d", len(openers))
	}
	for _, o := range openers {
		if !strings.Contains(o, `class="js-only `) {
			t.Errorf("palette opener shows without scripts: %s", o)
		}
	}
	if !strings.Contains(out, `<noscript><a href="/search"`) {
		t.Error("no no-script link to the search page")
	}
}

func accountSwitcher(t *testing.T, base view.BasePage) string {
	t.Helper()
	var page strings.Builder
	if err := layout.Base(base, "Home").Render(context.Background(), &page); err != nil {
		t.Fatalf("render: %v", err)
	}
	_, menu, found := strings.Cut(page.String(), "Switch account or organization, current: ")
	menu, _, closed := strings.Cut(menu, "New organization")
	if !found || !closed {
		t.Fatal("layout has no account switcher")
	}
	return menu
}

func TestBase_AccountSwitcherSendsPersonalToOverview(t *testing.T) {
	menu := accountSwitcher(t, view.BasePage{
		CurrentUser: &middleware.Claims{Username: "alice"},
		UserOrgs: []view.OrgEntry{
			{Org: model.Organization{Name: "acme"}, Role: model.OrgRoleOwner},
			{Org: model.Organization{Name: "globex"}, Role: model.OrgRoleMember},
		},
	})
	for _, want := range []string{`href="/"`, `href="/acme"`, `href="/globex"`} {
		if !strings.Contains(menu, want) {
			t.Errorf("switcher lacks %s", want)
		}
	}
	if strings.Contains(menu, `href="/alice"`) {
		t.Error("switcher links to the viewer's own profile")
	}
}

func TestBase_AccountSwitcherListsAnOwnerTheViewerHasNoRoleWith(t *testing.T) {
	cases := []struct {
		name string
		base view.BasePage
		want string
	}{
		{"someone else's page", view.BasePage{OwnerContext: "ada"}, "ada"},
		{"someone else's repository", view.BasePage{RepoSubnav: &view.RepoSubnavInfo{OwnerName: "ada", RepoName: "r"}}, "ada"},
		{"own page", view.BasePage{OwnerContext: "alice"}, ""},
		{"own organization", view.BasePage{OwnerContext: "acme"}, ""},
		{"no owner", view.BasePage{}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.base.CurrentUser = &middleware.Claims{Username: "alice"}
			tc.base.UserOrgs = []view.OrgEntry{{Org: model.Organization{Name: "acme"}, Role: model.OrgRoleMember}}
			menu := accountSwitcher(t, tc.base)
			if tc.want == "" {
				if strings.Contains(menu, "Viewing") {
					t.Error("switcher has a Viewing row")
				}
				return
			}
			row, _, _ := strings.Cut(menu, "Account / orgs")
			if !strings.Contains(row, `href="/`+tc.want+`"`) || !strings.Contains(row, "Viewing") {
				t.Errorf("switcher does not start with a Viewing row for %s", tc.want)
			}
		})
	}
}
