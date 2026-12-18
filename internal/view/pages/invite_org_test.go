package pages_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestInvite_NamesTheOrgItJoins(t *testing.T) {
	render := func(inv *model.Invitation) string {
		var sb strings.Builder
		if err := pages.Invite(view.InviteData{Invitation: inv}).Render(context.Background(), &sb); err != nil {
			t.Fatal(err)
		}
		return sb.String()
	}
	id := int64(7)
	out := render(&model.Invitation{Email: "a@example.test", OrgID: &id, OrgName: "acme", OrgRole: model.OrgRoleOwner})
	if !strings.Contains(out, `<span class="font-medium text-foreground">acme</span> as Owner.`) {
		t.Errorf("invite page doesn't name the org and role: %s", out[strings.Index(out, "data-invite-org"):][:200])
	}
	if strings.Contains(render(&model.Invitation{Email: "a@example.test"}), "data-invite-org") {
		t.Error("an invitation without an org names one")
	}
}
