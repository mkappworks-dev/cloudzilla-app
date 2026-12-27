package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecoverer_PanicBecomesJSON500ForAPI(t *testing.T) {
	h := &Handler{}
	rr := httptest.NewRecorder()
	h.Recoverer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })).
		ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/x", nil))
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rr.Code)
	}
}

func TestRecoverer_LetsAbortHandlerThrough(t *testing.T) {
	defer func() {
		if rec := recover(); rec != http.ErrAbortHandler {
			t.Errorf("recovered %v, want http.ErrAbortHandler", rec)
		}
	}()
	h := &Handler{}
	h.Recoverer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
}

func TestRateLimited_AnswersSCIMInItsOwnFormat(t *testing.T) {
	h := &Handler{}
	rr := httptest.NewRecorder()
	h.RateLimited(rr, httptest.NewRequest(http.MethodGet, "/api/scim/v2/Users", nil))
	if ct := rr.Header().Get("Content-Type"); rr.Code != http.StatusTooManyRequests || !strings.HasPrefix(ct, "application/scim+json") {
		t.Errorf("SCIM = %d %q, want 429 as application/scim+json", rr.Code, ct)
	}
}
