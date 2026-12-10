package handler

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestFilterReposByQuery_MatchesNameOrDescriptionCaseInsensitively(t *testing.T) {
	repos := []model.Repository{
		{Name: "Web-App", Description: "frontend"},
		{Name: "engine", Description: "Renders WEB pages"},
		{Name: "docs"},
	}
	if got := filterReposByQuery(repos, "web"); len(got) != 2 || got[0].Name != "Web-App" || got[1].Name != "engine" {
		t.Errorf("filter web = %v, want Web-App and engine", got)
	}
	if got := filterReposByQuery(repos, ""); len(got) != 3 {
		t.Errorf("empty query = %d repos, want all 3", len(got))
	}
	if got := filterReposByQuery(repos, "zzz"); len(got) != 0 {
		t.Errorf("filter zzz = %v, want none", got)
	}
}
