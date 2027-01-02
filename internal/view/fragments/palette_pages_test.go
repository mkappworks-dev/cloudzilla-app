package fragments_test

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

func TestRepoSubnavAndPalettePagesListTheSameTabs(t *testing.T) {
	for _, info := range []view.RepoSubnavInfo{
		{},
		{AllowIssues: true, CanWrite: true},
		{AllowIssues: true, AllowDiscussions: true, AllowProjects: true, AllowWiki: true, ShowActions: true, CanWrite: true, CanManage: true},
	} {
		info.OwnerName, info.RepoName = "o", "r"
		var sb strings.Builder
		if err := fragments.RepoSubnav(info).Render(context.Background(), &sb); err != nil {
			t.Fatal(err)
		}
		var subnav []string
		for _, m := range regexp.MustCompile(`href="(/o/r[^"]*)"`).FindAllStringSubmatch(sb.String(), -1) {
			subnav = append(subnav, m[1])
		}
		var palette []string
		for _, p := range (view.BasePage{RepoSubnav: &info}).PalettePages() {
			if p.Hint == "o/r" {
				palette = append(palette, p.Href)
			}
		}
		slices.Sort(subnav)
		subnav = slices.Compact(subnav)
		slices.Sort(palette)
		if !slices.Equal(subnav, palette) {
			t.Errorf("subnav %v, palette %v", subnav, palette)
		}
	}
}

func TestOrgSubnavHasThePalettesOrganizationTabs(t *testing.T) {
	var sb strings.Builder
	if err := fragments.OrgSubnav(view.OrgSubnavInfo{OrgName: "acme", IsMember: true, CanManage: true}).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	base := view.BasePage{CurrentUser: &middleware.Claims{}, AdminMode: &view.AdminModeInfo{}, OwnerContext: "acme", OwnerIsOrg: true}
	tabs := 0
	for _, g := range base.PaletteSections() {
		if g.Place != "Organization" {
			continue
		}
		for _, s := range g.Sections {
			tabs++
			if !strings.Contains(sb.String(), `href="`+g.Base+s.Path+`"`) {
				t.Errorf("the organization has no tab %s%s", g.Base, s.Path)
			}
		}
	}
	if tabs == 0 {
		t.Error("the palette lists no organization tab")
	}
}
