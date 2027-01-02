package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func (s *RepoService) TopContributors(ctx context.Context, owner, name, ref string, limit int) ([]ContributorStat, error) {
	if s.code == nil {
		return nil, nil
	}
	all, err := s.code.GetContributors(ctx, FullViewOf(owner, name), ref)
	if err != nil {
		return nil, err
	}
	if all, err = s.mergeContributorsByUser(ctx, all); err != nil {
		return nil, err
	}
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}

func (s *RepoService) Contributors(ctx context.Context, owner, name, ref string, since time.Time, lineBudget time.Duration) (out []ContributorWithTimeline, linesComplete bool, err error) {
	stats, err := s.code.GetContributors(ctx, FullViewOf(owner, name), ref)
	if errors.Is(err, ErrEmptyRepo) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	lines, linesComplete, err := s.code.linesByEmail(ctx, FullViewOf(owner, name), ref, lineBudget)
	if err != nil {
		return nil, false, err
	}
	for i, c := range stats {
		n := lines[strings.ToLower(c.Email)]
		stats[i].Additions, stats[i].Deletions = n.additions, n.deletions
	}
	if stats, err = s.mergeContributorsByUser(ctx, stats); err != nil {
		return nil, false, err
	}
	last := weekStart(time.Now())
	first := last
	for _, c := range stats {
		for week := range c.weeks {
			if week.Before(first) {
				first = week
			}
		}
	}
	if oldest := last.AddDate(0, 0, -7*(contributorMaxWeeks-1)); first.Before(oldest) {
		first = oldest
	}
	if first.Before(since) {
		first = since
	}
	for _, c := range stats {
		row := ContributorWithTimeline{Username: c.Name, HasAccount: c.HasAccount, Commits: c.Commits, Additions: c.Additions, Deletions: c.Deletions,
			LinesKnown: linesComplete && lines != nil, FirstWeek: first}
		inWindow := 0
		for week := first; !week.After(last); week = week.AddDate(0, 0, 7) {
			row.Timeline = append(row.Timeline, c.weeks[week])
			inWindow += c.weeks[week]
		}
		if !since.IsZero() {
			if row.Commits = inWindow; inWindow == 0 {
				continue
			}
		}
		out = append(out, row)
	}
	rankContributors(out)
	return out, linesComplete, nil
}

// Git groups contributors by author email, so a user's pushed commits and their
// noreply-authored web commits arrive as separate entries. Merged entries take the
// username as Name because the sidebar links each avatar to "/"+Name.
func (s *RepoService) mergeContributorsByUser(ctx context.Context, stats []ContributorStat) ([]ContributorStat, error) {
	merged := make([]ContributorStat, 0, len(stats))
	indexByUser := make(map[int64]int)
	for _, c := range stats {
		u, err := userByAuthorEmail(ctx, s.users, c.Email)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if u == nil {
			merged = append(merged, c)
			continue
		}
		if i, ok := indexByUser[u.ID]; ok {
			merged[i].Commits += c.Commits
			merged[i].Additions += c.Additions
			merged[i].Deletions += c.Deletions
			merged[i].weeks = maps.Clone(merged[i].weeks)
			for week, n := range c.weeks {
				merged[i].weeks[week] += n
			}
			continue
		}
		c.Name, c.HasAccount = u.Username, true
		indexByUser[u.ID] = len(merged)
		merged = append(merged, c)
	}
	sortContributorStats(merged)
	return merged, nil
}

type postReceiveCommit struct {
	AuthorEmail string
	AuthorTime  time.Time
	SHA         string
}

