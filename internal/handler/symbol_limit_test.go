package handler

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestSymbolLimited(t *testing.T) {
	h, r := &Handler{}, httptest.NewRequest(http.MethodGet, "/a/b/symbols/c", nil)
	rr := httptest.NewRecorder()
	if !h.symbolLimited(rr, r, fmt.Errorf("lookup: %w", &service.SymbolLimitError{RetryAfter: 1500 * time.Millisecond})) {
		t.Fatal("not taken for a limit")
	}
	if rr.Code != http.StatusTooManyRequests || rr.Header().Get("Retry-After") != "2" {
		t.Errorf("got %d, retry after %q", rr.Code, rr.Header().Get("Retry-After"))
	}
	for _, err := range []error{nil, errors.New("other")} {
		if h.symbolLimited(httptest.NewRecorder(), r, err) {
			t.Errorf("%v is taken for a limit", err)
		}
	}
}
