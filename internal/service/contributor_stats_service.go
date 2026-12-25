package service

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const contributorMaxWeeks = 520

type ContributorStatsService struct {
	stats *store.ContributorStatsStore
	users *store.UserStore
}

func NewContributorStatsService(stats *store.ContributorStatsStore, users *store.UserStore) *ContributorStatsService {
	return &ContributorStatsService{stats: stats, users: users}
}

type ContributorWithTimeline struct {
	Username   string
	HasAccount bool
	Commits    int
	Additions  int
	Deletions  int
	LinesKnown bool
	// Timeline counts commits per week from FirstWeek, the same weeks for every contributor.
	Timeline  []int
	FirstWeek time.Time
}

// WeekWindowStart is the Monday (UTC) that opens the last n calendar weeks, the current one included: the first bucket
// of every weekly series.
func WeekWindowStart(now time.Time, weeks int) time.Time {
	return store.MondayUTC(now).AddDate(0, 0, -7*(weeks-1))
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
