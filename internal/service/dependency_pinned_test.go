package service

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type pinCase struct {
	version string
	pinned  bool
}

func assertPins(t *testing.T, manifest string, deps []model.RepoDependency, want map[string]pinCase) {
	t.Helper()
	got := map[string]model.RepoDependency{}
	for _, d := range deps {
		got[d.Package] = d
	}
	for pkg, w := range want {
		d, ok := got[pkg]
		if !ok {
			t.Errorf("%s: %s missing from %+v", manifest, pkg, deps)
			continue
		}
		if d.Version != w.version || d.Pinned != w.pinned {
			t.Errorf("%s: %s = version %q pinned %v; want %q pinned %v", manifest, pkg, d.Version, d.Pinned, w.version, w.pinned)
		}
	}
}

func TestPinned_GoMod(t *testing.T) {
	deps := parseGoMod("module x\n\nrequire (\n\tgithub.com/a/b v1.2.3\n\tgolang.org/x/net v0.0.0-20210101000000-abcdef123456 // indirect\n)\n")
	assertPins(t, "go.mod", deps, map[string]pinCase{
		"github.com/a/b":   {"v1.2.3", true},
		"golang.org/x/net": {"v0.0.0-20210101000000-abcdef123456", true},
	})
}

func TestPinned_PackageJSON(t *testing.T) {
	deps, err := parsePackageJSONSafe(`{
  "dependencies": {
    "exact": "4.1.0",
    "eq": "=4.1.0",
    "caret": "^4.1.0",
    "tilde": "~4.1.0",
    "gte": ">=4.1.0",
    "lt": "<5",
    "star": "*",
    "x": "4.x",
    "partial": "4.1",
    "range": "1.0.0 - 2.0.0",
    "or": "1.0.0 || 2.0.0",
    "tag": "latest",
    "url": "git+https://example.test/a.git",
    "pre": "1.0.0-beta.2"
  },
  "devDependencies": { "tailwindcss": "^4.1.0" }
}`)
	if err != nil {
		t.Fatal(err)
	}
	assertPins(t, "package.json", deps, map[string]pinCase{
		"exact":       {"4.1.0", true},
		"eq":          {"4.1.0", true},
		"caret":       {"4.1.0", false},
		"tilde":       {"4.1.0", false},
		"gte":         {"4.1.0", false},
		"lt":          {"<5", false},
		"star":        {"*", false},
		"x":           {"4.x", false},
		"partial":     {"4.1", false},
		"range":       {"1.0.0 - 2.0.0", false},
		"or":          {"1.0.0 || 2.0.0", false},
		"tag":         {"latest", false},
		"url":         {"git+https://example.test/a.git", false},
		"pre":         {"1.0.0-beta.2", true},
		"tailwindcss": {"4.1.0", false},
	})
}

func TestPinned_Gemfile(t *testing.T) {
	deps, _ := parseGemfile(`source "https://rubygems.org"
gem "rails", "7.1.0"
gem "rack", "= 2.2.3"
gem "puma", "~> 6.0"
gem "pg", ">= 1.1"
gem "nokogiri"
gem "sidekiq", ">= 7.0", "< 8"
gem "bootsnap", "= 1.16.0", require: false
`)
	assertPins(t, "Gemfile", deps, map[string]pinCase{
		"rails":    {"7.1.0", true},
		"rack":     {"2.2.3", true},
		"puma":     {"6.0", false},
		"pg":       {"1.1", false},
		"nokogiri": {"", false},
		"sidekiq":  {"7.0", false},
		"bootsnap": {"1.16.0", true},
	})
}

func TestPinned_GemfileLock(t *testing.T) {
	deps, _ := parseGemfileLock("GEM\n  remote: https://rubygems.org/\n  specs:\n    rack (2.2.3)\n    nokogiri (1.15.4-x86_64-linux)\n      racc (~> 1.4)\n\nPLATFORMS\n  ruby\n")
	assertPins(t, "Gemfile.lock", deps, map[string]pinCase{
		"rack":     {"2.2.3", true},
		"nokogiri": {"1.15.4-x86_64-linux", true},
	})
}

func TestPinned_RequirementsTxt(t *testing.T) {
	deps := parseRequirementsTxt("requests==2.31.0\nflask>=2.3.0\nnumpy\npytest~=7.4.0\nDjango == 4.2.1\nurllib3==1.26.*\nidna===3.4\nsix==1.16.0,!=1.16.1\n")
	assertPins(t, "requirements.txt", deps, map[string]pinCase{
		"requests": {"2.31.0", true},
		"flask":    {"2.3.0", false},
		"numpy":    {"", false},
		"pytest":   {"7.4.0", false},
		"Django":   {"4.2.1", true},
		"urllib3":  {"1.26.*", false},
		"idna":     {"=3.4", true},
		"six":      {"1.16.0", false},
	})
}

func TestPinned_Pyproject(t *testing.T) {
	deps, err := parsePyprojectToml(`[project]
dependencies = ["requests==2.31.0", "flask>=2.3", "attrs===23.1.0", "click==8.*", "rich"]

[tool.poetry.dependencies]
python = "^3.11"
httpx = "0.25.0"
pydantic = "==2.5.0"
uvicorn = { version = "==0.24.0", extras = ["standard"] }
starlette = "^0.27.0"
`)
	if err != nil {
		t.Fatal(err)
	}
	assertPins(t, "pyproject.toml", deps, map[string]pinCase{
		"requests":  {"2.31.0", true},
		"flask":     {"2.3", false},
		"attrs":     {"23.1.0", true},
		"click":     {"8.*", false},
		"rich":      {"", false},
		"httpx":     {"0.25.0", false},
		"pydantic":  {"2.5.0", true},
		"uvicorn":   {"0.24.0", true},
		"starlette": {"0.27.0", false},
	})
}

func TestPinned_Pipfile(t *testing.T) {
	deps, err := parsePipfile("[packages]\nrequests = \"==2.31.0\"\nflask = \"*\"\ndjango = {version = \"==4.2.1\"}\nnumpy = \">=1.25\"\n\n[dev-packages]\npytest = \"==7.4.0\"\n")
	if err != nil {
		t.Fatal(err)
	}
	assertPins(t, "Pipfile", deps, map[string]pinCase{
		"requests": {"2.31.0", true},
		"flask":    {"", false},
		"django":   {"4.2.1", true},
		"numpy":    {"1.25", false},
		"pytest":   {"7.4.0", true},
	})
}

func TestPinned_CargoToml(t *testing.T) {
	deps := parseCargoToml("[dependencies]\nserde = \"1.0.190\"\nsmallvec = \"=1.6.0\"\ntokio = { version = \"= 1.32.0\", features = [\"full\"] }\nrand = { version = \"0.8\" }\nlog = \"~0.4\"\n")
	assertPins(t, "Cargo.toml", deps, map[string]pinCase{
		"serde":    {"1.0.190", false},
		"smallvec": {"=1.6.0", true},
		"tokio":    {"= 1.32.0", true},
		"rand":     {"0.8", false},
		"log":      {"~0.4", false},
	})
}
