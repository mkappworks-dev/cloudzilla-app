package router_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPageOrganizations_CountsOnlyRepositoriesTheViewerCanSee(t *testing.T) {
	e := newOrgEnv(t)
	for name, private := range map[string]bool{"open-repo": false, "hidden-repo": true} {
		testutil.Exec(t, e.db, `INSERT INTO repositories (org_id, owner_name, name, private) VALUES ($1, $2, $3, $4)`,
			e.orgID, e.name, name, private)
	}
	page := func(token string) string {
		rr := serve(e.h, browserRequest(http.MethodGet, "/organizations", token, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /organizations = %d", rr.Code)
		}
		return rr.Body.String()
	}

	if b := page(e.owner.token); !strings.Contains(b, ">2</span> repositories") || !strings.Contains(b, "hidden-repo") {
		t.Error("the owner should see both repositories")
	}
	if b := page(e.writer.token); !strings.Contains(b, ">1</span> repository") || strings.Contains(b, "hidden-repo") {
		t.Error("a member without access should not see or count the private repository")
	}
}
