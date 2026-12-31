package router_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const auditAPI = "/api/v1/admin/audit-log"

func (e *adminListEnv) auditToken(t *testing.T, scopes ...string) string {
	t.Helper()
	soon := time.Now().Add(24 * time.Hour)
	raw, _, err := e.svc.AccessToken.Generate(t.Context(), e.adminID, "siem", scopes, &soon)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (e *adminListEnv) bearer(path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return serve(e.h, req)
}

type auditJSON struct {
	ID        int64
	CreatedAt time.Time `json:"created_at"`
	Actor     struct {
		ID   *int64
		Name string
	}
	Action string
	Target *struct {
		Type string
		ID   *int64
		Name string
	}
	IPAddress string `json:"ip_address"`
	Metadata  map[string]any
}

func (e *adminListEnv) audit(t *testing.T, token, query string) ([]auditJSON, string) {
	t.Helper()
	rr := e.bearer(auditAPI+"?"+query, token)
	if rr.Code != http.StatusOK {
		t.Fatalf("%s: got %d %s", query, rr.Code, rr.Body)
	}
	var out []auditJSON
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	next, _, _ := strings.Cut(strings.TrimPrefix(rr.Header().Get("Link"), "<"), ">")
	_, next, _ = strings.Cut(next, "?")
	return out, next
}

func TestAuditLogAPI_WhoMayRead(t *testing.T) {
	e := newAdminListEnv(t)
	reader := e.auditToken(t, model.ScopeAuditRead)
	others := e.auditToken(t, model.ScopeRepoRead, model.ScopeRepoWrite, model.ScopeIssuesWrite, model.ScopePullsWrite, model.ScopePackagesRead, model.ScopePackagesWrite)
	for _, tc := range []struct {
		name, token string
		want        int
	}{
		{"anonymous", "", http.StatusUnauthorized},
		{"user session", e.owner, http.StatusForbidden},
		{"superadmin session", e.admin, http.StatusOK},
		{"audit:read", reader, http.StatusOK},
		{"other scopes", others, http.StatusForbidden},
	} {
		if rr := e.bearer(auditAPI, tc.token); rr.Code != tc.want {
			t.Errorf("%s: got %d %s, want %d", tc.name, rr.Code, rr.Body, tc.want)
		}
	}
	if got := e.bearer(auditAPI, reader).Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
	if rr := e.bearer("/api/v1/user", reader); rr.Code != http.StatusOK {
		t.Errorf("whoami: got %d", rr.Code)
	}
	for _, path := range []string{"/api/v1/repos", "/api/v1/admin/users", "/admin/audit-log", "/admin/repositories", "/settings"} {
		if rr := e.bearer(path, reader); rr.Code != http.StatusForbidden && rr.Code != http.StatusNotFound && rr.Code != http.StatusMethodNotAllowed {
			t.Errorf("audit:read opened %s: %d", path, rr.Code)
		}
	}

	testutil.Exec(t, e.db, `UPDATE users SET is_superadmin = false WHERE id = $1`, e.adminID)
	if rr := e.bearer(auditAPI, reader); rr.Code != http.StatusForbidden {
		t.Errorf("a demoted owner's token: got %d, want 403", rr.Code)
	}
	testutil.Exec(t, e.db, `UPDATE users SET is_superadmin = true, suspended_at = NOW() WHERE id = $1`, e.adminID)
	if rr := e.bearer(auditAPI, reader); rr.Code != http.StatusForbidden {
		t.Errorf("a suspended owner's token: got %d, want 403", rr.Code)
	}
}

func TestAuditReadToken_WhoMayCreateOne(t *testing.T) {
	e := newAdminListEnv(t)
	in := func(d time.Duration) *time.Time { v := time.Now().Add(d); return &v }
	for _, tc := range []struct {
		name    string
		userID  int64
		expires *time.Time
		want    error
	}{
		{"superadmin", e.adminID, in(365 * 24 * time.Hour), nil},
		{"no expiry", e.adminID, nil, service.ErrAuditTokenNoExpiry},
		{"two years", e.adminID, in(730 * 24 * time.Hour), service.ErrAuditTokenNoExpiry},
		{"user", e.ownerID, in(24 * time.Hour), service.ErrAuditTokenSuperadmin},
	} {
		if _, _, err := e.svc.AccessToken.Generate(t.Context(), tc.userID, "siem", []string{model.ScopeAuditRead}, tc.expires); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
	}
	form := url.Values{"name": {"siem"}, "scopes": {model.ScopeAuditRead}, "expires_at": {time.Now().AddDate(0, 1, 0).Format(time.DateOnly)}, "password": {adminPassword}}
	if rr := e.post(e.owner, "/api/v1/user/tokens", form); !strings.Contains(rr.Body.String(), "Only a superadmin") {
		t.Errorf("a user's form: %d %s", rr.Code, rr.Body)
	}
	if rr := e.post(e.admin, "/api/v1/user/tokens", form); rr.Header().Get("HX-Redirect") == "" && rr.Header().Get("HX-Refresh") == "" {
		t.Errorf("a superadmin's form: %d %s", rr.Code, rr.Body)
	}
	const box = `value="audit:read"`
	if serveBody := serve(e.h, browserRequest(http.MethodGet, "/settings", e.owner, nil)).Body.String(); strings.Contains(serveBody, box) {
		t.Error("a user is offered audit:read")
	}
	mustContain(t, e.page(t, "/settings"), box)
}

func TestAuditLogAPI_RefusesWhatItCantRead(t *testing.T) {
	e := newAdminListEnv(t)
	for _, query := range []string{
		"actor=", "action=", "actor_id=x", "actor_id=0", "since=yesterday", "until=2026-12-26", "before=-1", "after=x", "before=9&after=1",
		"per_page=0", "per_page=many", "page=2", "acton=login", "action=a&action=b", "actor=%00", "actor=%ff", "actor=%zz",
	} {
		if rr := e.bearer(auditAPI+"?"+query, e.admin); rr.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d %.80s, want 400", query, rr.Code, rr.Body)
		}
	}
}

