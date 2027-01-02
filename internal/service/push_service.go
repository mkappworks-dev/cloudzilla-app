package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const afterPushTimeout = 5 * time.Minute

type PushService struct {
	repos   *RepoService
	code    *CodeService
	webhook *WebhookService
	events  *EventService
	closer  *IssueCloser
	index   *IndexService
	deps    *DependencyService
	secrets *PushScanService
	runs    *WorkflowRunService
	pushes  *PushMirrorService
	stacks  *StackService
	grants  *HeadGrantService
	queue   *MergeQueueService
}

func (s *PushService) WithMergeQueue(q *MergeQueueService) *PushService {
	s.queue = q
	return s
}

func (s *PushService) WithHeadGrants(g *HeadGrantService) *PushService {
	s.grants = g
	return s
}

// WithStacks makes a push to a stacked pull request's branch update its Stack record.
func (s *PushService) WithStacks(st *StackService) *PushService {
	s.stacks = st
	return s
}

func (s *PushService) WithWorkflowRuns(r *WorkflowRunService) *PushService {
	s.runs = r
	return s
}

func (s *PushService) WithPushMirrors(p *PushMirrorService) *PushService {
	s.pushes = p
	return s
}

func NewPushService(repos *RepoService, code *CodeService, webhook *WebhookService, events *EventService, closer *IssueCloser, index *IndexService, deps *DependencyService) *PushService {
	return &PushService{repos: repos, code: code, webhook: webhook, events: events, closer: closer, index: index, deps: deps}
}

func (s *PushService) WithSecretScan(scan *PushScanService) *PushService {
	s.secrets = scan
	return s
}

// commands must be only the refs that applied. An actor with no Username (a deploy key) records no activity and closes
// no issues. private names the branches whose moves no webhook, mirror or feed may hear of. The caller must not use
// gitRepo afterwards: scan may read it in the background, and go-git isn't safe for concurrent use.
func (s *PushService) AfterPush(repo *model.Repository, gitRepo *gogit.Repository, actor CloseActor, commands []*packp.Command, scan *PushScan, private map[plumbing.ReferenceName]bool) {
	s.afterPush(repo, gitRepo, actor, commands, scan, private, 0)
}

