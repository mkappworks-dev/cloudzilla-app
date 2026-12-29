package seed

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestSortedTimes_UsesTheSameShareOfTheStreamWhateverTheClock(t *testing.T) {
	const saturday = 3
	next := func(from, to time.Time) uint64 {
		rng := rand.New(rand.NewPCG(7, 8))
		sortedTimes(rng, from, to, 20)
		return rng.Uint64()
	}
	day := func(d int) time.Time { return testStart.AddDate(0, 0, d) }
	want := next(day(0), day(1))
	for name, window := range map[string][2]time.Time{
		"a weekend":        {day(saturday), day(saturday + 1)},
		"a year":           {testStart, testEnd},
		"an empty window":  {testStart, testStart},
		"a reversed one":   {testEnd, testStart},
		"a rejecting span": {testStart, testStart.Add(1<<62 + 1)},
	} {
		if got := next(window[0], window[1]); got != want {
			t.Errorf("%s: the next draw is %d, want %d", name, got, want)
		}
	}
}

func TestBuildHistory_ClockMovesOnlyTheDates(t *testing.T) {
	content := func(shift time.Duration) []string {
		spec := testSpec()
		spec.Start, spec.End = spec.Start.Add(shift), spec.End.Add(shift)
		repo, res := build(t, spec, 3)
		return refContent(t, repo, res)
	}
	want := content(0)
	for h := 5; h < 7*24; h += 5 {
		if got := content(time.Duration(h) * time.Hour); !slices.Equal(got, want) {
			t.Fatalf("%d hours later the history differs:\n%q\nwant\n%q", h, got, want)
		}
	}
}

func refContent(t *testing.T, repo *gogit.Repository, res historyResult) []string {
	t.Helper()
	tips := map[string]plumbing.Hash{"main": res.MainTip}
	for _, f := range res.Features {
		tips[f.Branch] = f.Tip
	}
	var out []string
	for branch, tip := range tips {
		for _, c := range commitsFrom(t, repo, tip) {
			out = append(out, fmt.Sprintf("%s %s %s %s", branch, c.TreeHash, c.Author.Name, c.Message))
		}
	}
	slices.Sort(out)
	return out
}

// Runs only the steps that decide which repositories exist: a full seed at every clock time would take minutes.
func TestSeedRepos_ClockMovesOnlyTheDates(t *testing.T) {
	world := func(now time.Time) ([]string, Report) {
		db, root := testutil.OpenFreshTestDB(t), t.TempDir()
		svcs := service.New(store.New(db), &config.Config{
			Auth: config.AuthConfig{JWTSecret: "seed-test-secret-0123456789abcdef", JWTExpiry: time.Hour, CookieName: "cz_seed_test"},
			Git:  config.GitConfig{ReposRoot: root},
		})
		s := &seeder{
			ctx: context.Background(), svcs: svcs, root: root, rng: rand.New(rand.NewPCG(7, 8)),
			opts: Options{Users: 3, Orgs: 1, Repos: 2, Seed: 7, Password: DefaultPassword, Now: now, Log: io.Discard},
		}
		for _, step := range []func() error{s.seedPeople, s.seedOrgs, s.seedRepos, s.seedFork} {
			if err := step(); err != nil {
				t.Fatal(err)
			}
		}
		var out []string
		rows, err := db.Query(`SELECT format('%s/%s private=%s fork=%s %s', owner_name, name, private, fork_of_id IS NOT NULL, description) FROM repositories
			UNION ALL SELECT format('%s@%s %s', u.username, c.repo_id, c.role) FROM permissions c JOIN users u ON u.id = c.user_id`)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			out = append(out, line)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		slices.Sort(out)
		return out, s.report
	}

	// Two evening times and a Saturday, which drew different amounts from the shared stream when it also fed the dates.
	want, wantReport := world(time.Date(2026, 12, 29, 19, 5, 0, 0, time.UTC))
	for _, now := range []time.Time{
		time.Date(2026, 12, 29, 20, 5, 30, 0, time.UTC),
		time.Date(2026, 12, 26, 3, 0, 0, 0, time.UTC),
	} {
		got, report := world(now)
		if !slices.Equal(got, want) || report != wantReport {
			t.Errorf("at %s:\n%q %+v\nwant\n%q %+v", now, got, report, want, wantReport)
		}
	}
	if wantReport.Repos != 3 {
		t.Errorf("repositories = %d, want 2 and a fork", wantReport.Repos)
	}
}
