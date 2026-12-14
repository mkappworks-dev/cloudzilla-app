package pages_test

import (
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestPackageUsageLivesInThePackagesSection(t *testing.T) {
	const usage = "Package storage: 38 MiB of 1 GiB used"
	renders := map[string]templ.Component{
		"settings":     pages.Settings(view.SettingsData{User: model.User{ID: 1, Username: "alice"}, QuotaSummary: "q", PackageUsage: usage}),
		"org settings": pages.OrgSettings(view.OrgSettingsData{Org: model.Organization{Name: "acme"}, QuotaSummary: "q", PackageUsage: usage}),
	}
	for name, c := range renders {
		var sb strings.Builder
		if err := c.Render(context.Background(), &sb); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		html := sb.String()
		i, j := strings.Index(html, `id="packages"`), strings.Index(html, usage)
		if i < 0 || j < i || strings.Count(html, usage) != 1 {
			t.Errorf("%s: package usage isn't shown once inside the Packages section", name)
		}
		if !strings.Contains(html, `href="#packages"`) {
			t.Errorf("%s: no Packages nav entry", name)
		}
	}
}