// Returns an aggregate error only when every walk fails, so a stuck repo doesn't go silent.
func (s *RepoService) OnPostReceive(ctx context.Context, repo *model.Repository, gitRepo *gogit.Repository, pusherID int64, commands []*packp.Command) error {
	s.quota.Recompute(repo)
	s.syncForkPulls(ctx, repo, pusherID, commands)
	if s.contributorStats == nil || gitRepo == nil || repo == nil {
		return nil
	}
	counted, err := s.countPushed(ctx, repo, gitRepo, commands)
	if err != nil || !counted {
		return err
	}

	if s.pulls != nil {
		for _, cmd := range commands {
			if cmd == nil || !strings.HasPrefix(cmd.Name.String(), "refs/heads/") || cmd.Action() == packp.Delete {
				continue
			}
			branch := strings.TrimPrefix(cmd.Name.String(), "refs/heads/")
			if err := s.pulls.UpdateHeadSHAByBranch(ctx, repo.ID, branch, cmd.New.String()); err != nil {
				slog.Warn("post-receive: update PR head sha failed",
					"repo_id", repo.ID, "branch", branch, "error", err)
			}
		}
	}

	s.updateLanguage(ctx, repo)
	return nil
}

func (s *RepoService) updateLanguage(ctx context.Context, repo *model.Repository) {
	if s.language == nil || repo.OwnerName == "" || repo.DefaultBranch == "" {
		return
	}
	top, err := s.language.TopLanguageFor(ctx, repo, repo.DefaultBranch)
	if err != nil {
		slog.Warn("language composition failed", "repo_id", repo.ID, "error", err)
	} else if err := s.repos.UpdatePrimaryLanguage(ctx, repo.ID, top); err != nil {
		slog.Error("update primary language failed", "repo_id", repo.ID, "error", err)
	}
}

// countPushed adds the pushed commits to the statistics, which everybody sees, so those of a private branch wait until
// something publishes them. It reports false when the commands brought no commit.
func (s *RepoService) countPushed(ctx context.Context, repo *model.Repository, gitRepo *gogit.Repository, commands []*packp.Command) (bool, error) {
	if s.contributorStats == nil {
		return false, nil
	}
	seen := make(map[plumbing.Hash]struct{})
	var commits []postReceiveCommit
	var walkAttempts, walkFailures int
	for _, cmd := range commands {
		if cmd == nil {
			continue
		}
		if !strings.HasPrefix(cmd.Name.String(), "refs/heads/") {
			continue
		}
		if cmd.Action() == packp.Delete {
			continue
		}
		walkAttempts++
		walkErr := forEachPushedCommit(gitRepo, cmd, func(c *object.Commit) error {
			if _, dup := seen[c.Hash]; dup {
				return nil
			}
			seen[c.Hash] = struct{}{}
			commits = append(commits, postReceiveCommit{
				AuthorEmail: c.Author.Email,
				AuthorTime:  c.Author.When,
				SHA:         c.Hash.String(),
			})
			return nil
		})
		if walkErr != nil {
			walkFailures++
			slog.Warn("post-receive: commit walk failed",
				"repo_id", repo.ID, "ref", cmd.Name.String(), "new", cmd.New.String(), "error", walkErr)
		}
	}
	if walkAttempts > 0 && walkFailures == walkAttempts {
		return false, fmt.Errorf("commit stats: all %d branch walks failed (repo_id=%d)", walkAttempts, repo.ID)
	}
	if s.code != nil && repo.OwnerName != "" {
		public := FullView(repo)
		if s.code.refAccess != nil {
			var err error
			if public, err = s.code.refAccess.PublicView(ctx, repo); err != nil {
				slog.Error("post-receive: private branches unavailable; counting no commits", "repo_id", repo.ID, "error", err)
			}
		}
		isPublic := public.commitCheck(ctx, gitRepo)
		for _, c := range commits {
			if ok, err := isPublic(plumbing.NewHash(c.SHA)); err != nil || !ok {
				if err != nil {
					slog.Warn("post-receive: commit not counted", "repo_id", repo.ID, "sha", c.SHA, "error", err)
				}
				continue
			}
			user, err := userByAuthorEmail(ctx, s.users, c.AuthorEmail)
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				slog.Warn("post-receive: contributor lookup by email failed",
					"repo_id", repo.ID, "sha", c.SHA, "email", c.AuthorEmail, "error", err)
				continue
			}
			if user == nil {
				continue
			}
			detail, err := s.code.GetCommit(ctx, FullView(repo), c.SHA)
			if err != nil {
				slog.Warn("post-receive: load commit detail for contributor stats failed",
					"repo_id", repo.ID, "sha", c.SHA, "error", err)
				continue
			}
			if err := s.contributorStats.IngestCommit(ctx, repo.ID, user.ID, c.AuthorTime, c.SHA,
				detail.TotalAdded, detail.TotalDeleted); err != nil {
				slog.Warn("post-receive: contributor stats ingest failed",
					"repo_id", repo.ID, "sha", c.SHA, "user_id", user.ID, "error", err)
			}
		}
	}

	return len(commits) > 0, nil
}

