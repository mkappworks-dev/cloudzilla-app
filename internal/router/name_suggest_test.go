package router_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e profileEnv) suggested(t *testing.T, path, token string) []string {
	t.Helper()
	rr := e.get(t, path, token)
	wantStatus(t, rr, http.StatusOK)
	if got := rr.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Errorf("%s: Cache-Control = %q", path, got)
	}
	var items []struct{ Name, Kind string }
	if err := json.Unmarshal(rr.Body.Bytes(), &items); err != nil {
		t.Fatalf("%s: %v in %s", path, err, rr.Body)
	}
	names := []string{}
	for _, it := range items {
		names = append(names, it.Kind+":"+it.Name)
	}
	return names
}

func TestSuggestNames(t *testing.T) {
	e, org := newOrgPeopleEnv(t)
	ctx := context.Background()
	if _, err := e.svc.Team.Create(ctx, org.ID, e.owner.id, "Docs", ""); err != nil {
		t.Fatal(err)
	}
	pub, err := e.svc.Org.CreateRepo(ctx, org.ID, e.owner.id, "pub", "", false, service.RepoInitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	priv, err := e.svc.Org.CreateRepo(ctx, org.ID, e.owner.id, "priv", "", true, service.RepoInitOptions{})
	if err != nil {
		t.Fatal(err)
	}
	outsiderID := testutil.SeedUser(t, e.db, "zz"+e.suffix)
	t.Cleanup(func() { testutil.DeleteUsers(t, e.db, outsiderID) })
	outsider := superadminJWT(t, outsiderID, "testuser_zz"+e.suffix)

	person, orgRow, team := "user:"+e.viewer.name, "org:"+org.Name, "team:"+org.Name+"/docs"
	at := func(q, more string) string { return "/search/people?q=" + url.QueryEscape(q) + more }
	in := func(repo string) string { return "&owner=" + org.Name + "&repo=" + repo }

	for _, c := range []struct {
		name, path, token string
		want              []string
	}{
		{"a username", at(e.viewer.name, ""), e.owner.token, []string{person}},
		{"a leading @", at("@"+e.viewer.name, ""), e.owner.token, []string{person}},
		{"one character", at("t", "&orgs=1"), e.owner.token, nil},
		{"organizations only on request", at(org.Name, ""), e.owner.token, nil},
		{"organizations", at(org.Name, "&orgs=1"), e.owner.token, []string{orgRow}},
		{"teams of the repository's organization", at(org.Name+"/do", in(pub.Name)), e.owner.token, []string{team}},
		{"no teams for somebody outside it", at(org.Name+"/do", in(pub.Name)), outsider, nil},
		{"no teams through an unreadable repository", at(org.Name+"/do", in(priv.Name)), outsider, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := e.suggested(t, c.path, c.token); !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}

	wantStatus(t, e.get(t, at(e.viewer.name, ""), ""), http.StatusSeeOther)
}

func TestOrgMemberCandidates_LeavesOutMembers(t *testing.T) {
	e, org := newOrgPeopleEnv(t)
	outsiderID := testutil.SeedUser(t, e.db, "zz"+e.suffix)
	t.Cleanup(func() { testutil.DeleteUsers(t, e.db, outsiderID) })
	path := "/orgs/" + org.Name + "/member-candidates?q="

	if got := e.suggested(t, path+e.viewer.name, e.owner.token); len(got) != 0 {
		t.Errorf("a member is suggested: %v", got)
	}
	if got := e.suggested(t, path+"testuser_zz"+e.suffix, e.owner.token); !slices.Equal(got, []string{"user:testuser_zz" + e.suffix}) {
		t.Errorf("got %v", got)
	}
	wantStatus(t, e.get(t, path+"te", e.viewer.token), http.StatusNotFound)
}
