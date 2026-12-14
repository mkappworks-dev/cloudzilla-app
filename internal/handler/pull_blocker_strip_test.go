package handler_test

import (
	"net/http"
	"regexp"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var blockerStrip = regexp.MustCompile(`(?s)<div[^>]*aria-label="Merge blockers".*?</div>`)

func TestPullTabs_RenderTheSameBlockerStripExceptConversation(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := newBoxFixture(t, db)

	tests := []struct {
		name  string
		token string
	}{
		{"writer", f.writer.token},
		{"reader", seedSignedInUser(t, db).token},
		{"signed out", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var want string
			for _, tab := range []string{"", "/commits", "/checks", "/files"} {
				rr := requestAPI(f.app, http.MethodGet, f.path+"/pulls/1"+tab, tc.token)
				if rr.Code != http.StatusOK {
					t.Fatalf("GET %s: want 200, got %d", tab, rr.Code)
				}
				strip := blockerStrip.FindString(rr.Body.String())
				if tab == "" {
					if strip != "" {
						t.Errorf("the Conversation tab holds the merge box, so it renders no blocker strip: %s", strip)
					}
					continue
				}
				if strip == "" {
					t.Fatalf("tab %q renders no blocker strip", tab)
				}
				if want == "" {
					want = strip
					assertContains(t, strip, f.reviewer.name+" requested changes")
					assertContains(t, strip, "#merge-box")
				} else if strip != want {
					t.Errorf("tab %q strip differs from the other tabs:\n got %s\nwant %s", tab, strip, want)
				}
			}
		})
	}
}