const (
	pushSummaryCommitCap = 3
	pushSummaryWalkCap   = 50 // bounds the walk so a new-branch push doesn't count all of history
)

func (s *RepoService) PushSummaries(gitRepo *gogit.Repository, commands []*packp.Command) []model.PushSummary {
	if gitRepo == nil {
		return nil
	}
	var summaries []model.PushSummary
	for _, cmd := range commands {
		if cmd == nil || !strings.HasPrefix(cmd.Name.String(), "refs/heads/") || cmd.Action() == packp.Delete {
			continue
		}
		var commits []model.CommitSummary
		total := 0
		newBranch := cmd.Action() == packp.Create
		walkErr := forEachPushedCommit(gitRepo, cmd, func(c *object.Commit) error {
			if newBranch && total >= pushSummaryWalkCap {
				return storer.ErrStop
			}
			total++
			if len(commits) < pushSummaryCommitCap {
				commits = append(commits, model.CommitSummary{
					SHA:     c.Hash.String()[:7],
					Message: commitSubject(c.Message),
				})
			}
			return nil
		})
		if walkErr != nil {
			slog.Warn("push summary: commit walk failed", "ref", cmd.Name.String(), "error", walkErr)
		}
		if total == 0 {
			continue
		}
		summaries = append(summaries, model.PushSummary{
			Branch:      strings.TrimPrefix(cmd.Name.String(), "refs/heads/"),
			CommitTotal: total,
			Commits:     commits,
		})
	}
	return summaries
}

