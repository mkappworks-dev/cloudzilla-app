package service

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/utils/diff"
	"github.com/sergi/go-diff/diffmatchpatch"
)

type ContributorStat struct {
	Name       string
	Email      string
	Commits    int
	Additions  int
	Deletions  int
	HasAccount bool
	weeks      map[time.Time]int
}

type WeeklyActivity struct {
	WeekStart time.Time
	Total     int
}

type CodeFrequencyWeek struct {
	WeekStart time.Time
	Additions int
	Deletions int
}

func weekStart(t time.Time) time.Time {
	t = t.UTC()
	weekday := int(t.Weekday())
	if weekday == 0 {
		weekday = 7 // Sunday → 7 so Monday is day 1
	}
	return time.Date(t.Year(), t.Month(), t.Day()-weekday+1, 0, 0, 0, 0, time.UTC)
}

const (
	historyCacheMax    = 64
	lineCacheMax       = 200_000
	lineCountMaxWalk   = 50_000
	lineCountSlots     = 2
	lineCountMaxBlob   = 1 << 20
	lineDiffTimeout    = 500 * time.Millisecond
	maxCoAuthors       = 100
	maxHistoryPeople   = 50_000
	historyWalkSlots   = 4
	historyWalkTimeout = time.Minute
	historySlotWait    = 5 * time.Second
	maxContributors    = 100
	coAuthorTrailerKey = "co-authored-by:"
)

var errHistoryTooLong = errors.New("the history takes too long to read")

type repoHistory struct {
	tooLong      bool
	commits      int
	contributors []ContributorStat
	days         map[time.Time]int
}

type lineCount struct{ additions, deletions int }

type commitPerson struct{ name, email string }

func commitPeople(c *object.Commit) []commitPerson {
	people := []commitPerson{{c.Author.Name, c.Author.Email}}
	seen := map[string]bool{strings.ToLower(c.Author.Email): true}
	for line := range strings.Lines(c.Message) {
		if len(people) > maxCoAuthors {
			break
		}
		line = strings.TrimSpace(line)
		if len(line) < len(coAuthorTrailerKey) || !strings.EqualFold(line[:len(coAuthorTrailerKey)], coAuthorTrailerKey) {
			continue
		}
		name, rest, ok := strings.Cut(line[len(coAuthorTrailerKey):], "<")
		email, _, closed := strings.Cut(rest, ">")
		p := commitPerson{strings.TrimSpace(name), strings.TrimSpace(email)}
		if ok && closed && p.email != "" && !seen[strings.ToLower(p.email)] {
			seen[strings.ToLower(p.email)] = true
			people = append(people, p)
		}
	}
	return people
}

func contributorName(uses map[string]int) string {
	if len(uses) > 1 {
		delete(uses, "")
	}
	names := slices.Sorted(maps.Keys(uses))
	for _, short := range names {
		if !slices.ContainsFunc(names, func(n string) bool { return n != short && !strings.HasPrefix(n, short+" ") }) {
			return short
		}
	}
	return slices.MaxFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(uses[a], uses[b]), strings.Compare(b, a)) })
}

// ref must be the repo's default branch — relying on the bare repo's symbolic
// HEAD is unsafe because it can point at a branch that no longer exists.
func (s *CodeService) history(ctx context.Context, owner, repoName, ref string) (repoHistory, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return repoHistory{}, err
	}
	head, _, err := resolveRef(repo, ref)
	if err != nil {
		return repoHistory{}, err
	}
	if h, ok := s.histories.get(head.Hash); ok {
		if h.tooLong {
			return repoHistory{}, errHistoryTooLong
		}
		return h, nil
	}
	walked, err, _ := s.historyWalks.Do(head.Hash.String(), func() (any, error) {
		select {
		case s.historySlots <- struct{}{}:
			defer func() { <-s.historySlots }()
		case <-time.After(historySlotWait):
			return nil, errors.New("too many histories are being read")
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), historyWalkTimeout)
		defer cancel()
		h, err := s.walkHistory(ctx, repo, head.Hash)
		if errors.Is(err, context.DeadlineExceeded) {
			s.histories.put(head.Hash, repoHistory{tooLong: true})
			return nil, errHistoryTooLong
		}
		return h, err
	})
	if err != nil {
		return repoHistory{}, err
	}
	return walked.(repoHistory), nil
}

