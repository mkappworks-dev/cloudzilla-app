package handler_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestInbox_SaveAndUnsave(t *testing.T) {
	w := newInboxWorld(t)
	a, b := w.notify(1), w.notify(2)

	rr := w.do(http.MethodPost, "/api/notifications/save?filter=unread", ids(a), true)
	if rr.Code != http.StatusOK {
		t.Fatalf("save = %d, want 200 with the inbox swapped in", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, `aria-pressed="true"`) || !strings.Contains(body, `aria-label="Unsave"`) {
		t.Errorf("the saved row should offer Unsave: %s", body)
	}
	if !strings.Contains(body, "/api/notifications/save?filter=unread") {
		t.Errorf("row actions must carry the caller's filter")
	}
	if got := w.do(http.MethodGet, "/api/notifications/unread-count", nil, false); !strings.Contains(got.Body.String(), `"count":2`) {
		t.Errorf("saving must not mark anything read: %s", got.Body.String())
	}

	saved := w.do(http.MethodPost, "/api/notifications/unsave?filter=saved", ids(a), true)
	if saved.Code != http.StatusOK || strings.Contains(saved.Body.String(), `aria-label="Unsave"`) {
		t.Errorf("after unsave the Saved view should be empty of it (%d)", saved.Code)
	}

	// Another user's ids change nothing, and a signed-out caller is refused.
	other := newInboxWorld(t)
	if rr := other.do(http.MethodPost, "/api/notifications/save", ids(b), true); rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), `aria-label="Unsave"`) {
		t.Errorf("saving someone else's notification must be ignored (%d)", rr.Code)
	}
	if rr := w.doAs("", http.MethodPost, "/api/notifications/save", ids(a), true); rr.Code != http.StatusUnauthorized {
		t.Errorf("signed out = %d, want 401", rr.Code)
	}
}