// fn returns storer.ErrStop to end the walk. A new branch has no old tip to stop at, so fn sees all of its history.
func forEachPushedCommit(gitRepo *gogit.Repository, cmd *packp.Command, fn func(*object.Commit) error) error {
	if cmd.Action() == packp.Create {
		iter, err := gitRepo.Log(&gogit.LogOptions{From: cmd.New})
		if err != nil {
			return err
		}
		defer iter.Close()
		return iter.ForEach(fn)
	}
	commits, err := commitRange(gitRepo, cmd.Old, cmd.New)
	if err != nil {
		return err
	}
	for _, c := range commits {
		err := fn(c)
		if errors.Is(err, storer.ErrStop) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func commitSubject(message string) string {
	line, _, _ := strings.Cut(message, "\n")
	return strings.TrimSpace(line)
}

// A failure leaves that PR on its old head, which is still a consistent one.
func (s *RepoService) syncForkPulls(ctx context.Context, repo *model.Repository, pusherID int64, commands []*packp.Command) {
	if s.pulls == nil || s.code == nil || repo == nil {
		return
	}
	for _, cmd := range commands {
		if cmd == nil || !strings.HasPrefix(cmd.Name.String(), "refs/heads/") {
			continue
		}
		branch := strings.TrimPrefix(cmd.Name.String(), "refs/heads/")
		if cmd.Action() == packp.Delete {
			s.CloseForkPullsOfBranch(ctx, repo, branch, pusherID)
			continue
		}
		prs, err := s.pulls.ListOpenFromHead(ctx, repo.ID, branch)
		if err != nil {
			slog.Warn("post-receive: list fork pull requests failed", "repo_id", repo.ID, "branch", branch, "error", err)
			continue
		}
		for _, pr := range prs {
			if s.follows(ctx, pr, pusherID) {
				s.syncForkPull(ctx, repo, branch, pr, headPush{by: pusherID, from: cmd.Old, to: cmd.New})
			}
		}
	}
}

func (s *RepoService) follows(ctx context.Context, pr model.PullRequest, pusherID int64) bool {
	if s.bans == nil {
		return true
	}
	banned, err := s.bans.Banned(ctx, pr.RepoID, pr.AuthorID, pusherID)
	if err != nil {
		slog.Error("fork pull request not moved: ban check failed", "pull_id", pr.ID, "error", err)
		return false
	}
	if banned {
		return false
	}
	isPerson, err := s.users.IsPerson(ctx, pusherID)
	if err != nil {
		slog.Error("fork pull request not moved: pusher lookup failed", "pull_id", pr.ID, "error", err)
		return false
	}
	return isPerson || !s.bannedMayPushTo(ctx, pr)
}

func (s *RepoService) bannedMayPushTo(ctx context.Context, pr model.PullRequest) bool {
	base, err := s.repos.GetByID(ctx, pr.RepoID)
	if err != nil {
		slog.Error("fork pull request not moved: base lookup failed", "pull_id", pr.ID, "error", err)
		return true
	}
	fork, err := s.repos.GetByID(ctx, *pr.HeadRepoID)
	if err != nil {
		slog.Error("fork pull request not moved: fork lookup failed", "pull_id", pr.ID, "error", err)
		return true
	}
	return s.bannedMayPush(ctx, base, fork)
}

func (s *RepoService) bannedMayPush(ctx context.Context, base, fork *model.Repository) bool {
	bans, err := s.bans.ListBans(ctx, base.ID)
	if err != nil {
		slog.Error("fork pull request not moved: ban list failed", "repo_id", base.ID, "error", err)
		return true
	}
	return slices.ContainsFunc(bans, func(b model.RepoBan) bool {
		return !s.ownsOrdinarily(ctx, base, b.UserID) && s.writesOrdinarily(ctx, fork, b.UserID)
	})
}

// headPush is a push to the head branch of a pull request from a fork. The zero value is for commits of unknown origin.
type headPush struct {
	by       int64
	from, to plumbing.Hash
}

// followHead records that the head of a pull request from a fork is now tip.
//
// DECISION(auto-merge-head): auto-merge from a fork merges only the commit that a writer of the base turned it on for, or
// pushed since on top of that one, because nobody has to review what others push there. Remove only if every merge asks for
// a review of its head.
func (s *RepoService) followHead(ctx context.Context, base *model.Repository, pullID int64, tip plumbing.Hash, push headPush) error {
	from, to := "", ""
	if push.by != 0 && !push.from.IsZero() && s.CanWrite(ctx, base, push.by) {
		from, to = push.from.String(), push.to.String()
	}
	if err := s.pulls.FollowForkHead(ctx, pullID, tip.String(), from, to); err != nil {
		return err
	}
	// A later push has moved the branch on, and decides when its turn comes.
	if later := !push.to.IsZero() && push.to != tip; !later && s.outrun != nil {
		s.outrun(ctx, base, pullID, push.by)
	}
	return nil
}

func (s *RepoService) syncForkPull(ctx context.Context, head *model.Repository, branch string, pr model.PullRequest, push headPush) {
	base, err := s.repos.GetByOwnerName(ctx, pr.RepoOwner, pr.RepoName)
	if err != nil {
		slog.Warn("post-receive: base repository lookup failed", "pull_id", pr.ID, "error", err)
		return
	}
	tip, err := s.code.CopyPullHead(ctx, head, branch, base)
	if err != nil {
		slog.Warn("post-receive: copy fork pull head failed", "pull_id", pr.ID, "head_repo_id", head.ID, "branch", branch, "error", err)
		return
	}
	if err := s.code.SetPullHeadRef(ctx, FullView(base), pr.Number, tip); err != nil {
		slog.Warn("post-receive: move fork pull ref failed", "pull_id", pr.ID, "error", err)
		return
	}
	if err := s.followHead(ctx, base, pr.ID, tip, push); err != nil {
		slog.Warn("post-receive: update fork pull head sha failed", "pull_id", pr.ID, "error", err)
	}
	s.quota.Recompute(base)
}

func (s *RepoService) CloseForkPullsOfBranch(ctx context.Context, repo *model.Repository, branch string, actorID int64) {
	if s.pulls == nil || repo == nil {
		return
	}
	prs, err := s.pulls.ListOpenFromHead(ctx, repo.ID, branch)
	if err != nil {
		slog.Warn("list fork pull requests of a deleted branch failed", "repo_id", repo.ID, "branch", branch, "error", err)
		return
	}
	keep := []int64{}
	for _, pr := range prs {
		if !s.follows(ctx, pr, actorID) {
			keep = append(keep, pr.ID)
		}
	}
	if _, err := s.pulls.CloseFromHead(ctx, repo.ID, branch, "head branch was deleted", actorID, keep); err != nil {
		slog.Warn("close fork pull requests of a deleted branch failed", "repo_id", repo.ID, "branch", branch, "error", err)
	}
}

// OpenPullsByHead leaves out a pull request that an Invite list hides from the viewer, without counting it as Hidden.
func (s *RepoService) OpenPullsByHead(ctx context.Context, repo *model.Repository, branches []string, viewerID *int64) (map[string]HeadPulls, error) {
	out := map[string]HeadPulls{}
	if s.pulls == nil {
		return out, nil
	}
	byBranch, err := s.pulls.ListOpenByHeadBranches(ctx, repo.ID, branches, viewerID)
	if err != nil {
		return nil, err
	}
	readable := map[int64]bool{}
	for branch, pulls := range byBranch {
		var h HeadPulls
		for _, p := range pulls {
			if p.RepoID == repo.ID {
				h.Here = append(h.Here, p)
				continue
			}
			ok, seen := readable[p.RepoID]
			if !seen {
				base, err := s.repos.GetByOwnerName(ctx, p.RepoOwner, p.RepoName)
				ok = err == nil && s.CanRead(ctx, base, viewerID)
				readable[p.RepoID] = ok
			}
			if ok {
				h.Elsewhere = append(h.Elsewhere, p)
			} else {
				h.Hidden++
			}
		}
		out[branch] = h
	}
	return out, nil
}

type PullAtBase struct {
	Pull model.PullRequest
	Base model.Repository
}

func (s *RepoService) OpenPullsFromHead(ctx context.Context, repo *model.Repository, branch string) ([]PullAtBase, error) {
	if s.pulls == nil {
		return nil, nil
	}
	own, err := s.pulls.ListOpenByHeadBranch(ctx, repo.ID, branch)
	if err != nil {
		return nil, err
	}
	out := make([]PullAtBase, 0, len(own))
	for _, p := range own {
		out = append(out, PullAtBase{Pull: p, Base: *repo})
	}
	forks, err := s.pulls.ListOpenFromHead(ctx, repo.ID, branch)
	if err != nil {
		return nil, err
	}
	for _, p := range forks {
		base, err := s.repos.GetByOwnerName(ctx, p.RepoOwner, p.RepoName)
		if err != nil {
			slog.Warn("pull requests from head: base lookup failed", "pull_id", p.ID, "error", err)
			continue
		}
		out = append(out, PullAtBase{Pull: p, Base: *base})
	}
	return out, nil
}
