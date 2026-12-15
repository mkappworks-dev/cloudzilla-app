package service

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func assertDeps(t *testing.T, got, want []model.RepoDependency) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("[%d] got %+v, want %+v", i, got[i], w)
		}
	}
}

func TestParseGemfileLock(t *testing.T) {
	input := `GIT
  remote: https://example.com/x.git
  specs:
    vendored (0.1.0)

GEM
  remote: https://rubygems.org/
  specs:
    actionpack (7.1.3)
      rack (~> 2.2)
      rails-html-sanitizer (~> 1.6)
    nokogiri (1.16.2-x86_64-linux)
    rack (2.2.8)

PLATFORMS
  x86_64-linux

DEPENDENCIES
  actionpack
  nokogiri
`
	got, err := parseGemfileLock(input)
	if err != nil {
		t.Fatal(err)
	}
	assertDeps(t, got, []model.RepoDependency{
		{PackageMgr: "rubygems", Package: "actionpack", Version: "7.1.3", Pinned: true},
		{PackageMgr: "rubygems", Package: "nokogiri", Version: "1.16.2-x86_64-linux", Pinned: true},
		{PackageMgr: "rubygems", Package: "rack", Version: "2.2.8", Pinned: true},
	})
}

func TestParseGemfile(t *testing.T) {
	input := `source "https://rubygems.org"
# gem "commented"

gem "rails", "~> 7.1.0"
gem 'puma', '>= 5.0', '< 7'
gem "rake" # build tasks
gem "bootsnap", require: false
gem "pry", group: :development

group :development, :test do
  gem "rspec"
  platforms :ruby do
    gem "byebug", "1.2.3"
  end
end

gem("sidekiq", "7.0")
`
	got, err := parseGemfile(input)
	if err != nil {
		t.Fatal(err)
	}
	assertDeps(t, got, []model.RepoDependency{
		{PackageMgr: "rubygems", Package: "rails", Version: "7.1.0"},
		{PackageMgr: "rubygems", Package: "puma", Version: "5.0"},
		{PackageMgr: "rubygems", Package: "rake"},
		{PackageMgr: "rubygems", Package: "bootsnap"},
		{PackageMgr: "rubygems", Package: "pry", IsDev: true},
		{PackageMgr: "rubygems", Package: "rspec", IsDev: true},
		{PackageMgr: "rubygems", Package: "byebug", Version: "1.2.3", IsDev: true, Pinned: true},
		{PackageMgr: "rubygems", Package: "sidekiq", Version: "7.0", Pinned: true},
	})
}
