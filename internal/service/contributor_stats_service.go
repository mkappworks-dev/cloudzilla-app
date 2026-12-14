package service

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type ContributorStatsService struct {
	stats *store.ContributorStatsStore
	users *store.UserStore
}

func NewContributorStatsService(stats *store.ContributorStatsStore, users *store.UserStore) *ContributorStatsService {
	return &ContributorStatsService{stats: stats, users: users}
}

type ContributorWithTimeline struct {
	Username  string
	Commits   int
	Additions int
	Deletions int
	// Timeline counts commits per week from FirstWeek, the same weeks for every contributor.
	Timeline  []int
	FirstWeek time.Time
}

func (s *ContributorStatsService) ForRepo(ctx context.Context, repoID int64) ([]ContributorWithTimeline, error) {
	rows, err := s.stats.ListForRepo(ctx, repoID)
	if err != nil {
		return nil, err
	}
	type bucket struct {
		commits, additions, deletions int
		timeline                      map[time.Time]int
	}
	groups := make(map[int64]*bucket)
	names := make(map[int64]string)
	var minWeek, maxWeek time.Time
	for _, r := range rows {
		g, ok := groups[r.UserID]
		if !ok {
			g = &bucket{timeline: map[time.Time]int{}}
			groups[r.UserID] = g
			names[r.UserID] = r.Username
		}
		g.commits += r.Commits
		g.additions += r.Additions
		g.deletions += r.Deletions
		g.timeline[r.Week] = r.Commits
		if minWeek.IsZero() || r.Week.Before(minWeek) {
			minWeek = r.Week
		}
		if r.Week.After(maxWeek) {
			maxWeek = r.Week
		}
	}
	var out []ContributorWithTimeline
	for uid, g := range groups {
		var tl []int
		if !minWeek.IsZero() {
			for w := minWeek; !w.After(maxWeek); w = w.AddDate(0, 0, 7) {
				tl = append(tl, g.timeline[w])
			}
		}
		out = append(out, ContributorWithTimeline{
			Username:  names[uid],
			Commits:   g.commits,
			Additions: g.additions,
			Deletions: g.deletions,
			Timeline:  tl,
			FirstWeek: minWeek,
		})
	}
	rankContributors(out)
	return out, nil
}

// rankContributors orders by commits, most first, then by username: the groups come out of a map, so without the
// tie-break equal counts swap places on every load.
func rankContributors(out []ContributorWithTimeline) {
	slices.SortFunc(out, func(a, b ContributorWithTimeline) int {
		if a.Commits != b.Commits {
			return b.Commits - a.Commits
		}
		return strings.Compare(a.Username, b.Username)
	})
}

func (s *ContributorStatsService) IngestCommit(ctx context.Context, repoID, userID int64, when time.Time, sha string, additions, deletions int) error {
	return s.stats.IngestCommitTx(ctx, repoID, userID, sha, when, additions, deletions)
}
