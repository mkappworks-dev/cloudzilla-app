package components

import (
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func TestAvatar_PeopleRoundOrganizationsSquare(t *testing.T) {
	const img = "/avatars/k"
	for name, c := range map[string]struct {
		avatar templ.Component
		shape  string
	}{
		"person":             {Avatar("ada", AvatarSizeMD, ""), "rounded-full"},
		"person with image":  {AvatarImage("ada", img, AvatarSizeXL, ""), "rounded-full"},
		"small org":          {OrgAvatar("acme", AvatarSizeSM, ""), "rounded-sm"},
		"list org":           {OrgAvatar("acme", AvatarSizeLG, ""), "rounded-lg"},
		"header org":         {OrgAvatar("acme", AvatarSizeHeader, ""), "rounded-[8px]"},
		"org with an avatar": {OrgAvatarImage("acme", img, AvatarSizeXL, ""), "rounded-[8px]"},
	} {
		var sb strings.Builder
		if err := c.avatar.Render(context.Background(), &sb); err != nil {
			t.Fatal(err)
		}
		if out := sb.String(); !strings.Contains(out, c.shape+" ") || strings.Count(out, "rounded-") != 1 {
			t.Errorf("%s: want only %s: %s", name, c.shape, out)
		}
	}
}

func TestPinnedRepo_NamesAnotherOwner(t *testing.T) {
	d := PinnedRepoData{OwnerName: "acme", Name: "rocket"}
	if d.label() != "rocket" {
		t.Errorf("own pin = %q, want rocket", d.label())
	}
	d.ShowOwner = true
	if d.label() != "acme/rocket" {
		t.Errorf("another owner's pin = %q, want acme/rocket", d.label())
	}
}
