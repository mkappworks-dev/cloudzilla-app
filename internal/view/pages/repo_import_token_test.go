package pages

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestImportTokenSteps_LinkToTheSourcesOwnServer(t *testing.T) {
	for _, tc := range []struct{ provider, source, want string }{
		{model.ImportProviderGitHub, "https://git.example.com:8443/octo/rocket.git", "https://git.example.com:8443/settings/personal-access-tokens/new?contents=read"},
		{model.ImportProviderGitLab, "https://gitlab.com/octo/rocket.git", "https://gitlab.com/-/user_settings/personal_access_tokens?scopes=read_api,read_repository"},
	} {
		var b strings.Builder
		if err := importTokenSteps(tc.provider, importSourceOrigin(tc.source), false).Render(t.Context(), &b); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(b.String(), `href="`+tc.want) {
			t.Errorf("%s: no link to %s in %s", tc.source, tc.want, b.String())
		}
	}
	if got := importSourceOrigin("javascript:alert(1)"); got != "" {
		t.Errorf("origin = %q, want none", got)
	}
}
