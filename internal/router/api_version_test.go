package router_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type apiRoute struct{ method, pattern string }

func apiRoutes(t *testing.T, h http.Handler) (versioned, other []apiRoute) {
	t.Helper()
	err := chi.Walk(h.(chi.Routes), func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		switch {
		case strings.HasPrefix(pattern, "/api/v1/"):
			versioned = append(versioned, apiRoute{method, pattern})
		case strings.HasPrefix(pattern, "/api"):
			other = append(other, apiRoute{method, pattern})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return versioned, other
}

func TestAPIVersion_OnlyOtherProtocolsAreOutsideV1(t *testing.T) {
	e := newMetaEnv(t)
	versioned, other := apiRoutes(t, e.h)
	if len(versioned) < 200 || len(other) == 0 {
		t.Fatalf("found %d routes under /api/v1 and %d beside it; the walk looks broken", len(versioned), len(other))
	}
	for _, rt := range other {
		if !strings.HasPrefix(rt.pattern, "/api/runner/") && !strings.HasPrefix(rt.pattern, "/api/scim/v2/") {
			t.Errorf("%s %s is outside /api/v1", rt.method, rt.pattern)
		}
	}
	if rr := e.bearer("POST", "/api/runner/claim", "czr_wrong", "{}"); rr.Code != http.StatusUnauthorized {
		t.Errorf("runner claim = %d, want 401", rr.Code)
	}
	if rr := e.bearer("POST", "/api/v1/runner/claim", "czr_wrong", "{}"); rr.Code != http.StatusNotFound {
		t.Errorf("runner claim under /api/v1 = %d, want 404", rr.Code)
	}
}

func TestAPIVersion_OldPathsAnswerAsV1Does(t *testing.T) {
	testutil.Parallel(t)
	e := newMetaEnv(t)
	repo := "/repos/" + e.owner.name + "/" + e.repoName
	pat := func(u metaUser, scopes ...string) string {
		raw, _, err := e.svc.AccessToken.Create(t.Context(), u.id, service.NewToken{Name: strings.Join(scopes, " "), Scopes: scopes})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	credentials := []struct {
		name, token string
		readsOnly   bool
	}{
		{"nobody", "", false},
		{"outsider session", e.outsider.token, false},
		{"outsider PAT with every scope", pat(e.outsider, model.ScopeRepoWrite, model.ScopeIssuesWrite, model.ScopePullsWrite, model.ScopePackagesWrite), false},
		{"owner session", e.owner.token, true},
		{"owner PAT with repo:read", pat(e.owner, model.ScopeRepoRead), true},
		{"owner PAT with packages:read", pat(e.owner, model.ScopePackagesRead), true},
		{"workflow token without permissions", e.workflowToken(t, nil), false},
		{"workflow token with every permission", e.workflowToken(t, allWorkflowPermissions), true},
	}
	send := func(method, target, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: "csrf_token", Value: testCSRF})
		req.Header.Set("X-CSRF-Token", testCSRF)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return serve(e.h, req)
	}

	routes, _ := apiRoutes(t, e.h)
	statuses := map[int]int{}
	for _, rt := range routes {
		if strings.HasPrefix(rt.pattern, "/api/v1/auth/") {
			continue // answers are single-use codes; the CSRF and device login tests cover them
		}
		rest := strings.TrimPrefix(rt.pattern, "/api/v1")
		rest = workflowRouteParam.ReplaceAllString(strings.Replace(rest, "/repos/{owner}/{repo}", repo, 1), "1")
		for _, c := range credentials {
			if c.readsOnly && rt.method != http.MethodGet {
				continue
			}
			// Routes that confirm a password share one attempt limit, which would run out between the two sends.
			testutil.Exec(t, e.db, `UPDATE users SET reauth_failures = 0 WHERE id = $1`, e.outsider.id)
			v1, old := send(rt.method, "/api/v1"+rest, c.token), send(rt.method, "/api"+rest, c.token)
			statuses[v1.Code]++
			// Two pull requests opened on a public repository differ in their number, and other packages' tests add
			// repositories to the instance-wide list between two sends.
			sameBody := v1.Body.String() == old.Body.String() || v1.Code == http.StatusCreated || rest == "/repos/"
			if v1.Code != old.Code || !sameBody {
				t.Errorf("%s %s as %s: /api/v1 answered %d %.120s, /api answered %d %.120s",
					rt.method, rest, c.name, v1.Code, v1.Body, old.Code, old.Body)
			}
			for _, name := range []string{"Location", "Link", "WWW-Authenticate"} {
				if v1.Header().Get(name) != old.Header().Get(name) {
					t.Errorf("%s %s as %s: %s = %q and %q", rt.method, rest, c.name, name, v1.Header().Get(name), old.Header().Get(name))
				}
			}
		}
	}
	for _, code := range []int{200, 401, 403, 404} {
		if statuses[code] < 10 {
			t.Errorf("only %d answers were %d; the requests no longer reach the rules they compare", statuses[code], code)
		}
	}
}

func TestAPIVersion_EncodedPrefixReachesNoRoute(t *testing.T) {
	e := newMetaEnv(t)
	wantStatus(t, e.bearer("GET", "/api/v1/user", e.owner.token, ""), http.StatusOK)
	for _, target := range []string{"/api/%761/user", "/api%2Fv1/user", "/%61pi/v1/user", "/api%2Fuser", "/%61pi/user", "/api/v1/v1/user"} {
		if rr := e.bearer("GET", target, e.owner.token, ""); rr.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d %.100s, want 404", target, rr.Code, rr.Body)
		}
	}
}

func TestAPIVersion_SignatureCoversThePathAsSent(t *testing.T) {
	e := newMetaEnv(t)
	signer, key := testutil.NewSigningKey(t)
	soon := time.Now().Add(time.Hour)
	token, _, err := e.svc.AccessToken.Create(t.Context(), e.owner.id, service.NewToken{
		Name: "signed", Scopes: []string{model.ScopeRepoAdmin}, ExpiresAt: &soon, SigningKey: key, Targets: []string{e.owner.name + "/" + e.repoName},
	})
	if err != nil {
		t.Fatal(err)
	}
	rest := "/repos/" + e.owner.name + "/" + e.repoName + "/hooks"
	send := func(signed, sent string) int {
		req := httptest.NewRequest(http.MethodGet, signed+rest, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		testutil.SignHTTPRequest(t, signer, req)
		moved := httptest.NewRequest(http.MethodGet, sent+rest, nil)
		moved.Header = req.Header
		return serve(e.h, moved).Code
	}
	for _, tc := range []struct {
		signed, sent string
		want         int
	}{
		{"/api/v1", "/api/v1", http.StatusOK},
		{"/api", "/api", http.StatusOK},
		{"/api/v1", "/api", http.StatusUnauthorized},
		{"/api", "/api/v1", http.StatusUnauthorized},
	} {
		if got := send(tc.signed, tc.sent); got != tc.want {
			t.Errorf("signed for %s and sent to %s = %d, want %d", tc.signed, tc.sent, got, tc.want)
		}
	}
}