// opened is the pull request that was opened at the commit this push brings, or 0. The push is no news to it.
func (s *PushService) afterPush(repo *model.Repository, gitRepo *gogit.Repository, actor CloseActor, commands []*packp.Command, scan *PushScan, private map[plumbing.ReferenceName]bool, opened int64) {
	for _, c := range commands {
		if c != nil && c.Name.IsBranch() {
			s.code.refAccess.branchMoved(context.Background(), repo.ID, actor.UserID, c.Name.Short(), c.Old, c.New)
		}
	}
	for _, c := range commands {
		if c != nil {
			s.grants.Pushed(context.Background(), repo, actor, c)
		}
	}
	announced := slices.DeleteFunc(slices.Clone(commands), func(c *packp.Command) bool { return c == nil || private[c.Name] })
	// Before the scan starts, since both read gitRepo.
	s.dispatchRefWebhooks(*repo, gitRepo, actor.Username, announced)
	if scan != nil {
		concurrency.Go("secret_scan.post_receive", func() {
			ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
			defer cancel()
			scan.PostReceive(ctx, commands)
		})
	}

	if s.pushes != nil && len(announced) > 0 {
		s.pushes.OnRefsChangedAsync(repo.ID)
	}

	if actor.Username != "" {
		repoID := repo.ID
		repoName, ownerName, pushedAt := repo.Name, repo.OwnerName, time.Now()
		concurrency.Go("event.record.push", func() {
			for _, ps := range s.repos.PushSummaries(s.openForJob(context.Background(), repo, "event.record.push"), announced) {
				ps.PushedAt = pushedAt
				// Making the branch private deletes its events, so this one goes in before that or is dropped after it.
				_ = s.code.refAccess.whileNoneTurnsPrivate(repoID, func() error {
					s.events.RecordPush(context.Background(), actor.UserID, actor.Username, &repoID, repoName, ownerName, ps)
					return nil
				})
			}
		})
		concurrency.Go("issue_closer.close_for_push", func() {
			ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
			defer cancel()
			if own := s.openForJob(ctx, repo, "issue_closer.close_for_push"); own != nil {
				s.closer.CloseForPush(ctx, actor, repo, own, commands)
			}
		})
	}

	if s.runs != nil {
		concurrency.Go("workflow_run.on_push", func() {
			ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
			defer cancel()
			if len(actor.Grants) > 0 {
				s.runs.onMaintainerPush(ctx, repo, actor.UserID, commands)
				return
			}
			s.runs.onPush(ctx, repo, actor.UserID, commands, private, opened)
		})
	}

	concurrency.Go("repo.on_post_receive", func() {
		ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
		defer cancel()
		own := s.openForJob(ctx, repo, "repo.on_post_receive")
		if err := s.repos.OnPostReceive(ctx, repo, own, actor.UserID, commands); err != nil {
			slog.Error("post-receive: commit stats ingest failed",
				"repo_id", repo.ID, "owner", repo.OwnerName, "repo", repo.Name, "error", err)
		}
		s.syncStacks(ctx, repo, commands)
		s.queue.Wake(repo.ID)
		// After OnPostReceive, so a fork PR's base already holds the new head when its hooks hear of it.
		s.dispatchSynchronize(ctx, repo, actor.UserID, commands, opened)
	})

	concurrency.Go("index.index_repo", func() {
		ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
		defer cancel()
		if err := s.index.IndexRepo(ctx, repo); err != nil {
			slog.Error("index: failed to re-index repo",
				"repo_id", repo.ID, "owner", repo.OwnerName, "repo", repo.Name, "error", err)
		}
	})

	concurrency.Go("dependency.parse_and_store", func() {
		ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
		defer cancel()
		if err := s.deps.ParseAndStore(ctx, repo); err != nil {
			slog.Error("dependency: failed to parse and store manifests",
				"repo_id", repo.ID, "owner", repo.OwnerName, "repo", repo.Name, "error", err)
		}
	})
}

// DefaultBranchMoved rebuilds what is made from the default branch. The caller must not hold the repository's move lock.
func (s *PushService) DefaultBranchMoved(repoID int64) {
	concurrency.Go("default_branch.moved", func() {
		ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
		defer cancel()
		repo, err := s.repos.repos.GetByID(ctx, repoID)
		if err != nil {
			slog.Error("default branch moved: repository unavailable", "repo_id", repoID, "error", err)
			return
		}
		if err := s.deps.ParseAndStore(ctx, repo); err != nil {
			slog.Error("default branch moved: dependencies failed", "repo_id", repoID, "error", err)
		}
		s.repos.updateLanguage(ctx, repo)
		if err := s.index.IndexRepo(ctx, repo); err != nil {
			slog.Error("default branch moved: index failed", "repo_id", repoID, "error", err)
		}
	})
}

func (s *PushService) openForJob(ctx context.Context, repo *model.Repository, job string) *gogit.Repository {
	gitRepo, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		slog.Error("after push: open repo failed",
			"job", job, "repo_id", repo.ID, "owner", repo.OwnerName, "repo", repo.Name, "error", err)
		return nil
	}
	return gitRepo
}

func (s *PushService) syncStacks(ctx context.Context, repo *model.Repository, commands []*packp.Command) {
	if s.stacks == nil {
		return
	}
	for _, cmd := range commands {
		if !cmd.Name.IsBranch() || cmd.Action() == packp.Delete {
			continue
		}
		if err := s.stacks.HeadPushed(ctx, repo, cmd.Name.Short()); err != nil {
			slog.Warn("push: updating the stack record failed", "repo_id", repo.ID, "branch", cmd.Name.Short(), "error", err)
		}
	}
}

