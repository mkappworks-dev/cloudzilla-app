package router_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestSettings_PackagesSectionHoldsStorageAndLinksToThePackagesTab(t *testing.T) {
	e := newRegistryEnv(t, nil)
	org := e.newOrg(t)
	for name, c := range map[string]struct{ target, owner string }{
		"account":      {"/settings", e.owner},
		"organization": {"/orgs/" + org.name + "/settings", org.name},
	} {
		body := e.page(t, c.target, e.ownerID).Body.String()
		section := strings.Index(body, `id="packages"`)
		usage := strings.Index(body, `id="package-usage"`)
		if section < 0 || usage < section {
			t.Errorf("%s settings: package storage (%d) isn't inside the Packages section (%d)", name, usage, section)
		}
		if !strings.Contains(body, `href="#packages"`) || !strings.Contains(body, `href="/`+c.owner+`?tab=packages"`) {
			t.Errorf("%s settings lack the Packages nav entry or the link to the packages tab", name)
		}
	}
}

func TestOrgSettings_PackagesSectionIsOwnerOnly(t *testing.T) {
	e := newRegistryEnv(t, nil)
	org := e.newOrg(t)

	rr := e.page(t, "/orgs/"+org.name+"/settings", e.readerID)

	if rr.Code != http.StatusForbidden || strings.Contains(rr.Body.String(), "package-usage") {
		t.Errorf("non-owner: %d, want 403 without the packages section", rr.Code)
	}
}
