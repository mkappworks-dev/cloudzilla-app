package handler

import (
	"slices"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestFilterRepos_MatchesNameOrDescriptionCaseInsensitively(t *testing.T) {
	repos := []model.Repository{
		{Name: "Web-App", Description: "frontend"},
		{Name: "engine", Description: "Renders WEB pages"},
		{Name: "docs"},
	}
	if got := filterRepos(repos, "web", ""); len(got) != 2 || got[0].Name != "Web-App" || got[1].Name != "engine" {
		t.Errorf("filter web = %v, want Web-App and engine", got)
	}
	if got := filterRepos(repos, "", ""); len(got) != 3 {
		t.Errorf("empty query = %d repos, want all 3", len(got))
	}
	if got := filterRepos(repos, "zzz", ""); len(got) != 0 {
		t.Errorf("filter zzz = %v, want none", got)
	}
}

func TestFilterRepos_Visibility(t *testing.T) {
	repos := []model.Repository{{Name: "web"}, {Name: "web-admin", Private: true}, {Name: "docs"}}
	for _, c := range []struct {
		q, status string
		want      []string
	}{
		{"", "public", []string{"web", "docs"}},
		{"", "private", []string{"web-admin"}},
		{"web", "public", []string{"web"}},
		{"", "bogus", []string{"web", "web-admin", "docs"}},
	} {
		var got []string
		for _, r := range filterRepos(repos, c.q, c.status) {
			got = append(got, r.Name)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("filter q=%q status=%q = %v, want %v", c.q, c.status, got, c.want)
		}
	}
}
