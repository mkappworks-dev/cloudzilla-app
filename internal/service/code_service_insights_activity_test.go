package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	gitobj "github.com/go-git/go-git/v5/plumbing/object"

	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type insightsCommit struct {
	when   time.Time
	author string
	email  string
	lines  int
}

// A commit with lines = n rewrites f.txt to hold n lines, so its diff against the previous commit is exactly the line-count difference.
func newInsightsRepo(t *testing.T, owner, name string, commits ...insightsCommit) *CodeService {
	t.Helper()
	root := t.TempDir()
	bareDir := filepath.Join(root, owner, name+".git")
	if err := os.MkdirAll(filepath.Dir(bareDir), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.InitBareRepo(t, bareDir)
	svc := NewCodeService(czconfig.GitConfig{ReposRoot: root})
	if len(commits) == 0 {
		return svc
	}

	workDir := t.TempDir()
	work, err := gogit.PlainInit(workDir, false)
	if err != nil {
		t.Fatal(err)
	}
	wt, err := work.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range commits {
		content := strings.Repeat("line\n", c.lines)
		if err := os.WriteFile(filepath.Join(workDir, "f.txt"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := wt.Add("f.txt"); err != nil {
			t.Fatal(err)
		}
		sig := &gitobj.Signature{Name: c.author, Email: c.email, When: c.when}
		if _, err := wt.Commit("c", &gogit.CommitOptions{Author: sig, Committer: sig, AllowEmptyCommits: true}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := work.CreateRemote(&gitconfig.RemoteConfig{Name: "bare", URLs: []string{bareDir}}); err != nil {
		t.Fatal(err)
	}
	if err := work.Push(&gogit.PushOptions{
		RemoteName: "bare",
		RefSpecs:   []gitconfig.RefSpec{"refs/heads/master:refs/heads/master"},
	}); err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestWeekStart(t *testing.T) {
	est := time.FixedZone("EST", -5*3600)
	tests := []struct {
		name string
		in   time.Time
		want time.Time
	}{
		{"monday midnight", time.Date(2024, 3, 4, 0, 0, 0, 0, time.UTC), time.Date(2024, 3, 4, 0, 0, 0, 0, time.UTC)},
		{"wednesday afternoon", time.Date(2024, 3, 6, 15, 30, 0, 0, time.UTC), time.Date(2024, 3, 4, 0, 0, 0, 0, time.UTC)},
		{"sunday belongs to the week that began the Monday before", time.Date(2024, 3, 10, 23, 59, 59, 0, time.UTC), time.Date(2024, 3, 4, 0, 0, 0, 0, time.UTC)},
		{"crosses month boundary", time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC), time.Date(2024, 2, 26, 0, 0, 0, 0, time.UTC)},
		{"crosses year boundary", time.Date(2024, 1, 2, 12, 0, 0, 0, time.UTC), time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)},
		{"non-UTC input is bucketed by its UTC day", time.Date(2024, 3, 3, 20, 0, 0, 0, est), time.Date(2024, 3, 4, 0, 0, 0, 0, time.UTC)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := weekStart(tt.in)
			if !got.Equal(tt.want) || got.Location() != time.UTC {
				t.Errorf("weekStart(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestCodeService_GetCommitActivityAndFrequency(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	day := 24 * time.Hour
	svc := newInsightsRepo(t, "ada", "proj",
		insightsCommit{now.Add(-400 * day), "Old", "old@example.com", 5},
		insightsCommit{now.Add(-10 * day), "Ada", "ada@example.com", 8},
		insightsCommit{now.Add(-1 * day), "Ada", "ada@example.com", 4},
	)

	activity, err := svc.GetCommitActivity(context.Background(), FullViewOf("ada", "proj"))
	if err != nil {
		t.Fatalf("GetCommitActivity: %v", err)
	}
	if len(activity) != 52 {
		t.Fatalf("len = %d, want 52", len(activity))
	}
	if !activity[51].WeekStart.Equal(weekStart(now)) {
		t.Errorf("last bucket = %v, want current week %v", activity[51].WeekStart, weekStart(now))
	}
	total := 0
	for i, w := range activity {
		total += w.Total
		if i > 0 && !w.WeekStart.After(activity[i-1].WeekStart) {
			t.Errorf("buckets not strictly ascending at %d", i)
		}
	}
	if total != 2 {
		t.Errorf("total commits = %d, want 2 (the 400-day-old commit is outside the window)", total)
	}
	byWeek := map[time.Time]int{}
	for _, w := range activity {
		byWeek[w.WeekStart] = w.Total
	}
	if byWeek[weekStart(now.Add(-10*day))] != 1 || byWeek[weekStart(now.Add(-1*day))] != 1 {
		t.Errorf("per-week totals wrong: %v", byWeek)
	}

	freq, err := svc.GetCodeFrequency(context.Background(), FullViewOf("ada", "proj"))
	if err != nil {
		t.Fatalf("GetCodeFrequency: %v", err)
	}
	if len(freq) != 52 {
		t.Fatalf("len = %d, want 52", len(freq))
	}
	var add, del int
	byFreq := map[time.Time]CodeFrequencyWeek{}
	for _, w := range freq {
		add += w.Additions
		del += w.Deletions
		byFreq[w.WeekStart] = w
	}
	if add != 3 || del != 4 {
		t.Errorf("additions/deletions = %d/%d, want 3/4 (8 lines on top of the old commit's 5)", add, del)
	}
	if w := byFreq[weekStart(now.Add(-10*day))]; w.Additions != 3 || w.Deletions != 0 {
		t.Errorf("week of growing commit = %+v", w)
	}
	if w := byFreq[weekStart(now.Add(-1*day))]; w.Additions != 0 || w.Deletions != 4 {
		t.Errorf("week of shrinking commit = %+v", w)
	}
}

func TestCodeService_Insights_EmptyAndMissingRepo(t *testing.T) {
	t.Parallel()
	svc := newInsightsRepo(t, "ada", "empty")

	if _, err := svc.GetCommitActivity(context.Background(), FullViewOf("ada", "empty")); !errors.Is(err, ErrEmptyRepo) {
		t.Errorf("GetCommitActivity empty: err = %v, want ErrEmptyRepo", err)
	}
	if _, err := svc.GetCodeFrequency(context.Background(), FullViewOf("ada", "empty")); !errors.Is(err, ErrEmptyRepo) {
		t.Errorf("GetCodeFrequency empty: err = %v, want ErrEmptyRepo", err)
	}
	if _, err := svc.GetContributors(context.Background(), FullViewOf("ada", "empty"), "main"); err == nil {
		t.Error("GetContributors on an empty repo must fail to resolve the ref")
	}

	if _, err := svc.GetCommitActivity(context.Background(), FullViewOf("ada", "missing")); !errors.Is(err, gogit.ErrRepositoryNotExists) {
		t.Errorf("GetCommitActivity missing: err = %v, want ErrRepositoryNotExists", err)
	}
	if _, err := svc.GetCodeFrequency(context.Background(), FullViewOf("ada", "missing")); !errors.Is(err, gogit.ErrRepositoryNotExists) {
		t.Errorf("GetCodeFrequency missing: err = %v, want ErrRepositoryNotExists", err)
	}
	if _, err := svc.GetContributors(context.Background(), FullViewOf("ada", "missing"), "main"); !errors.Is(err, gogit.ErrRepositoryNotExists) {
		t.Errorf("GetContributors missing: err = %v, want ErrRepositoryNotExists", err)
	}
	if _, err := svc.GetCommitActivity(context.Background(), FullViewOf("../escape", "x")); err == nil {
		t.Error("an unsafe owner must not open a repository")
	}
}

func TestCodeService_GetContributors_AggregatesByEmailAndSorts(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	h := time.Hour
	svc := newInsightsRepo(t, "ada", "proj",
		insightsCommit{now.Add(-5 * h), "Bob", "bob@example.com", 2},
		insightsCommit{now.Add(-4 * h), "Ada", "ada@example.com", 5},
		insightsCommit{now.Add(-3 * h), "Ada Renamed", "ada@example.com", 9},
		insightsCommit{now.Add(-2 * h), "Ada", "ada@example.com", 7},
	)

	got, err := svc.GetContributors(context.Background(), FullViewOf("ada", "proj"), "master")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("contributors = %+v, want 2 (same email is one contributor)", got)
	}
	ada, bob := got[0], got[1]
	if ada.Email != "ada@example.com" || ada.Commits != 3 || bob.Email != "bob@example.com" || bob.Commits != 1 {
		t.Fatalf("order/commits wrong: %+v", got)
	}
	if _, err := svc.GetContributors(context.Background(), FullViewOf("ada", "proj"), "no-such-branch"); err == nil {
		t.Error("unknown ref must be an error")
	}
}

func TestCodeService_CommitsPerDayAndWeek_CountEveryAuthorBehindAMergeOfOldWork(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	day := 24 * time.Hour
	svc := newInsightsRepo(t, "ada", "proj",
		insightsCommit{now.Add(-2 * day), "Bob", "bob@example.com", 1},
		insightsCommit{now.Add(-400 * day), "Ada", "ada@example.com", 2},
		insightsCommit{now, "Ada", "ada@example.com", 3},
		insightsCommit{now, "Bob", "bob@example.com", 4},
	)

	days, err := svc.CommitsPerDay(context.Background(), FullViewOf("ada", "proj"), "master", 90)
	if err != nil {
		t.Fatal(err)
	}
	today := now.Truncate(day)
	if len(days) != 90 || days[today] != 2 || days[today.Add(-2*day)] != 1 || days[today.Add(-1*day)] != 0 {
		t.Errorf("days = %d, today = %d, two days ago = %d", len(days), days[today], days[today.Add(-2*day)])
	}
	weeks, err := svc.CommitsPerWeek(context.Background(), FullViewOf("ada", "proj"), "master", 12)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, n := range weeks {
		total += n
	}
	if len(weeks) != 12 || total != 3 || weeks[11] < 2 {
		t.Errorf("weeks = %v, want 3 commits, at least 2 of them in the last week", weeks)
	}
	if n, err := svc.CommitCount(context.Background(), FullViewOf("ada", "proj"), "master"); err != nil || n != 4 {
		t.Errorf("commit count = %d, %v, want 4", n, err)
	}
}

func TestCommitPeople_ReadsCoAuthorsOnce(t *testing.T) {
	t.Parallel()
	c := &gitobj.Commit{Author: gitobj.Signature{Name: "Ada", Email: "ada@example.com"}, Message: `subject

Co-Authored-By: Claude Opus <noreply@example.com>
co-authored-by: Claude <NOREPLY@example.com>
Co-authored-by: Ada <ada@example.com>
Co-authored-by: nobody
`}
	want := []commitPerson{{"Ada", "ada@example.com"}, {"Claude Opus", "noreply@example.com"}}
	if got := commitPeople(c); !slices.Equal(got, want) {
		t.Errorf("people = %v, want %v", got, want)
	}
}

func TestCommitPeople_StopsAtTheLimit(t *testing.T) {
	t.Parallel()
	var msg strings.Builder
	for i := range 3 * maxCoAuthors {
		fmt.Fprintf(&msg, "Co-authored-by: P <p%d@example.com>\n", i)
	}
	if n := len(commitPeople(&gitobj.Commit{Message: msg.String()})); n != maxCoAuthors+1 {
		t.Errorf("%d people, want %d", n, maxCoAuthors+1)
	}
}

func TestContributorName(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		uses map[string]int
		want string
	}{
		{map[string]int{"Claude Opus": 9, "Claude": 1, "Claude Code": 2}, "Claude"},
		{map[string]int{"Robert": 1, "Bob Smith": 4}, "Bob Smith"},
		{map[string]int{"": 1, "Bob": 1}, "Bob"},
		{map[string]int{"": 1}, ""},
	} {
		if got := contributorName(c.uses); got != c.want {
			t.Errorf("%v = %q, want %q", c.uses, got, c.want)
		}
	}
}

func TestRepoService_Contributors_CountsPeopleWithoutAnAccount(t *testing.T) {
	now := time.Now().UTC()
	week := 7 * 24 * time.Hour
	code := newInsightsRepo(t, "ada", "proj",
		insightsCommit{now.Add(-2 * week), "Bob", "bob@nowhere.example", 2},
		insightsCommit{now.Add(-2 * week), "Ada", "ada@nowhere.example", 5},
		insightsCommit{now, "Ada", "ada@nowhere.example", 9},
	)
	svc := NewRepoService(nil, store.NewUserStore(testutil.OpenTestDB(t)), nil, nil, code, czconfig.GitConfig{})
	ctx := context.Background()

	rows, counted, err := svc.Contributors(ctx, "ada", "proj", "master", time.Time{}, 0)
	if err != nil || counted || len(rows) != 2 || rows[0].Username != "Ada" || rows[0].HasAccount || rows[0].LinesKnown {
		t.Fatalf("before the lines are counted: %+v, %v, %v", rows, counted, err)
	}
	if !slices.Equal(rows[0].Timeline, []int{1, 0, 1}) || !slices.Equal(rows[1].Timeline, []int{1, 0, 0}) {
		t.Errorf("timelines = %v, %v", rows[0].Timeline, rows[1].Timeline)
	}
	if rows, counted, err = svc.Contributors(ctx, "ada", "proj", "master", time.Time{}, time.Minute); err != nil || !counted || !rows[0].LinesKnown || rows[0].Additions == 0 {
		t.Errorf("counted: %+v, %v, %v", rows, counted, err)
	}
	if rows, counted, err = svc.Contributors(ctx, "ada", "proj", "master", WeekWindowStart(now, 2), 0); err != nil || !counted || len(rows) != 1 || rows[0].Commits != 1 {
		t.Errorf("the last two weeks: %+v, %v, %v", rows, counted, err)
	}
}

func TestCodeService_History_DoesNotRetryATooLongWalk(t *testing.T) {
	svc := newInsightsRepo(t, "ada", "proj", insightsCommit{time.Now(), "Ada", "ada@example.com", 1})
	repo, err := svc.openRepo(context.Background(), "ada", "proj")
	if err != nil {
		t.Fatal(err)
	}
	head, _, err := resolveRef(repo, "master")
	if err != nil {
		t.Fatal(err)
	}
	svc.histories.put(head.Hash, repoHistory{tooLong: true})
	if _, err := svc.CommitCount(context.Background(), FullViewOf("ada", "proj"), "master"); !errors.Is(err, errHistoryTooLong) {
		t.Errorf("err = %v, want errHistoryTooLong", err)
	}
}
