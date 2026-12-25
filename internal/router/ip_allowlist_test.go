package router_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/router"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const (
	allowlistInside  = "203.0.113.9"
	allowlistOutside = "198.51.100.7"
)

// newAllowlistRouter runs on its own schema: an enabled rule in the shared one
// would refuse other packages' test requests.
func newAllowlistRouter(t *testing.T) (http.Handler, *service.Services, *sql.DB) {
	t.Helper()
	db := testutil.OpenFreshTestDB(t)
	cfg := &config.Config{
		Server: config.ServerConfig{BaseURL: "http://localhost", TrustedProxies: []string{"10.0.0.0/8"}},
		Auth:   config.AuthConfig{JWTSecret: testJWTSecret, JWTExpiry: time.Hour, CookieName: "cz_token"},
		Git:    config.GitConfig{ReposRoot: t.TempDir()},
		CI:     config.CIConfig{Enabled: true},
	}
	svc := service.New(store.New(db), cfg)
	h, err := router.New(svc, cfg, fstest.MapFS{"static/app.js": {Data: []byte("//")}})
	if err != nil {
		t.Fatalf("router.New: %v", err)
	}
	return h, svc, db
}

func fromAddr(req *http.Request, addr string) *http.Request {
	req.RemoteAddr = netip.AddrPortFrom(netip.MustParseAddr(addr), 40000).String()
	return req
}

func TestIPAllowlist_RefusesOtherAddressesEverywhere(t *testing.T) {
	h, svc, db := newAllowlistRouter(t)
	testutil.SeedUser(t, db, testutil.UniqueSuffix(t))
	if rr := serve(h, fromAddr(httptest.NewRequest(http.MethodGet, "/login", nil), allowlistOutside)); rr.Code != http.StatusOK {
		t.Fatalf("no rules: /login = %d, want 200", rr.Code)
	}
	if _, err := svc.IPAllowlist.Add(context.Background(), "203.0.113.0/24", "office", netip.Addr{}); err != nil {
		t.Fatal(err)
	}

	paths := []string{
		"/", "/login", "/explore", "/api/v1/user", "/api/v1/repos/search",
		"/someone/repo.git/info/refs?service=git-upload-pack", "/someone/repo/info/lfs/objects/batch",
		"/v2/", "/v2/token", "/api/runner/register", "/static/app.js", "/favicon.ico", "/setup",
	}
	for _, p := range paths {
		rr := serve(h, fromAddr(httptest.NewRequest(http.MethodGet, p, nil), allowlistOutside))
		if rr.Code != http.StatusForbidden || rr.Body.String() != "Your network address is not allowed to reach this server.\n" {
			t.Errorf("outside %s = %d %q, want the 403 line", p, rr.Code, rr.Body.String())
		}
		if rr := serve(h, fromAddr(httptest.NewRequest(http.MethodGet, p, nil), allowlistInside)); rr.Code == http.StatusForbidden {
			t.Errorf("inside %s = 403", p)
		}
	}
	for _, p := range router.ProbePaths() {
		if rr := serve(h, fromAddr(httptest.NewRequest(http.MethodGet, p, nil), allowlistOutside)); rr.Code != http.StatusOK {
			t.Errorf("probe %s from outside = %d, want 200", p, rr.Code)
		}
	}

	for name, tc := range map[string]struct {
		peer, xff string
		want      int
	}{
		"trusted proxy, inside client":  {"10.1.2.3", allowlistInside, http.StatusOK},
		"trusted proxy, outside client": {"10.1.2.3", allowlistOutside, http.StatusForbidden},
		"forged header":                 {allowlistOutside, allowlistInside, http.StatusForbidden},
		"the proxy itself":              {"10.1.2.3", "", http.StatusForbidden},
		"mapped inside client":          {"::ffff:" + allowlistInside, "", http.StatusOK},
	} {
		req := fromAddr(httptest.NewRequest(http.MethodGet, "/login", nil), tc.peer)
		if tc.xff != "" {
			req.Header.Set("X-Forwarded-For", tc.xff)
		}
		if rr := serve(h, req); rr.Code != tc.want {
			t.Errorf("%s: /login = %d, want %d", name, rr.Code, tc.want)
		}
	}
}

func TestIPAllowlist_ComesBeforeTheSetupRedirect(t *testing.T) {
	h, svc, _ := newAllowlistRouter(t)
	if _, err := svc.IPAllowlist.Add(context.Background(), "203.0.113.0/24", "", netip.Addr{}); err != nil {
		t.Fatal(err)
	}
	if rr := serve(h, fromAddr(httptest.NewRequest(http.MethodGet, "/", nil), allowlistOutside)); rr.Code != http.StatusForbidden {
		t.Errorf("outside before setup = %d, want 403", rr.Code)
	}
	if rr := serve(h, fromAddr(httptest.NewRequest(http.MethodGet, "/", nil), allowlistInside)); rr.Code != http.StatusSeeOther {
		t.Errorf("inside before setup = %d, want the 303 to /setup", rr.Code)
	}
}

