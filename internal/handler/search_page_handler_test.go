package handler_test

// Integration tests for the search page. They require TEST_DATABASE_DSN and skip otherwise.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/handler"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func getSearch(t *testing.T, h *handler.Handler, query url.Values) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Get("/search", h.PageSearch)
	req := httptest.NewRequest(http.MethodGet, "/search?"+query.Encode(), nil)
	rr := httptest.NewRecorder()
	middleware.OptionalAuth(testJWTSecret, testCookieName, nil, nil)(r).ServeHTTP(rr, req)
	return rr
}

func TestPageSearch_UnknownTypeShowsTheAllTab(t *testing.T) {
	db := testutil.OpenTestDB(t)
	repo := seedOwnedRepo(t, db, false)

	rr := getSearch(t, newPageHandler(t, db), url.Values{"q": {repo.name}, "type": {"repositories"}})
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d; want 200", rr.Code)
	}
	body := rr.Body.String()
	assertContains(t, body, repo.name)
	for _, bad := range []string{"No results found", `value="repositories"`} {
		if strings.Contains(body, bad) {
			t.Errorf("body contains %q", bad)
		}
	}
}