func (s *CodeService) walkHistory(ctx context.Context, repo *gogit.Repository, head plumbing.Hash) (repoHistory, error) {
	iter, err := repo.Log(&gogit.LogOptions{From: head})
	if err != nil {
		return repoHistory{}, err
	}
	defer iter.Close()

	h := repoHistory{days: map[time.Time]int{}}
	type contributor struct {
		stat  ContributorStat
		names map[string]int
	}
	byEmail := map[string]*contributor{}
	err = iter.ForEach(func(c *object.Commit) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		week := weekStart(c.Author.When)
		for _, p := range commitPeople(c) {
			key := strings.ToLower(p.email)
			who, ok := byEmail[key]
			if !ok && len(byEmail) >= maxHistoryPeople {
				continue
			}
			if !ok {
				who = &contributor{ContributorStat{Email: p.email, weeks: map[time.Time]int{}}, map[string]int{}}
				byEmail[key] = who
			}
			who.stat.Commits++
			who.stat.weeks[week]++
			who.names[p.name]++
		}
		h.commits++
		h.days[c.Author.When.UTC().Truncate(24*time.Hour)]++
		return nil
	})
	if err != nil {
		return repoHistory{}, err
	}
	for _, who := range byEmail {
		who.stat.Name = contributorName(who.names)
		h.contributors = append(h.contributors, who.stat)
	}
	sortContributorStats(h.contributors)
	h.contributors = slices.Clone(h.contributors[:min(len(h.contributors), maxContributors)])
	s.histories.put(head, h)
	return h, nil
}

func (s *CodeService) GetContributors(ctx context.Context, owner, repoName, ref string) ([]ContributorStat, error) {
	h, err := s.history(ctx, owner, repoName, ref)
	if err != nil {
		return nil, err
	}
	return slices.Clone(h.contributors), nil
}

func (s *CodeService) linesByEmail(ctx context.Context, owner, repoName, ref string, budget time.Duration) (lines map[string]lineCount, complete bool, err error) {
	h, err := s.history(ctx, owner, repoName, ref)
	if err != nil {
		return nil, false, err
	}
	if h.commits > lineCountMaxWalk {
		return nil, true, nil
	}
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return nil, false, err
	}
	head, _, err := resolveRef(repo, ref)
	if err != nil {
		return nil, false, err
	}
	iter, err := repo.Log(&gogit.LogOptions{From: head.Hash})
	if err != nil {
		return nil, false, err
	}
	defer iter.Close()
	if budget > 0 {
		select {
		case s.lineSlots <- struct{}{}:
			defer func() { <-s.lineSlots }()
		default:
			budget = 0
		}
	}
	deadline := time.Now().Add(budget)
	countCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	counted := false
	lines, complete = map[string]lineCount{}, true
	err = iter.ForEach(func(c *object.Commit) error {
		if c.NumParents() > 1 {
			return nil
		}
		n, ok := s.lines.get(c.Hash)
		if !ok {
			if ctx.Err() != nil || !time.Now().Before(deadline) {
				complete = false
				return storer.ErrStop
			}
			n = countLines(countCtx, repo, c)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if countCtx.Err() != nil && counted {
				complete = false
				return storer.ErrStop
			}
			counted = true
			s.lines.put(c.Hash, n)
		}
		for _, p := range commitPeople(c) {
			key := strings.ToLower(p.email)
			lines[key] = lineCount{lines[key].additions + n.additions, lines[key].deletions + n.deletions}
		}
		return nil
	})
	return lines, complete, err
}

func countLines(ctx context.Context, repo *gogit.Repository, c *object.Commit) (n lineCount) {
	changes, err := firstParentChanges(ctx, c)
	if err != nil {
		return n
	}
	for _, change := range changes {
		if size, err := changedBlobBytes(repo, object.Changes{change}, lineCountMaxBlob); err != nil || size > lineCountMaxBlob {
			continue
		}
		deadline, ok := ctx.Deadline()
		left := time.Until(deadline)
		if !ok {
			left = lineDiffTimeout
		}
		if ctx.Err() != nil || left <= 0 {
			return n
		}
		file, err := changedLines(change, min(left, lineDiffTimeout))
		if err != nil {
			continue
		}
		n.additions += file.additions
		n.deletions += file.deletions
	}
	return n
}

