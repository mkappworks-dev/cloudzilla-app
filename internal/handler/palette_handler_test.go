package handler_test

// Integration tests for /palette/results; they require TEST_DATABASE_DSN and skip otherwise.

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func paletteGet(f codeSearchFixture, params url.Values, token string) (code int, cache, body string) {
	rr := requestAPI(f.app, http.MethodGet, "/palette/results?"+params.Encode(), token)
	return rr.Code, rr.Header().Get("Cache-Control"), rr.Body.String()
}

func TestPaletteResults_UnreadableScopeLooksLikeMissing(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := seedCodeSearchFixture(t, db)
	privateOwner, privateName := f.private.owner.name, f.private.name
	stranger := seedSignedInUser(t, db)

	for _, tok := range []struct{ name, token string }{{"anonymous", ""}, {"stranger", stranger.token}} {
		t.Run(tok.name, func(t *testing.T) {
			private := url.Values{"q": {"nee"}, "owner": {privateOwner}, "repo": {privateName}}
			missing := url.Values{"q": {"nee"}, "owner": {privateOwner}, "repo": {"norepo_" + testutil.UniqueSuffix(t)}}
			noOwner := url.Values{"q": {"nee"}, "owner": {"nobody_" + testutil.UniqueSuffix(t)}}
			repoOnly := url.Values{"q": {"nee"}, "repo": {privateName}}

			for name, p := range map[string]url.Values{"private": private, "missing": missing, "no owner": noOwner, "repo only": repoOnly} {
				code, cache, _ := paletteGet(f, p, tok.token)
				if code != http.StatusNotFound {
					t.Errorf("%s scope: want 404, got %d", name, code)
				}
				if cache != "private, no-store" {
					t.Errorf("%s scope: Cache-Control %q", name, cache)
				}
			}
			_, _, a := paletteGet(f, private, tok.token)
			_, _, b := paletteGet(f, missing, tok.token)
			if a != b {
				t.Errorf("a private scope must answer like a missing one:\n%q\n%q", a, b)
			}
		})
	}
}

func TestPaletteResults_PeopleRowsCarryNoEmail(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := seedCodeSearchFixture(t, db)
	user := seedSignedInUser(t, db)

	code, cache, body := paletteGet(f, url.Values{"q": {user.name[:len(user.name)-1]}, "mode": {"people"}}, "")
	if code != http.StatusOK {
		t.Fatalf("want 200, got %d", code)
	}
	if cache != "private, no-store" {
		t.Errorf("Cache-Control %q", cache)
	}
	assertContains(t, body, `data-title="`+user.name+`"`)
	if strings.Contains(body, "@") {
		t.Errorf("people rows must not carry an email address:\n%s", body)
	}
}

func TestPaletteResults_PublicRepoScopeIsOK(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := seedCodeSearchFixture(t, db)

	code, _, _ := paletteGet(f, url.Values{"q": {"nee"}, "owner": {f.public.owner.name}, "repo": {f.public.name}}, "")
	if code != http.StatusOK {
		t.Errorf("want 200, got %d", code)
	}
}