func TestAuditLogAPI_FiltersAndShape(t *testing.T) {
	e := newAdminListEnv(t)
	action := "test." + testutil.UniqueSuffix(t)
	testutil.Exec(t, e.db, `INSERT INTO audit_log (actor_id, actor_name, action, target_type, target_id, target_name, ip_address, user_agent, metadata, created_at) VALUES
		($1, 'before-rename', $2, 'repo', 93, 'website', '203.0.113.9', 'curl', '{"owner":"acme"}', '2026-01-01T10:00:00Z'),
		(NULL, 'Before-Rename', $2, '', NULL, '', '', '', 'null', '2026-01-01T11:00:00Z'),
		($1, $3, $2, '', NULL, '', '', '', '{}', '2026-01-01T12:00:00Z'),
		(NULL, 'someone', $2, '', NULL, '', '', '', '{}', '2026-01-01T13:00:00Z')`, e.ownerID, action, e.ownerName)

	for query, want := range map[string]string{
		"":                           "13 12 11 10",
		"actor=" + e.ownerName:       "12 10",
		"actor=BEFORE-rename":        "11 10",
		"actor=someone":              "13",
		"actor=some":                 "",
		"since=2026-01-01T11:00:00Z": "13 12 11",
		"until=2026-01-01T11:00:00Z": "10",
		"since=2026-01-01T13:00:00%2B01:00&until=2026-01-01T13:00:00Z":           "12",
		"actor_id=" + strconv.FormatInt(e.ownerID, 10) + "&actor=" + e.ownerName: "12 10",
	} {
		entries, _ := e.audit(t, e.admin, "action="+action+"&"+query)
		var got []string
		for _, x := range entries {
			got = append(got, strconv.Itoa(x.CreatedAt.Hour()))
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%s: got hours %q, want %q", query, s, want)
		}
	}

	entries, _ := e.audit(t, e.admin, "action="+action)
	first, second := entries[3], entries[2]
	if first.Actor.ID == nil || *first.Actor.ID != e.ownerID || first.Actor.Name != "before-rename" || first.Target == nil || first.Target.Name != "website" ||
		*first.Target.ID != 93 || first.IPAddress != "203.0.113.9" || first.Metadata["owner"] != "acme" {
		t.Errorf("first entry = %+v", first)
	}
	if second.Actor.ID != nil || second.Target != nil || second.Metadata == nil {
		t.Errorf("an entry with no account, target or metadata = %+v", second)
	}
	if none, _ := e.audit(t, e.admin, "action=no.such.action"); none == nil || len(none) != 0 {
		t.Errorf("an unknown action = %v, want an empty array", none)
	}
}

func TestAuditLogAPI_PagesWithoutGapsWhileEntriesArrive(t *testing.T) {
	e := newAdminListEnv(t)
	action := "test." + testutil.UniqueSuffix(t)
	add := func(name, age string) {
		testutil.Exec(t, e.db, `INSERT INTO audit_log (actor_name, action, created_at) VALUES ($1, $2, NOW() - $3::interval)`, name, action, age)
	}
	for i := range 7 {
		add(strconv.Itoa(i), "1 hour")
	}
	walk := func(query string) string {
		var got []string
		for query != "" {
			entries, next := e.audit(t, e.admin, query)
			for _, x := range entries {
				got = append(got, x.Actor.Name)
			}
			add("late", "1 hour")
			query = next
			if len(got) > 20 {
				t.Fatal("paging doesn't end")
			}
		}
		return strings.Join(got, " ")
	}
	if got := walk("per_page=3&action=" + action); got != "6 5 4 3 2 1 0" {
		t.Errorf("newest first: %s", got)
	}
}

func TestAuditLogAPI_PollingForwardReadsEachEntryOnce(t *testing.T) {
	testutil.Parallel(t)
	e := newAdminListEnv(t)
	action := "test." + testutil.UniqueSuffix(t)
	for i := range 5 {
		testutil.Exec(t, e.db, `INSERT INTO audit_log (actor_name, action) VALUES ($1, $2)`, strconv.Itoa(i), action)
	}
	var got []string
	last := "0"
	// Entries are held back until they are 5 seconds old.
	for deadline := time.Now().Add(20 * time.Second); len(got) < 5 && time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
		for query := "per_page=2&after=" + last + "&action=" + action; query != ""; {
			entries, next := e.audit(t, e.admin, query)
			for _, x := range entries {
				got = append(got, x.Actor.Name)
				last = strconv.FormatInt(x.ID, 10)
			}
			query = next
		}
	}
	if s := strings.Join(got, " "); s != "0 1 2 3 4" {
		t.Errorf("read %q, want each entry once, oldest first", s)
	}
}
