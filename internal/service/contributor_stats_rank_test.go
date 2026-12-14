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
