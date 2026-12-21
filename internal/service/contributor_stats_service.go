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

// WeekWindowStart is the Monday (UTC) that opens the last n calendar weeks, the current one included: the first bucket
// of every weekly series.
func WeekWindowStart(now time.Time, weeks int) time.Time {
	return store.MondayUTC(now).AddDate(0, 0, -7*(weeks-1))
}

func (s *ContributorStatsService) ForRepo(ctx context.Context, repoID int64) ([]ContributorWithTimeline, error) {
	return s.ForRepoSince(ctx, repoID, time.Time{})
}

// ForRepoSince counts only weeks starting at or after since, which should be a WeekWindowStart: the stats are weekly.
func (s *ContributorStatsService) ForRepoSince(ctx context.Context, repoID int64, since time.Time) ([]ContributorWithTimeline, error) {
	rows, err := s.stats.ListForRepo(ctx, repoID)
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(r store.ContributorWeekStat) bool { return r.Week.Before(since) })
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

// rankContributors orders with compareContributors: the groups come out of a map, so without the tie-break equal
// counts swap places on every load.
func rankContributors(out []ContributorWithTimeline) {
	slices.SortFunc(out, func(a, b ContributorWithTimeline) int {
		return compareContributors(a.Commits, a.Username, "", b.Commits, b.Username, "")
	})
}

// compareContributors is the one contributor order: commits descending, then name, then email for authors who share
// a name. The sidebar and the Contributors page must agree on it.
func compareContributors(aCommits int, aName, aEmail string, bCommits int, bName, bEmail string) int {
	if aCommits != bCommits {
		return bCommits - aCommits
	}
	if c := strings.Compare(aName, bName); c != 0 {
		return c
	}
	return strings.Compare(aEmail, bEmail)
}

func (s *ContributorStatsService) IngestCommit(ctx context.Context, repoID, userID int64, when time.Time, sha string, additions, deletions int) error {
	return s.stats.IngestCommitTx(ctx, repoID, userID, sha, when, additions, deletions)
}

func sortContributorStats(stats []ContributorStat) {
	slices.SortFunc(stats, func(a, b ContributorStat) int {
		return compareContributors(a.Commits, a.Name, a.Email, b.Commits, b.Name, b.Email)
	})
}
