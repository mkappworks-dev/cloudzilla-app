package pages_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func renderOrganizations(t *testing.T, data view.OrgListData) string {
	t.Helper()
	var sb strings.Builder
	if err := pages.Organizations(data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	return sb.String()
}

func TestOrganizations_RendersEntries(t *testing.T) {
	data := view.OrgListData{
		Entries: []view.OrgListEntry{
			{
				Org:         model.Organization{ID: 1, Name: "acme"},
				Role:        model.OrgRoleOwner,
				MemberCount: 3,
			},
			{
				Org:         model.Organization{ID: 2, Name: "globex"},
				Role:        model.OrgRoleMember,
				MemberCount: 1,
			},
		},
	}
	out := renderOrganizations(t, data)

	for _, want := range []string{
		"acme",
		"globex",
		"Owner",
		"Member",
		"New organization",
		">3</span> members",
		">1</span> member<",
		"No repositories yet.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("organizations listing missing %q\n--- output ---\n%s", want, out)
		}
	}
}

func TestOrganizations_EmptyState(t *testing.T) {
	signedIn := view.BasePage{CurrentUser: &middleware.Claims{Username: "alice"}}
	out := renderOrganizations(t, view.OrgListData{BasePage: signedIn})

	if strings.Contains(out, "Your personal account") {
		t.Errorf("the viewer's own account is not an organization\n%s", out)
	}
	if !strings.Contains(out, "not a member of any organizations") {
		t.Errorf("organizations listing missing empty state\n--- output ---\n%s", out)
	}
}

func TestOrganizations_LeaveIsInTheRowMenu(t *testing.T) {
	out := renderOrganizations(t, view.OrgListData{
		BasePage: view.BasePage{CurrentUser: &middleware.Claims{UserID: 9, Username: "zoe"}},
		Entries: []view.OrgListEntry{
			{Org: model.Organization{ID: 1, Name: "acme"}, Role: model.OrgRoleOwner},
			{Org: model.Organization{ID: 2, Name: "globex"}, Role: model.OrgRoleMember},
		},
	})
	globex := out[strings.Index(out, `aria-label="Actions for globex"`):]
	menu := globex[:strings.Index(globex, "</li>")]
	if !strings.Contains(menu, `role="menu"`) || !strings.Contains(menu, "Leave organization") {
		t.Error("a member's Leave is not inside the row menu")
	}
	if strings.Count(out, "Leave organization") != 1 {
		t.Error("an owner's row offers Leave")
	}
}
