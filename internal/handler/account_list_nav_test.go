package handler

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/listquery"
)

func TestAccountListNav_AlwaysSelectsAScope(t *testing.T) {
	for _, tc := range []struct{ q, state, scope, label string }{
		{"author:@me", "open", "created", "Created by you"},
		{"reviewer:@me is:ready", "ready", "review_requested", "Review requests"},
		{"is:ready", "ready", "all", "All"},
		{"author:daria ci:failing", "open", "all", "All"},
		{"is:merged", "merged", "all", "All"},
	} {
		nav := accountListNav("/pulls", "pull request", accountPullScopes, true, listquery.Parse(tc.q), tc.state, nil, 0, 1, nil, nil)
		var active []string
		for _, tab := range nav.ScopeTabs {
			if tab.Active {
				active = append(active, tab.Label)
			}
		}
		if len(active) != 1 || active[0] != tc.label || nav.ActiveScope != tc.scope {
			t.Errorf("%q: active tabs %v, scope %q; want %q, %q", tc.q, active, nav.ActiveScope, tc.label, tc.scope)
		}
		if (nav.MergedURL != "") != (tc.state == "merged") {
			t.Errorf("%q: MergedURL = %q", tc.q, nav.MergedURL)
		}
	}
}
