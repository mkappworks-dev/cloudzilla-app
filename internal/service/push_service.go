package service

import (
	"context"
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

// PushService runs what follows a ref update that reached a branch, whether by
// git push or by a commit made in the browser.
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
}

// WithWorkflowRuns makes a push create workflow Runs.
func (s *PushService) WithWorkflowRuns(r *WorkflowRunService) *PushService {
	s.runs = r
	return s
}

// WithPushMirrors makes a push queue the repo's push mirrors.
func (s *PushService) WithPushMirrors(p *PushMirrorService) *PushService {
	s.pushes = p
	return s
}

func NewPushService(repos *RepoService, code *CodeService, webhook *WebhookService, events *EventService, closer *IssueCloser, index *IndexService, deps *DependencyService) *PushService {
	return &PushService{repos: repos, code: code, webhook: webhook, events: events, closer: closer, index: index, deps: deps}
}

// WithSecretScan enables the scan after the push; it also covers AfterWebCommit.
func (s *PushService) WithSecretScan(scan *PushScanService) *PushService {
	s.secrets = scan
	return s
}

// AfterPush fires the push webhooks and records activity, closes issues named by
// pushed commits, ingests stats, re-indexes code and parses dependencies, each in
// the background. commands must be only the refs that applied. An actor with no
// Username (a deploy key) records no activity and closes no issues. scan is the push's secret scan, or nil when
// there is none to finish.
func (s *PushService) AfterPush(repo *model.Repository, gitRepo *gogit.Repository, actor CloseActor, commands []*packp.Command, scan *PushScan) {
	if scan != nil {
		concurrency.Go("secret_scan.post_receive", func() {
			ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
			defer cancel()
			scan.PostReceive(ctx, commands)
		})
	}

	s.dispatchRefWebhooks(*repo, gitRepo, actor.Username, commands)
	if s.pushes != nil {
		s.pushes.OnRefsChangedAsync(repo.ID)
	}

	if actor.Username != "" {
		repoID := repo.ID
		repoName, ownerName := repo.Name, repo.OwnerName
		concurrency.Go("event.record.push", func() {
			for _, ps := range s.repos.PushSummaries(gitRepo, commands) {
				s.events.RecordPush(context.Background(), actor.UserID, actor.Username, &repoID, repoName, ownerName, ps)
			}
		})
		concurrency.Go("issue_closer.close_for_push", func() {
			ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
			defer cancel()
			s.closer.CloseForPush(ctx, actor, repo, gitRepo, commands)
		})
	}

	if s.runs != nil {
		concurrency.Go("workflow_run.on_push", func() {
			ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
			defer cancel()
			s.runs.OnPush(ctx, repo, actor.UserID, commands)
		})
	}

	concurrency.Go("repo.on_post_receive", func() {
		ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
		defer cancel()
		if err := s.repos.OnPostReceive(ctx, repo, gitRepo, commands); err != nil {
			slog.Error("post-receive: commit stats ingest failed",
				"repo_id", repo.ID, "owner", repo.OwnerName, "repo", repo.Name, "error", err)
		}
		// After OnPostReceive, so a fork PR's base already holds the new head when its hooks hear of it.
		s.dispatchSynchronize(ctx, repo, commands)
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

// AfterWebCommit runs AfterPush for the branch a commit made in the browser moved.
func (s *PushService) AfterWebCommit(ctx context.Context, repo *model.Repository, actor CloseActor, upd RefUpdate) {
	gitRepo, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		slog.Error("web commit: open repo for push side effects failed",
			"repo_id", repo.ID, "owner", repo.OwnerName, "repo", repo.Name, "error", err)
		return
	}
	var scan *PushScan
	if s.secrets != nil {
		scan = s.secrets.ForCommit(repo, gitRepo, actor.UserID, upd.New)
	}
	s.AfterPush(repo, gitRepo, actor, []*packp.Command{{
		Name: plumbing.NewBranchReferenceName(upd.Branch),
		Old:  upd.Old,
		New:  upd.New,
	}}, scan)
}

const (
	pushPayloadCommitCap = 20
	pushPayloadWalkCap   = 2048
)

// dispatchRefWebhooks sends a push event per updated branch, and a create or delete event per branch or tag the
// push made or removed.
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

// PushRefOf describes cmd for a push payload, walking at most pushPayloadWalkCap of the commits it added.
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

// dispatchSynchronize sends pull_request synchronize to the base repository of every open pull request whose head
// branch the push moved, in this repository or in another one it is a fork of.
func (s *PushService) dispatchSynchronize(ctx context.Context, repo *model.Repository, commands []*packp.Command) {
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
			p.Pull.HeadSHA = cmd.New.String()
			s.webhook.Dispatch(p.Base.ID, "pull_request", s.webhook.SynchronizePayload(p.Base, p.Pull, cmd.Old.String(), cmd.New.String()))
		}
	}
}