func TestAccessPolicies_AdminPage(t *testing.T) {
	h, _, db := newAllowlistRouter(t)
	sfx := testutil.UniqueSuffix(t)
	adminID := testutil.SeedSuperadmin(t, db, sfx)
	testutil.SetPassword(t, db, adminID, "admin-password")
	admin := superadminJWT(t, adminID, "testadmin_"+sfx)
	userID := testutil.SeedUser(t, db, "u"+sfx)
	user := makeJWT(t, userID, "testuser_u"+sfx)

	post := func(session, path, from string, form url.Values) *httptest.ResponseRecorder {
		req := browserRequest(http.MethodPost, path, session, form)
		req.Header.Set("HX-Request", "true")
		return serve(h, fromAddr(req, from))
	}
	confirmed := func(v url.Values) url.Values { v.Set("password", "admin-password"); return v }

	if rr := serve(h, fromAddr(browserRequest(http.MethodGet, "/admin/access-policies", user, nil), allowlistInside)); rr.Code != http.StatusForbidden {
		t.Errorf("non-superadmin page = %d, want 403", rr.Code)
	}
	if rr := post(user, "/api/v1/admin/ip-allowlist", allowlistInside, url.Values{"cidr": {"203.0.113.0/24"}, "password": {"x"}}); rr.Code != http.StatusForbidden {
		t.Errorf("non-superadmin add = %d, want 403", rr.Code)
	}
	if rr := post(admin, "/api/v1/admin/ip-allowlist", allowlistInside, url.Values{"cidr": {"203.0.113.0/24"}, "password": {"wrong"}}); rr.Header().Get("HX-Retarget") != "#ip-allowlist-confirm-error" {
		t.Errorf("wrong password: HX-Retarget = %q, want the page's confirmation slot", rr.Header().Get("HX-Retarget"))
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ip_allowlists`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rules after a wrong password: %d, %v", n, err)
	}
	if rr := post(admin, "/api/v1/admin/ip-allowlist", allowlistInside, confirmed(url.Values{"cidr": {"0.0.0.0/0"}})); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("/0 = %d, want 422", rr.Code)
	}
	rr := post(admin, "/api/v1/admin/ip-allowlist", allowlistInside, confirmed(url.Values{"cidr": {"198.51.100.0/24"}}))
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "block your own address, "+allowlistInside) {
		t.Fatalf("self-lockout add = %d %s, want 409 with the reason", rr.Code, rr.Body.String())
	}

	rr = post(admin, "/api/v1/admin/ip-allowlist", allowlistInside, confirmed(url.Values{"cidr": {"203.0.113.0/24"}, "label": {"office"}}))
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `id="ip-allowlist"`) || !strings.Contains(rr.Body.String(), "203.0.113.0/24") {
		t.Fatalf("add = %d\n%s", rr.Code, rr.Body.String())
	}
	var ruleID int64
	if err := db.QueryRow(`SELECT id FROM ip_allowlists WHERE cidr = '203.0.113.0/24'`).Scan(&ruleID); err != nil {
		t.Fatal(err)
	}
	ruleURL := "/api/v1/admin/ip-allowlist/" + strconv.FormatInt(ruleID, 10)

	if rr := serve(h, fromAddr(browserRequest(http.MethodGet, "/admin/access-policies", admin, nil), allowlistOutside)); rr.Code != http.StatusForbidden {
		t.Errorf("superadmin from outside = %d, want 403: no bypass", rr.Code)
	}
	page := serve(h, fromAddr(browserRequest(http.MethodGet, "/admin/access-policies", admin, nil), allowlistInside)).Body.String()
	for _, want := range []string{allowlistInside, "your address", "office", `data-confirm-identity="Delete rule"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}

	if _, err := db.Exec(`INSERT INTO ip_allowlists (cidr) VALUES ('198.51.100.0/24')`); err != nil {
		t.Fatal(err)
	}
	if rr := post(admin, ruleURL+"/delete", allowlistInside, confirmed(url.Values{})); rr.Code != http.StatusConflict {
		t.Errorf("delete my rule = %d, want 409", rr.Code)
	}
	if rr := post(admin, ruleURL+"/disable", allowlistInside, confirmed(url.Values{})); rr.Code != http.StatusConflict {
		t.Errorf("disable my rule = %d, want 409", rr.Code)
	}
	if rr := post(admin, "/api/v1/admin/ip-allowlist/999999/enable", allowlistInside, confirmed(url.Values{})); rr.Code != http.StatusNotFound {
		t.Errorf("missing rule = %d, want 404", rr.Code)
	}
	if _, err := db.Exec(`DELETE FROM ip_allowlists WHERE cidr = '198.51.100.0/24'`); err != nil {
		t.Fatal(err)
	}
	if rr := post(admin, ruleURL+"/disable", allowlistInside, confirmed(url.Values{})); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Off") {
		t.Errorf("disable the only rule = %d, want 200 and the list off", rr.Code)
	}
	if rr := post(admin, ruleURL+"/enable", allowlistInside, confirmed(url.Values{})); rr.Code != http.StatusOK {
		t.Errorf("enable = %d", rr.Code)
	}
	if rr := post(admin, ruleURL+"/delete", allowlistInside, confirmed(url.Values{})); rr.Code != http.StatusOK {
		t.Errorf("delete the only rule = %d", rr.Code)
	}

	rows, err := db.Query(`SELECT action, target_name, actor_id FROM audit_log WHERE target_type = $1 ORDER BY id`, model.AuditTargetIPAllowlistRule)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var action, target string
		var actor int64
		if err := rows.Scan(&action, &target, &actor); err != nil {
			t.Fatal(err)
		}
		if actor != adminID || target != "203.0.113.0/24" {
			t.Errorf("audit %s: actor %d target %s", action, actor, target)
		}
		got = append(got, action)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{model.AuditActionAdminIPAllowlistAdd, model.AuditActionAdminIPAllowlistDisable,
		model.AuditActionAdminIPAllowlistEnable, model.AuditActionAdminIPAllowlistDelete}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("audit = %v, want %v", got, want)
	}
}
