package service

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

func TestRegistryURL(t *testing.T) {
	public := config.AdvisoriesConfig{ExternalLinks: true}
	private := config.AdvisoriesConfig{ExternalLinks: true, RegistryURLs: map[string]string{"npm": "https://npm.corp.example/pkg/"}}
	for _, tc := range []struct {
		name, mgr, pkg string
		cfg            config.AdvisoriesConfig
		want           string
	}{
		{"go module path", "go", "github.com/go-git/go-git/v5", public, "https://pkg.go.dev/github.com/go-git/go-git/v5"},
		{"npm", "npm", "mermaid", public, "https://www.npmjs.com/package/mermaid"},
		{"npm scope", "npm", "@types/node", public, "https://www.npmjs.com/package/@types/node"},
		{"pip normalised", "pip", "Flask_SQL.Alchemy", public, "https://pypi.org/project/flask-sql-alchemy"},
		{"pip run of separators", "pip", "zope.__interface", public, "https://pypi.org/project/zope-interface"},
		{"cargo", "cargo", "serde_json", public, "https://crates.io/crates/serde_json"},
		{"rubygems", "rubygems", "rails", public, "https://rubygems.org/gems/rails"},
		{"segment escaped", "npm", "a b", public, "https://www.npmjs.com/package/a%20b"},
		{"npm override", "npm", "left-pad", private, "https://npm.corp.example/pkg/left-pad"},
		{"override leaves others", "cargo", "rand", private, "https://crates.io/crates/rand"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := RegistryURL(tc.mgr, tc.pkg, tc.cfg)
			if !ok || got != tc.want {
				t.Errorf("RegistryURL(%q, %q) = %q, %v; want %q", tc.mgr, tc.pkg, got, ok, tc.want)
			}
		})
	}
}

func TestRegistryURL_NoLink(t *testing.T) {
	if got, ok := RegistryURL("npm", "mermaid", config.AdvisoriesConfig{ExternalLinks: false}); ok || got != "" {
		t.Errorf("external_links off: got %q, %v", got, ok)
	}
	if got, ok := RegistryURL("maven", "junit", config.AdvisoriesConfig{ExternalLinks: true}); ok || got != "" {
		t.Errorf("unknown manager: got %q, %v", got, ok)
	}
	if _, ok := RegistryURL("npm", "", config.AdvisoriesConfig{ExternalLinks: true}); ok {
		t.Error("an empty package name has no page")
	}
}
