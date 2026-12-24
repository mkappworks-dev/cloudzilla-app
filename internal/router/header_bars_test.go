package router_test

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var currentTabRE = regexp.MustCompile(`(?s)<a [^>]*aria-current="page"[^>]*>(.*?)</a>`)

func currentTabLabels(body string) []string {
	var labels []string
	for _, m := range currentTabRE.FindAllStringSubmatch(body, -1) {
		labels = append(labels, strings.TrimSpace(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(m[1], "")))
	}
	return labels
}

func TestHeaderBars_AccountAndExplore(t *testing.T) {
	e := newTransferEnv(t)
	me := e.account(t)

	account := []struct{ path, tab string }{
		{"/organizations", "Organizations"},
		{"/organizations/new", "Organizations"},
		{"/repos/transfers", "Repositories"},
		{"/repos/import", "Repositories"},
		{"/stars", "Stars"},
		{"/gists?tab=private", "Gists"},
		{"/gists/new", "Gists"},
	}
	for _, c := range account {
		rr := serve(e.h, browserRequest(http.MethodGet, c.path, me.session, nil))
		if rr.Code != http.StatusOK {
			t.Errorf("GET %s = %d", c.path, rr.Code)
			continue
		}
		body := rr.Body.String()
		if !strings.Contains(body, `href="/stars"`) || strings.Contains(body, `aria-label="Explore"`) {
			t.Errorf("GET %s: want the account bar", c.path)
		}
		if got := currentTabLabels(body); len(got) != 1 || got[0] != c.tab {
			t.Errorf("GET %s: current tabs %v, want [%s]", c.path, got, c.tab)
		}
	}

	explore := []struct{ path, tab string }{
		{"/explore", "Repositories"},
		{"/gists", "Gists"},
	}
	for _, session := range []string{me.session, ""} {
		for _, c := range explore {
			rr := serve(e.h, browserRequest(http.MethodGet, c.path, session, nil))
			if rr.Code != http.StatusOK {
				t.Errorf("GET %s (session %t) = %d", c.path, session != "", rr.Code)
				continue
			}
			body := rr.Body.String()
			if !strings.Contains(body, `aria-label="Explore"`) || strings.Contains(body, `href="/stars"`) {
				t.Errorf("GET %s (session %t): want the Explore bar", c.path, session != "")
			}
			// /explore's own Trending tab-bar also carries aria-current, after the header bar.
			if got := currentTabLabels(body); len(got) == 0 || got[0] != c.tab {
				t.Errorf("GET %s (session %t): current tabs %v, want first %s", c.path, session != "", got, c.tab)
			}
			if !strings.Contains(body, `href="/explore"`) {
				t.Errorf("GET %s: header lacks the Explore link", c.path)
			}
		}
	}
}

func TestRepoBar_InsightsPagesSelectInsights(t *testing.T) {
	e := newTransferEnv(t)
	me := e.account(t)
	repo, err := e.svc.Repo.Create(context.Background(), me.id, me.name, "insights_"+testutil.UniqueSuffix(t), "", true, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatalf("create repo: %v", err)
	}
	base := "/" + me.name + "/" + repo.Name
	for _, c := range []struct{ path, side string }{
		{"/pulse", "Pulse"},
		{"/graphs/contributors", "Contributors"},
		{"/network/dependencies", "Dependencies"},
	} {
		rr := serve(e.h, browserRequest(http.MethodGet, base+c.path, me.session, nil))
		if rr.Code != http.StatusOK {
			t.Errorf("GET %s = %d", base+c.path, rr.Code)
			continue
		}
		if got := currentTabLabels(rr.Body.String()); !slices.Equal(got, []string{"Insights", "Insights", c.side}) {
			t.Errorf("GET %s: current links %v, want [Insights Insights %s]", base+c.path, got, c.side)
		}
	}
}

