package router_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// ownedRepoSession seeds a repo with a README and returns its path and its owner's session.
func ownedRepoSession(t *testing.T) (http.Handler, string, string) {
	t.Helper()
	h, svc, db := newVerificationRouter(t, config.SMTPConfig{})
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	owner := "testuser_" + suffix
	if _, err := svc.Repo.Create(context.Background(), ownerID, owner, "src", "", false, service.RepoInitOptions{AddREADME: true}); err != nil {
		t.Fatalf("create repo: %v", err)
	}
	return h, "/" + owner + "/src", makeJWT(t, ownerID, owner)
}

func TestGitHTTP_IgnoresTheSessionCookie(t *testing.T) {
	h, repo, session := ownedRepoSession(t)

	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodGet, repo+".git/info/refs?service=git-receive-pack", nil),
		httptest.NewRequest(http.MethodPost, repo+".git/git-receive-pack", strings.NewReader("0000")),
	} {
		req.AddCookie(&http.Cookie{Name: "cz_token", Value: session})
		rr := serve(h, req)
		if rr.Code != http.StatusUnauthorized || rr.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("%s %s with only a session cookie: %d, want a 401 challenge", req.Method, req.URL.Path, rr.Code)
		}
	}
}

func TestCSRF_WebRouteEndingLikeAGitEndpointNeedsAToken(t *testing.T) {
	h, repo, session := ownedRepoSession(t)

	for _, tail := range []string{"info/refs", "git-receive-pack", "git-upload-pack"} {
		form := url.Values{"content": {"x"}, "message": {"m"}}
		req := httptest.NewRequest(http.MethodPost, repo+"/edit/main/"+tail, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(&http.Cookie{Name: "cz_token", Value: session})
		if rr := serve(h, req); rr.Code != http.StatusForbidden {
			t.Errorf("POST %s without a CSRF token: %d, want 403", req.URL.Path, rr.Code)
		}
	}
}
