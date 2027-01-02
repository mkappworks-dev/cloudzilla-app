package router_test

import (
	"context"
	"maps"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var (
	sectionPlace = regexp.MustCompile(`<div data-place="[^"]*" data-base="([^"]*)" data-scope="[^"]*">(.*?)</div>`)
	sectionRow   = regexp.MustCompile(`<i data-t="([^"]*)" data-p="([^"]*)"`)
)

func paletteSectionLinks(t *testing.T, html string) map[string]string {
	t.Helper()
	_, rest, ok := strings.Cut(html, "data-palette-sections")
	if !ok {
		t.Fatal("the page has no palette sections")
	}
	links := map[string]string{}
	for _, g := range sectionPlace.FindAllStringSubmatch(rest, -1) {
		for _, s := range sectionRow.FindAllStringSubmatch(g[2], -1) {
			links[g[1]+s[2]] = s[1]
		}
	}
	return links
}

func TestPaletteSections_EveryLinkOpensItsSection(t *testing.T) {
	ci := config.DefaultCI()
	ci.Enabled = true
	h, svc, db := newRouterWithCI(t, config.SMTPConfig{}, ci)
	suffix := testutil.UniqueSuffix(t)
	adminID := testutil.SeedSuperadmin(t, db, suffix)
	readerID := testutil.SeedUser(t, db, suffix+"r")
	admin := superadminJWT(t, adminID, "testadmin_"+suffix)
	reader := makeJWT(t, readerID, "testuser_"+suffix+"r")

	org := "testorg" + strings.ReplaceAll(suffix, "_", "")
	var orgID int64
	if err := db.QueryRow(`INSERT INTO organizations (name) VALUES ($1) RETURNING id`, org).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	testutil.DeleteOrgOnCleanup(t, db, orgID)
	testutil.Exec(t, db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'owner')`, orgID, adminID)
	repo, err := svc.Repo.Create(context.Background(), adminID, "testadmin_"+suffix, "app", "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM repositories WHERE id = $1`, repo.ID) })
	testutil.Exec(t, db, `INSERT INTO repo_mirrors (repo_id, remote_url, interval_seconds, next_sync_at) VALUES ($1, 'https://example.com/a.git', 3600, NOW() + INTERVAL '1 hour')`, repo.ID)

	get := func(path, session string) string {
		t.Helper()
		rr := serve(h, browserRequest(http.MethodGet, path, session, nil))
		if rr.Code != http.StatusOK {
			t.Errorf("GET %s = %d", path, rr.Code)
		}
		return rr.Body.String()
	}
	repoPath := "/testadmin_" + suffix + "/app"
	links := paletteSectionLinks(t, get(repoPath+"/milestones", admin))
	maps.Copy(links, paletteSectionLinks(t, get("/"+org, admin)))
	for _, want := range []string{
		repoPath + "/settings#mirror", repoPath + "/settings#delete", repoPath + "/security/rules",
		"/orgs/" + org + "/settings#webhooks", "/settings#two-factor", "/admin/settings#terms", "/admin/runners",
	} {
		if _, ok := links[want]; !ok {
			t.Errorf("no palette section for %s", want)
		}
	}
	pages := map[string]string{}
	for link, label := range links {
		path, anchor, _ := strings.Cut(link, "#")
		if _, ok := pages[path]; !ok {
			pages[path] = get(path, admin)
		}
		if anchor != "" && !strings.Contains(pages[path], `id="`+anchor+`"`) {
			t.Errorf("%s: %s has no #%s", label, path, anchor)
		}
	}

	for name, session := range map[string]string{"reader": reader, "signed out": ""} {
		told := paletteSectionLinks(t, get(repoPath+"/milestones", session))
		maps.Copy(told, paletteSectionLinks(t, get("/"+org, session)))
		if len(told) == 0 {
			t.Errorf("%s: no section found, so this proves nothing", name)
		}
		for link := range told {
			if strings.HasPrefix(link, "/admin/") || strings.HasPrefix(link, "/orgs/") || strings.Contains(link, "/app/settings") || strings.Contains(link, "/security/") {
				t.Errorf("%s is told about %s", name, link)
			}
		}
	}
}
