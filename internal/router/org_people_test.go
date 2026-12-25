package router_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func newOrgPeopleEnv(t *testing.T) (profileEnv, *model.Organization) {
	t.Helper()
	e := newProfileEnv(t)
	ctx := context.Background()
	org, err := e.svc.Org.Create(ctx, e.owner.id, "testorg_"+e.suffix, "", "")
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	testutil.DeleteOrgOnCleanup(t, e.db, org.ID)
	for _, u := range []metaUser{e.viewer, e.other} {
		if err := e.svc.Org.AddMember(ctx, org.ID, e.owner.id, u.id, model.OrgRoleMember); err != nil {
			t.Fatalf("add member: %v", err)
		}
	}
	return e, org
}

func peopleList(t *testing.T, body string) string {
	t.Helper()
	i := strings.Index(body, `id="org-people-list"`)
	if i < 0 {
		t.Fatal("no #org-people-list in the page")
	}
	list := body[i:]
	return list[:strings.Index(list, "</section>")]
}

func TestOrgPeople_Search(t *testing.T) {
	e, org := newOrgPeopleEnv(t)
	testutil.Exec(t, e.db, `UPDATE users SET name = 'Rui Chen' WHERE id = $1`, e.other.id)
	base := "/" + org.Name + "?tab=people"

	cases := []struct {
		name, query string
		want, not   []string
	}{
		{"everyone", "", []string{e.owner.name, e.viewer.name, e.other.name}, nil},
		{"by username", "&q=" + strings.ToUpper("pv"+e.suffix), []string{e.viewer.name}, []string{e.owner.name, e.other.name}},
		{"by display name", "&q=chen", []string{e.other.name}, []string{e.owner.name, e.viewer.name}},
		{"by role", "&role=owner", []string{e.owner.name}, []string{e.viewer.name, e.other.name}},
		{"unknown role filters nothing", "&role=admin", []string{e.owner.name, e.viewer.name, e.other.name}, nil},
		{"no match", "&q=nobody-" + e.suffix, []string{"No members match."}, []string{e.owner.name}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, token := range []string{e.owner.token, e.viewer.token} {
				rr := e.get(t, base+c.query, token)
				wantStatus(t, rr, http.StatusOK)
				list := peopleList(t, rr.Body.String())
				for _, w := range c.want {
					if !strings.Contains(list, w) {
						t.Errorf("list missing %s", w)
					}
				}
				for _, n := range c.not {
					if strings.Contains(list, `href="/`+n+`"`) {
						t.Errorf("list shows %s", n)
					}
				}
			}
		})
	}
}

func peopleVals(q, role string) url.Values {
	return url.Values{"q": {q}, "filter_role": {role}}
}

func TestOrgPeople_RoleControlsOnlyForOwners(t *testing.T) {
	e := newOrgEnv(t)
	page := "/" + e.name + "?tab=people"

	owner := peopleList(t, serve(e.h, browserRequest(http.MethodGet, page, e.owner.token, nil)).Body.String())
	for _, want := range []string{`aria-label="Role of ` + e.writer.name + `"`, `/api/v1/orgs/` + e.name + `/members/` + e.writer.name, `&#34;filter_role&#34;`} {
		if !strings.Contains(owner, want) {
			t.Errorf("owner's People list lacks %s", want)
		}
	}
	if strings.Contains(owner, `aria-label="Role of `+e.owner.name+`"`) {
		t.Error("an owner gets a role select on their own row")
	}

	list := peopleList(t, serve(e.h, browserRequest(http.MethodGet, page, e.writer.token, nil)).Body.String())
	if strings.Contains(list, "aria-label=\"Role of") || strings.Contains(list, "hx-delete") {
		t.Error("a non-owner gets role or remove controls")
	}
	if !strings.Contains(list, ">owner<") || !strings.Contains(list, ">member<") {
		t.Error("a non-owner doesn't see the roles")
	}
}

func TestOrgPeople_HiddenFromNonMembers(t *testing.T) {
	e := newOrgEnv(t)
	for who, token := range map[string]string{"outsider": e.outsider.token, "anonymous": ""} {
		for _, target := range []string{"/" + e.name, "/" + e.name + "?tab=people", "/" + e.name + "?tab=people&q=" + e.writer.name} {
			rr := serve(e.h, browserRequest(http.MethodGet, target, token, nil))
			wantStatus(t, rr, http.StatusOK)
			for _, leak := range []string{"tab=people", `id="org-people-list"`, `id="org-people-heading"`, `href="/` + e.owner.name + `"`, `href="/` + e.writer.name + `"`} {
				if strings.Contains(rr.Body.String(), leak) {
					t.Errorf("%s at %s sees %s", who, target, leak)
				}
			}
		}
	}
	wantStatus(t, e.do(t, metaReq{method: "GET", target: e.orgPath("/members"), token: e.outsider.token}), http.StatusForbidden)
	wantStatus(t, e.do(t, metaReq{method: "GET", target: e.orgPath("/members")}), http.StatusUnauthorized)
}

