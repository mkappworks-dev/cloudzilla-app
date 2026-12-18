package router_test

import (
	"context"
	"net/http"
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