func (s *PushService) AfterWebCommit(ctx context.Context, repo *model.Repository, actor CloseActor, upd RefUpdate) {
	s.afterWebCommit(ctx, repo, actor, upd, nil, 0)
}

// AfterScannedCommit is AfterWebCommit for a branch whose move scan checked.
func (s *PushService) AfterScannedCommit(ctx context.Context, repo *model.Repository, actor CloseActor, upd RefUpdate, scan *RefScan) {
	s.afterWebCommit(ctx, repo, actor, upd, scan.scan, 0)
}

// AfterOpenedCommit is AfterScannedCommit for a new branch that the pull request opened was made from already.
func (s *PushService) AfterOpenedCommit(ctx context.Context, repo *model.Repository, actor CloseActor, upd RefUpdate, scan *RefScan, opened int64) {
	s.afterWebCommit(ctx, repo, actor, upd, scan.scan, opened)
}

func (s *PushService) afterWebCommit(ctx context.Context, repo *model.Repository, actor CloseActor, upd RefUpdate, scan *PushScan, opened int64) {
	gitRepo, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		slog.Error("web commit: open repo for push side effects failed",
			"repo_id", repo.ID, "owner", repo.OwnerName, "repo", repo.Name, "error", err)
		return
	}
	if scan == nil && s.secrets != nil {
		scan = s.secrets.ForCommit(repo, gitRepo, actor.UserID, upd.New)
	}
	name := plumbing.NewBranchReferenceName(upd.Branch)
	private := map[plumbing.ReferenceName]bool{name: s.code.refAccess.isPrivate(ctx, repo.ID, upd.Branch)}
	s.afterPush(repo, gitRepo, actor, []*packp.Command{{Name: name, Old: upd.Old, New: upd.New}}, scan, private, opened)
}

const (
	pushPayloadCommitCap = 20
	pushPayloadWalkCap   = 2048
)

func (s *PushService) dispatchRefWebhooks(repo model.Repository, gitRepo *gogit.Repository, pusher string, commands []*packp.Command) {
	for _, cmd := range commands {
		refType := ""
		switch {
		case cmd.Name.IsBranch():
			refType = "branch"
		case cmd.Name.IsTag():
			refType = "tag"
		default:
			continue
		}
		var events []func()
		switch cmd.Action() {
		case packp.Create:
			payload := s.webhook.RefPayload(repo, pusher, refType, cmd.Name.Short(), cmd.New.String())
			events = append(events, func() { s.webhook.Dispatch(repo.ID, "create", payload) })
		case packp.Delete:
			payload := s.webhook.RefPayload(repo, pusher, refType, cmd.Name.Short(), cmd.Old.String())
			events = append(events, func() { s.webhook.Dispatch(repo.ID, "delete", payload) })
		}
		if refType == "branch" && cmd.Action() != packp.Delete {
			payload := s.webhook.PushPayload(repo, pusher, PushRefOf(gitRepo, cmd))
			events = append(events, func() { s.webhook.Dispatch(repo.ID, "push", payload) })
		}
		concurrency.Go("webhook.dispatch.push", func() {
			for _, send := range events {
				send()
			}
		})
	}
}

func PushRefOf(gitRepo *gogit.Repository, cmd *packp.Command) PushRef {
	ref := PushRef{Ref: cmd.Name.String(), Before: cmd.Old.String(), After: cmd.New.String(), Created: cmd.Action() == packp.Create}
	if gitRepo == nil {
		return ref
	}
	var newestFirst []PushCommit
	err := forEachPushedCommit(gitRepo, cmd, func(c *object.Commit) error {
		if ref.TotalCommits >= pushPayloadWalkCap {
			return storer.ErrStop
		}
		ref.TotalCommits++
		if len(newestFirst) < pushPayloadCommitCap {
			newestFirst = append(newestFirst, PushCommit{
				ID: c.Hash.String(), Message: c.Message, Timestamp: c.Author.When,
				AuthorName: c.Author.Name, AuthorEmail: c.Author.Email,
			})
		}
		return nil
	})
	if err != nil {
		slog.Warn("push payload: commit walk failed", "ref", cmd.Name.String(), "error", err)
	}
	slices.Reverse(newestFirst)
	ref.Commits = newestFirst
	return ref
}