func TestRepoHome_ShowsDescriptionInAboutAndVisibilityOnce(t *testing.T) {
	e := newTransferEnv(t)
	me := e.account(t)
	const desc = "A description written only once"
	repo, err := e.svc.Repo.Create(context.Background(), me.id, me.name, "once_"+testutil.UniqueSuffix(t), desc, false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatalf("create repo: %v", err)
	}
	rr := serve(e.h, browserRequest(http.MethodGet, "/"+me.name+"/"+repo.Name, me.session, nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET repo home = %d", rr.Code)
	}
	body := rr.Body.String()
	about, _, _ := strings.Cut(body[strings.Index(body, `aria-label="About this repository"`):], "</section>")
	if strings.Count(about, desc) != 1 {
		t.Error("About should show the description once")
	}
	if !strings.Contains(body, `<p class="lg:hidden text-[13px] text-muted-foreground">`+desc+"</p>") {
		t.Error("description missing above the summary strip below lg")
	}
	if n := len(regexp.MustCompile(`>\s*Public\s*<`).FindAllString(body, -1)); n != 1 {
		t.Errorf("Public badge appears %d times, want 1", n)
	}
}

func TestOrgBar_TabsAndGating(t *testing.T) {
	e := newTransferEnv(t)
	ctx := context.Background()
	owner, member, outsider := e.account(t), e.account(t), e.account(t)
	org, err := e.svc.Org.Create(ctx, owner.id, "testorg_"+testutil.UniqueSuffix(t), "", "")
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	if err := e.svc.Org.AddMember(ctx, org.ID, owner.id, member.id, model.OrgRoleMember); err != nil {
		t.Fatalf("add member: %v", err)
	}
	team, err := e.svc.Team.Create(ctx, org.ID, owner.id, "Platform", "Runs the platform")
	if err != nil {
		t.Fatalf("create team: %v", err)
	}
	teamLink := `href="/orgs/` + org.Name + `/teams/` + team.Slug + `"`

	viewers := []struct {
		name                   string
		session                string
		wantTeams, wantSetting bool
	}{
		{"anonymous", "", false, false},
		{"outsider", outsider.session, false, false},
		{"member", member.session, true, false},
		{"owner", owner.session, true, true},
	}
	for _, v := range viewers {
		rr := serve(e.h, browserRequest(http.MethodGet, "/"+org.Name, v.session, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: GET org = %d", v.name, rr.Code)
		}
		body := rr.Body.String()
		if !strings.Contains(body, `aria-label="Organization"`) || strings.Contains(body, `href="/stars"`) {
			t.Errorf("%s: want the organization bar", v.name)
		}
		if got := strings.Contains(body, `href="/`+org.Name+`?tab=teams"`); got != v.wantTeams {
			t.Errorf("%s: Teams tab = %t, want %t", v.name, got, v.wantTeams)
		}
		if got := strings.Contains(body, `href="/orgs/`+org.Name+`/settings"`); got != v.wantSetting {
			t.Errorf("%s: Settings tab = %t, want %t", v.name, got, v.wantSetting)
		}
		if got := currentTabLabels(body); len(got) != 1 || got[0] != "Overview" {
			t.Errorf("%s: current tabs %v, want [Overview]", v.name, got)
		}

		rr = serve(e.h, browserRequest(http.MethodGet, "/"+org.Name+"?tab=teams", v.session, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: GET teams = %d", v.name, rr.Code)
		}
		body = rr.Body.String()
		wantTab, wantList := "Overview", false
		if v.wantTeams {
			wantTab, wantList = "Teams1", true
		}
		if got := currentTabLabels(body); len(got) != 1 || got[0] != wantTab {
			t.Errorf("%s: ?tab=teams current tabs %v, want [%s]", v.name, got, wantTab)
		}
		if got := strings.Contains(body, teamLink); got != wantList {
			t.Errorf("%s: ?tab=teams lists the team = %t, want %t", v.name, got, wantList)
		}
		if got := strings.Contains(body, `id="team-dialog"`); got != v.wantSetting {
			t.Errorf("%s: New team dialog = %t, want %t", v.name, got, v.wantSetting)
		}
	}

	for _, c := range []struct{ path, tab string }{
		{"/orgs/" + org.Name + "/teams/" + team.Slug, "Teams1"},
		{"/orgs/" + org.Name + "/settings", "Settings"},
	} {
		rr := serve(e.h, browserRequest(http.MethodGet, c.path, owner.session, nil))
		if rr.Code != http.StatusOK {
			t.Errorf("GET %s = %d", c.path, rr.Code)
			continue
		}
		body := rr.Body.String()
		if got := currentTabLabels(body); len(got) == 0 || got[0] != c.tab {
			t.Errorf("GET %s: current tabs %v, want first %s", c.path, got, c.tab)
		}
		if !strings.Contains(body, `href="/`+org.Name+`?tab=teams"`) {
			t.Errorf("GET %s: want a Teams link to ?tab=teams", c.path)
		}
	}

	rr := serve(e.h, browserRequest(http.MethodGet, "/orgs/"+org.Name+"/teams/"+team.Slug, member.session, nil))
	if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), `/settings" class="shrink-0`) {
		t.Errorf("member team page: code %d, want 200 without a Settings tab", rr.Code)
	}
	if strings.Contains(rr.Body.String(), `<aside`) {
		t.Error("a member, who gets only the member list, has a section panel")
	}
}
