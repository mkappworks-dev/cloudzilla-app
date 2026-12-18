package router_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var csrfFieldRE = regexp.MustCompile(`<input type="hidden" name="csrf_token" value="([^"]+)">`)

// A browser with JavaScript off posts only what the page rendered, so the field must match the cookie of the very
// response that set it.
func TestFirstVisitLoginFormPostsWithoutJavaScript(t *testing.T) {
	h, _, db := newTestRouter(t)
	const password = "csrf-field-password"
	_, email := testutil.SeedUserWithPassword(t, db, testutil.UniqueSuffix(t), password)

	page := serve(h, httptest.NewRequest(http.MethodGet, "/login", nil))
	cookie := responseCookie(t, page, "csrf_token")
	m := csrfFieldRE.FindAllStringSubmatch(page.Body.String(), -1)
	if len(m) == 0 {
		t.Fatal("the login page renders no csrf_token field")
	}
	for _, f := range m {
		if f[1] != cookie.Value {
			t.Errorf("field %q, cookie %q; want equal", f[1], cookie.Value)
		}
	}

	form := url.Values{"email": {email}, "password": {password}, "csrf_token": {m[0][1]}}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := serve(h, req, cookie)
	if rr.Code != http.StatusSeeOther {
		t.Errorf("POST /login with the rendered field: got %d %q, want 303", rr.Code, rr.Body.String())
	}
}
