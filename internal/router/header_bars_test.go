package router_test

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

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
		got := currentTabLabels(rr.Body.String())
		if len(got) != 2 || got[0] != "Insights" || got[1] != c.side {
			t.Errorf("GET %s: current links %v, want [Insights %s]", base+c.path, got, c.side)
		}
	}
}

func TestRepoHome_ShowsDescriptionAndVisibilityOnce(t *testing.T) {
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
	if strings.Contains(about, desc) {
		t.Error("About repeats the description")
	}
	if !strings.Contains(body, `<p class="text-[13px] text-muted-foreground">`+desc+"</p>") {
		t.Error("description missing under the title")
	}
	if n := len(regexp.MustCompile(`>\s*Public\s*<`).FindAllString(body, -1)); n != 1 {
		t.Errorf("Public badge appears %d times, want 1", n)
	}
}