// DispatchPrivateMerge sends the push that a merge of a private pull request made of a visible branch. A merge sends its
// pull_request event instead, but not for a private pull request.
func (s *PushService) DispatchPrivateMerge(ctx context.Context, repo *model.Repository, pusher, base string, from, to plumbing.Hash) {
	if s.code.refAccess.isPrivate(ctx, repo.ID, base) {
		return
	}
	gitRepo, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		slog.Error("webhook: a merge wasn't sent", "repo_id", repo.ID, "error", err)
		return
	}
	s.dispatchRefWebhooks(*repo, gitRepo, pusher, []*packp.Command{{Name: plumbing.NewBranchReferenceName(base), Old: from, New: to}})
}

func (s *PushService) dispatchSynchronize(ctx context.Context, repo *model.Repository, pusherID int64, commands []*packp.Command, opened int64) {
	for _, cmd := range commands {
		if !cmd.Name.IsBranch() || cmd.Action() == packp.Delete {
			continue
		}
		pulls, err := s.repos.OpenPullsFromHead(ctx, repo, cmd.Name.Short())
		if err != nil {
			slog.Warn("webhook: list pull requests to synchronize failed", "repo_id", repo.ID, "branch", cmd.Name.Short(), "error", err)
			continue
		}
		for _, p := range pulls {
			if p.Pull.ID == opened {
				continue
			}
			if p.Pull.CrossRepo && !s.repos.follows(ctx, p.Pull, pusherID) {
				continue
			}
			p.Pull.HeadSHA = cmd.New.String()
			if p.Base.ID != repo.ID {
				s.queue.Wake(p.Base.ID)
			}
			s.webhook.DispatchPull(p.Base.ID, p.Pull.ID, "pull_request", s.webhook.SynchronizePayload(p.Base, p.Pull, cmd.Old.String(), cmd.New.String()))
		}
	}
}

func (s *PushService) CatchUpForks(ctx context.Context, base *model.Repository, userID int64) {
	pulls, err := s.repos.pulls.ListOpenFromForks(ctx, base.ID)
	if err != nil {
		slog.Error("ban lifted: list pull requests failed", "repo_id", base.ID, "error", err)
		return
	}
	for _, listed := range pulls {
		fork, err := s.repos.repos.GetByID(ctx, *listed.HeadRepoID)
		if errors.Is(err, sql.ErrNoRows) {
			s.repos.closeFromDeletedHead(ctx, *listed.HeadRepoID, userID)
			continue
		}
		if err != nil {
			slog.Warn("ban lifted: load fork failed", "pull_id", listed.ID, "error", err)
			continue
		}
		if listed.AuthorID != userID && !s.repos.writesOrdinarily(ctx, fork, userID) {
			continue
		}
		if s.repos.bannedMayPush(ctx, base, fork) {
			continue
		}
		if s.code.branchGone(ctx, fork, listed.HeadBranch) {
			s.repos.CloseForkPullsOfBranch(ctx, fork, listed.HeadBranch, userID)
			continue
		}
		tip := s.code.RefHash(ctx, FullView(fork), plumbing.NewBranchReferenceName(listed.HeadBranch))
		if tip == "" || tip == listed.HeadSHA {
			continue
		}
		s.repos.syncForkPull(ctx, fork, listed.HeadBranch, listed, headPush{})
		pr, err := s.repos.pulls.GetByID(ctx, listed.ID)
		if err != nil || pr.HeadSHA == listed.HeadSHA {
			continue
		}
		s.webhook.DispatchPull(base.ID, pr.ID, "pull_request", s.webhook.SynchronizePayload(*base, *pr, listed.HeadSHA, pr.HeadSHA))
		if s.runs != nil {
			s.runs.OnPullRequest(ctx, base, fork, pr, "synchronize", userID)
		}
	}
}
