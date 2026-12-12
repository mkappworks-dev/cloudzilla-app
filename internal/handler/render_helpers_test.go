package handler

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestRenderMentions(t *testing.T) {
	visible := func(m service.TeamMention) string {
		if m == (service.TeamMention{Org: "acme", Slug: "core"}) {
			return "/orgs/acme/teams/core"
		}
		return ""
	}
	for _, tc := range []struct{ in, want string }{
		{"hi @bob", `hi <a href="/bob" class="text-blue-600 hover:underline">@bob</a>`},
		{"cc @acme/Core.", `cc <a href="/orgs/acme/teams/core" class="text-blue-600 hover:underline">@acme/Core</a>.`},
		{"cc @acme/hidden", `cc <a href="/acme" class="text-blue-600 hover:underline">@acme</a>/hidden`},
	} {
		if got := renderMentions(tc.in, visible); got != tc.want {
			t.Errorf("renderMentions(%q) =\n%s\nwant\n%s", tc.in, got, tc.want)
		}
	}
}
