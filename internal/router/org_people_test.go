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

// newOrgPeopleEnv makes an org that owner owns, with viewer and other as members.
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

// peopleList is the People tab's list, without the sidebar's avatars.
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
			// Anyone who can see the org can search its members.
			for _, token := range []string{"", e.viewer.token} {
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

// peopleVals is what the People tab's row actions send besides their own fields.
func peopleVals(q, role string) url.Values {
	return url.Values{"view": {"people"}, "q": {q}, "filter_role": {role}}
}

func TestOrgPeople_RoleControlsOnlyForOwners(t *testing.T) {
	e := newOrgEnv(t)
	page := "/" + e.name + "?tab=people"

	owner := peopleList(t, serve(e.h, browserRequest(http.MethodGet, page, e.owner.token, nil)).Body.String())
	for _, want := range []string{`aria-label="Role of ` + e.writer.name + `"`, `/api/orgs/` + e.name + `/members/` + e.writer.name, `&#34;view&#34;:&#34;people&#34;`} {
		if !strings.Contains(owner, want) {
			t.Errorf("owner's People list lacks %s", want)
		}
	}
	if strings.Contains(owner, `aria-label="Role of `+e.owner.name+`"`) {
		t.Error("an owner gets a role select on their own row")
	}

	for _, token := range []string{e.writer.token, e.outsider.token, ""} {
		list := peopleList(t, serve(e.h, browserRequest(http.MethodGet, page, token, nil)).Body.String())
		if strings.Contains(list, "aria-label=\"Role of") || strings.Contains(list, "hx-delete") {
			t.Error("a non-owner gets role or remove controls")
		}
		if !strings.Contains(list, ">owner<") || !strings.Contains(list, ">member<") {
			t.Error("a non-owner doesn't see the roles")
		}
	}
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

	// A member can't change roles, the owner's or anyone's.
	if rr := setRole(e.writer.token, e.owner.name, "member", peopleVals("", "")); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("member demoting the owner = %d, want 422", rr.Code)
	}
	if rr := setRole(e.outsider.token, e.writer.name, "member", peopleVals("", "")); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("outsider = %d, want 422", rr.Code)
	}
	// The last owner can't be demoted, by themselves either.
	if rr := setRole(e.owner.token, e.owner.name, "member", peopleVals("", "")); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("demoting the last owner = %d, want 422", rr.Code)
	}
	if e.roleOf(t, e.owner.id) != "owner" || e.roleOf(t, e.writer.id) != "member" {
		t.Fatal("a refusal changed a role")
	}

	// Promoting still needs the owner's confirmation.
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

	// With a second owner, the first can step down; the list comes back filtered to owners.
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
	bodyHas(t, rr, `<span id="org-people-total" class="font-normal text-muted-foreground" hx-swap-oob="true">· 3</span>`)
}
