package service

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func TestRankContributors_TiesBreakByUsername(t *testing.T) {
	commits := map[string]int{"siteadmin": 8, "beatriz": 8, "amara": 4, "anika": 4, "zed": 1}
	want := []string{"beatriz", "siteadmin", "amara", "anika", "zed"}

	for range 50 {
		var in []ContributorWithTimeline
		for name, n := range commits {
			in = append(in, ContributorWithTimeline{Username: name, Commits: n})
		}
		rand.Shuffle(len(in), func(i, j int) { in[i], in[j] = in[j], in[i] })
		rankContributors(in)

		var got []string
		for _, c := range in {
			got = append(got, c.Username)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
}

func TestContributorOrder_SameOnEveryPath(t *testing.T) {
	stats := []ContributorStat{
		{Name: "zed", Email: "z@x", Commits: 5},
		{Name: "amara", Email: "a2@x", Commits: 5},
		{Name: "amara", Email: "a1@x", Commits: 5},
		{Name: "beatriz", Email: "b@x", Commits: 9},
	}
	want := []string{"b@x", "a1@x", "a2@x", "z@x"}

	for range 50 {
		rand.Shuffle(len(stats), func(i, j int) { stats[i], stats[j] = stats[j], stats[i] })
		sorted := slices.Clone(stats)
		sortContributorStats(sorted)

		var got []string
		for _, c := range sorted {
			got = append(got, c.Email)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("sidebar order = %v, want %v", got, want)
		}

		var page []ContributorWithTimeline
		for _, c := range stats {
			page = append(page, ContributorWithTimeline{Username: c.Name, Commits: c.Commits})
		}
		rankContributors(page)
		for i, c := range page {
			if c.Username != sorted[i].Name {
				t.Fatalf("page position %d = %s, sidebar = %s", i, c.Username, sorted[i].Name)
			}
		}
	}
}
