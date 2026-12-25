package middleware

import (
	"net/url"
	"testing"
)

func TestSplitRepoPath(t *testing.T) {
	tests := []struct {
		path, owner, name, rest string
		ok                      bool
	}{
		{"/acme/api", "acme", "api", "", true},
		{"/acme/api/blob/main/a%20b.md", "acme", "api", "/blob/main/a%20b.md", true},
		{"/acme/api/tree/feat%2Fx/", "acme", "api", "/tree/feat%2Fx/", true},
		{"/api/v1/repos/acme/api", "acme", "api", "", true},
		{"/api/v1/repos/acme/api/issues/1", "acme", "api", "/issues/1", true},
		{"/acme", "", "", "", false},
		{"/", "", "", "", false},
		{"/api/v1/user", "", "", "", false},
		{"/api/v1/repos/acme", "", "", "", false},
		{"/static/js/app.js", "", "", "", false},
		{"/v2/acme/api/tags/list", "", "", "", false},
		{"/v2/", "", "", "", false},
		{"/acme/api/info/refs", "", "", "", false},
		{"/acme/api/git-upload-pack", "", "", "", false},
	}
	for _, tc := range tests {
		u, err := url.Parse(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		owner, name, rest, ok := splitRepoPath(u)
		if owner != tc.owner || name != tc.name || rest != tc.rest || ok != tc.ok {
			t.Errorf("splitRepoPath(%q) = %q %q %q %v, want %q %q %q %v", tc.path, owner, name, rest, ok, tc.owner, tc.name, tc.rest, tc.ok)
		}
	}
}