func changedLines(change *object.Change, timeout time.Duration) (n lineCount, err error) {
	from, to, err := change.Files()
	if err != nil {
		return n, err
	}
	var text [2]string
	for i, f := range []*object.File{from, to} {
		if f == nil {
			continue
		}
		if binary, err := f.IsBinary(); err != nil || binary {
			return n, err
		}
		if text[i], err = f.Contents(); err != nil {
			return n, err
		}
	}
	for _, d := range diff.DoWithTimeout(text[0], text[1], timeout) {
		lines := strings.Count(d.Text, "\n")
		if d.Text != "" && !strings.HasSuffix(d.Text, "\n") {
			lines++
		}
		switch d.Type {
		case diffmatchpatch.DiffInsert:
			n.additions += lines
		case diffmatchpatch.DiffDelete:
			n.deletions += lines
		}
	}
	return n, nil
}

func (s *CodeService) CommitCount(ctx context.Context, owner, repoName, ref string) (int, error) {
	h, err := s.history(ctx, owner, repoName, ref)
	return h.commits, err
}

func (s *CodeService) CommitsPerDay(ctx context.Context, owner, repoName, ref string, days int) (map[time.Time]int, error) {
	h, err := s.history(ctx, owner, repoName, ref)
	if err != nil && !errors.Is(err, ErrEmptyRepo) {
		return nil, err
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	out := make(map[time.Time]int, days)
	for i := range days {
		day := today.AddDate(0, 0, -i)
		out[day] = h.days[day]
	}
	return out, nil
}

func (s *CodeService) CommitsPerWeek(ctx context.Context, owner, repoName, ref string, weeks int) ([]int, error) {
	h, err := s.history(ctx, owner, repoName, ref)
	if err != nil && !errors.Is(err, ErrEmptyRepo) {
		return nil, err
	}
	out := make([]int, weeks)
	first := weekStart(time.Now()).AddDate(0, 0, -7*(weeks-1))
	for day, n := range h.days {
		if i := int(weekStart(day).Sub(first).Hours()) / (7 * 24); !day.Before(first) && i < weeks {
			out[i] += n
		}
	}
	return out, nil
}

func (s *CodeService) GetCommitActivity(ctx context.Context, owner, repoName string) ([]WeeklyActivity, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return nil, err
	}
	head, err := repo.Head()
	if err != nil {
		return nil, ErrEmptyRepo
	}
	iter, err := repo.Log(&gogit.LogOptions{From: head.Hash()})
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	cutoff := time.Now().UTC().Add(-52 * 7 * 24 * time.Hour)
	buckets := map[time.Time]int{}
	err = iter.ForEach(func(c *object.Commit) error {
		if c.Author.When.Before(cutoff) {
			return storer.ErrStop
		}
		ws := weekStart(c.Author.When)
		buckets[ws]++
		return nil
	})
	if err != nil && !errors.Is(err, storer.ErrStop) {
		return nil, err
	}

	now := time.Now().UTC()
	out := make([]WeeklyActivity, 52)
	for i := 51; i >= 0; i-- {
		ws := weekStart(now.Add(-time.Duration(i) * 7 * 24 * time.Hour))
		out[51-i] = WeeklyActivity{WeekStart: ws, Total: buckets[ws]}
	}
	return out, nil
}

func (s *CodeService) GetCodeFrequency(ctx context.Context, owner, repoName string) ([]CodeFrequencyWeek, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return nil, err
	}
	head, err := repo.Head()
	if err != nil {
		return nil, ErrEmptyRepo
	}
	iter, err := repo.Log(&gogit.LogOptions{From: head.Hash()})
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	cutoff := time.Now().UTC().Add(-52 * 7 * 24 * time.Hour)
	type weekStat struct{ add, del int }
	buckets := map[time.Time]*weekStat{}
	err = iter.ForEach(func(c *object.Commit) error {
		if c.Author.When.Before(cutoff) {
			return storer.ErrStop
		}
		ws := weekStart(c.Author.When)
		if _, ok := buckets[ws]; !ok {
			buckets[ws] = &weekStat{}
		}
		fileStats, err := c.Stats()
		if err != nil {
			return nil
		}
		for _, fs := range fileStats {
			buckets[ws].add += fs.Addition
			buckets[ws].del += fs.Deletion
		}
		return nil
	})
	if err != nil && !errors.Is(err, storer.ErrStop) {
		return nil, err
	}

	now := time.Now().UTC()
	out := make([]CodeFrequencyWeek, 52)
	for i := 51; i >= 0; i-- {
		ws := weekStart(now.Add(-time.Duration(i) * 7 * 24 * time.Hour))
		var add, del int
		if b, ok := buckets[ws]; ok {
			add, del = b.add, b.del
		}
		out[51-i] = CodeFrequencyWeek{WeekStart: ws, Additions: add, Deletions: del}
	}
	return out, nil
}
