package handler_test

import (
	"net/http"
	"regexp"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var pullHeader = regexp.MustCompile(`(?s)<section[^>]*aria-labelledby="pull-title".*?</section>`)

func TestPullTabs_RenderTheSameHeader(t *testing.T) {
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
			for _, tab := range []string{"", "/conversation", "/commits", "/checks", "/files"} {
				rr := requestAPI(f.app, http.MethodGet, f.path+"/pulls/1"+tab, tc.token)
				if rr.Code != http.StatusOK {
					t.Fatalf("GET %s: want 200, got %d", tab, rr.Code)
				}
				header := pullHeader.FindString(rr.Body.String())
				if header == "" {
					t.Fatalf("tab %q renders no header", tab)
				}
				if want == "" {
					want = header
					assertContains(t, header, f.reviewer.name+" requested changes")
					assertContains(t, header, "#merge-box")
				} else if header != want {
					t.Errorf("tab %q header differs from the other tabs:\n got %s\nwant %s", tab, header, want)
				}
			}
		})
	}
}