func TestOrgPeople_ChangeRoleFromPeopleTab(t *testing.T) {
	e := newOrgEnv(t)
	setRole := func(token, username, role string, extra url.Values) *httptest.ResponseRecorder {
		form := url.Values{"role": {role}}
		for k, v := range extra {
			form[k] = v
		}
		return e.do(t, metaReq{method: "POST", target: e.orgPath("/members/%s/role", username), token: token, form: form, htmx: true})
	}

	if rr := setRole(e.writer.token, e.owner.name, "member", peopleVals("", "")); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("member demoting the owner = %d, want 422", rr.Code)
	}
	if rr := setRole(e.outsider.token, e.writer.name, "member", peopleVals("", "")); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("outsider = %d, want 422", rr.Code)
	}
	if rr := setRole(e.owner.token, e.owner.name, "member", peopleVals("", "")); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("demoting the last owner = %d, want 422", rr.Code)
	}
	if e.roleOf(t, e.owner.id) != "owner" || e.roleOf(t, e.writer.id) != "member" {
		t.Fatal("a refusal changed a role")
	}

	if rr := setRole(e.owner.token, e.writer.name, "owner", peopleVals("", "member")); rr.Code != http.StatusForbidden && rr.Header().Get("HX-Retarget") == "" {
		t.Errorf("promotion without confirmation = %d", rr.Code)
	}
	if e.roleOf(t, e.writer.id) != "member" {
		t.Fatal("an unconfirmed promotion made an owner")
	}

	extra := peopleVals("", "member")
	extra.Set("password", ownerPassword)
	rr := setRole(e.owner.token, e.writer.name, "owner", extra)
	wantStatus(t, rr, http.StatusOK)
	if e.roleOf(t, e.writer.id) != "owner" {
		t.Fatal("promotion didn't apply")
	}
	body := rr.Body.String()
	bodyHas(t, rr, `id="org-people-list"`)
	bodyHas(t, rr, "No members match.")
	if strings.Contains(body, `href="/`+e.writer.name+`"`) {
		t.Error("the swapped list ignored its role filter")
	}

	rr = setRole(e.owner.token, e.owner.name, "member", peopleVals(e.writer.name, "owner"))
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, `href="/`+e.writer.name+`"`)
	bodyHas(t, rr, "1 of 2 members")
	if e.roleOf(t, e.owner.id) != "member" {
		t.Error("the demotion didn't apply")
	}
}

func TestOrgPeople_RemoveFromPeopleTab(t *testing.T) {
	e := newOrgEnv(t)
	target := e.orgPath("/members/%s", e.writer.name) + "?" + peopleVals(e.owner.name, "").Encode()

	wantStatus(t, e.do(t, metaReq{method: "DELETE", target: e.orgPath("/members/%s", e.owner.name) + "?" + peopleVals("", "").Encode(), token: e.writer.token, htmx: true}), http.StatusUnprocessableEntity)
	rr := e.do(t, metaReq{method: "DELETE", target: target, token: e.owner.token, htmx: true})
	wantStatus(t, rr, http.StatusOK)
	if e.roleOf(t, e.writer.id) != "" {
		t.Fatal("remove didn't apply")
	}
	bodyHas(t, rr, `id="org-people-list"`)
	bodyHas(t, rr, "1 of 1 member")
}

func TestOrgPeople_InviteFromPeopleTab(t *testing.T) {
	e := newOrgEnv(t)
	page := "/" + e.name + "?tab=people"
	if !strings.Contains(serve(e.h, browserRequest(http.MethodGet, page, e.owner.token, nil)).Body.String(), `id="invite-member-dialog"`) {
		t.Error("an owner's People tab has no invite dialog")
	}
	for _, token := range []string{e.writer.token, ""} {
		if strings.Contains(serve(e.h, browserRequest(http.MethodGet, page, token, nil)).Body.String(), `id="invite-member-dialog"`) {
			t.Error("a non-owner gets the invite dialog")
		}
	}

	invite := func(token string, extra url.Values) *httptest.ResponseRecorder {
		form := url.Values{"username": {e.outsider.name}, "role": {"owner"}}
		for k, v := range extra {
			form[k] = v
		}
		return e.do(t, metaReq{method: "POST", target: e.orgPath("/members"), token: token, form: form, htmx: true})
	}
	invite(e.writer.token, peopleVals("", ""))
	invite(e.owner.token, peopleVals("", ""))
	if e.roleOf(t, e.outsider.id) != "" {
		t.Fatal("an owner was added by a member or without confirmation")
	}

	extra := peopleVals(e.outsider.name, "owner")
	extra.Set("password", ownerPassword)
	rr := invite(e.owner.token, extra)
	wantStatus(t, rr, http.StatusOK)
	if e.roleOf(t, e.outsider.id) != "owner" {
		t.Fatal("the invitation didn't add an owner")
	}
	bodyHas(t, rr, `id="org-people-list"`)
	bodyHas(t, rr, `href="/`+e.outsider.name+`"`)
	bodyHas(t, rr, "1 of 3 members")
	bodyHas(t, rr, `<span id="org-people-total" class="contents" hx-swap-oob="true"><span class="text-xs font-normal tabular-nums text-muted-foreground" aria-label="3 People">3</span></span>`)
}
