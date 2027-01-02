package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// MergeQueueService tests each pull request of a queue on top of those ahead of it, and moves the branch to the commit
// that passed.
type MergeQueueService struct {
	queue *store.MergeQueueStore
	svc   *Services
	// Each look holds one database connection for its lock and needs others beside it.
	looks chan struct{}
	wakes concurrency.Merged
}

func NewMergeQueueService(queue *store.MergeQueueStore, svc *Services) *MergeQueueService {
	return &MergeQueueService{queue: queue, svc: svc, looks: make(chan struct{}, 2)}
}

// QueueAsk is how somebody wants a pull request to merge once its turn comes.
type QueueAsk struct {
	// An empty Strategy is the first that the repository allows.
	Strategy, Message string
	Actor             CloseActor
	// Publish answers for showing private commits to more people, now and again when the entry lands.
	Publish PublishConsent
	Auto    bool
	// HeadSHA is the head that whoever asks has seen, or "". Approves has them approve Runs of it, as a fork's needs.
	HeadSHA  string
	Approves bool
}

var errQueueFastForward = &MergeRefusal{MergeBlocked, "a merge queue can't fast-forward: choose a merge commit, a squash or a rebase"}

// RuleFor returns the rule whose queue pr goes through and the branch of the queue, or nil.
func (s *MergeQueueService) RuleFor(ctx context.Context, pr *model.PullRequest) (*model.BranchProtection, string, error) {
	branch, err := s.svc.Merge.landsOn(ctx, pr)
	if err != nil {
		return nil, "", err
	}
	rule, err := s.svc.BranchProtection.QueueRule(ctx, pr.RepoID, branch)
	return rule, branch, err
}

// Add puts pr, and those below it in its Stack, at the end of the queue once everything a merge asks for holds.
func (s *MergeQueueService) Add(ctx context.Context, repo *model.Repository, pr *model.PullRequest, ask QueueAsk) (*model.MergeQueueEntry, error) {
	userID := ask.Actor.UserID
	if jobgrant.For(ctx, userID) != nil {
		return nil, &MergeRefusal{MergeBlocked, ErrTokenQueue.Error()}
	}
	if sees, err := s.svc.Pull.VisibleTo(ctx, pr, &userID); err != nil {
		return nil, err
	} else if !sees {
		return nil, &MergeRefusal{MergeNoPull, "pull request not found"}
	}
	if !s.svc.Repo.CanWrite(ctx, repo, userID) {
		return nil, ErrForbidden
	}
	if err := CheckContentWritable(repo); err != nil {
		return nil, &MergeRefusal{MergeBlocked, err.Error()}
	}
	rule, _, err := s.RuleFor(ctx, pr)
	if err != nil {
		return nil, err
	}
	if rule == nil {
		return nil, &MergeRefusal{MergeBlocked, "the base branch has no merge queue"}
	}
	if ask.Strategy == "" {
		if ask.Strategy, err = s.firstStrategy(ctx, repo); err != nil {
			return nil, err
		}
	}
	switch ask.Strategy {
	case "merge", "squash", "rebase":
	default:
		return nil, errQueueFastForward
	}

	merge := s.svc.Merge
	p, err := merge.plan(ctx, repo, pr, mergeAsk{
		strategy: ask.Strategy, message: ask.Message, actor: ask.Actor, auto: ask.Auto,
		by: MergeBy{UserID: userID, Strategy: ask.Strategy, Queued: true},
	}, plumbing.ZeroHash)
	if err != nil {
		return nil, err
	}
	if err := p.readersSeeAllBelow(); err != nil {
		return nil, err
	}
	head := p.top().head.String()
	if ask.HeadSHA != "" && ask.HeadSHA != head {
		return nil, &MergeRefusal{MergeRaced, ErrHeadMoved.Error()}
	}
	for _, step := range []func(context.Context, *mergePlan) error{merge.judgeMembers, merge.describe, merge.judgeContent} {
		if err := step(ctx, p); err != nil {
			return nil, err
		}
	}
	if err := s.svc.Code.TryStack(ctx, FullView(repo), p.base, p.tip, ask.Strategy, autoMergeAuthor, p.merges); err != nil {
		return nil, p.mergeRefusalOf(err)
	}
	runsApproved, err := s.runsApproved(ctx, repo, p, ask.Approves && ask.HeadSHA != "")
	if err != nil {
		return nil, err
	}
	e := &model.MergeQueueEntry{
		AddedBy: &userID, AddedByName: ask.Actor.Username, Strategy: ask.Strategy, Message: ask.Message, Auto: ask.Auto, Targets: ask.Actor.Targets,
		RunsApproved: runsApproved,
	}
	if e.PublishTo, err = merge.ShowsTo(ctx, repo, pr.Number, &userID); err != nil {
		return nil, err
	}
	if e.PublishTo != nil {
		if agreed, err := ask.Publish(ctx, *e.PublishTo); err != nil {
			return nil, err
		} else if !agreed {
			return nil, &MergeRefusal{MergeRaced, ErrPublishUnconfirmed.Error()}
		}
	}
	for _, m := range p.members {
		e.Pulls = append(e.Pulls, model.MergeQueuePull{PullID: m.pr.ID, Number: m.pr.Number, HeadSHA: m.head.String()})
	}
	if err := s.queue.Add(ctx, repo.ID, p.base, e); errors.Is(err, store.ErrAlreadyQueued) {
		return nil, s.alreadyQueued(ctx, pr, e)
	} else if err != nil {
		return nil, err
	}
	for i := range p.members {
		m := p.members[i].pr
		if p.stack != nil {
			// The plan gives every member the base of the Bottom, which the readers of this one may not see.
			m.BaseBranch = p.stack.Members[i].BaseBranch
		}
		s.svc.PullEvent.RecordBestEffort(ctx, &m, userID, ask.Actor.Username, model.PullEventQueued, p.base)
		s.dispatch(repo, &m, "enqueued", "")
	}
	s.Wake(repo.ID)
	return e, nil
}

func (s *MergeQueueService) firstStrategy(ctx context.Context, repo *model.Repository) (string, error) {
	settings, err := s.svc.Repo.PullSettings(ctx, repo.ID)
	if err != nil {
		return "", err
	}
	for _, strategy := range []string{"merge", "squash", "rebase"} {
		if settings.AllowsStrategy(strategy) {
			return strategy, nil
		}
	}
	return "", nil
}

func (s *MergeQueueService) alreadyQueued(ctx context.Context, pr *model.PullRequest, e *model.MergeQueueEntry) error {
	for _, m := range e.Pulls {
		if held, _, err := s.queue.EntryOf(ctx, m.PullID); err != nil {
			return err
		} else if held != nil && m.PullID != pr.ID {
			return &MergeRefusal{MergeBlocked, fmt.Sprintf("#%d, below this one, is in the merge queue already: add this one once it has merged", m.Number)}
		}
	}
	return &MergeRefusal{MergeBlocked, store.ErrAlreadyQueued.Error()}
}

var errRunUnapproved = &MergeRefusal{MergeBlocked, "somebody with write access must approve a Run of this commit first, or add it to the merge queue on its page"}

// runsApproved reports whether somebody approved Runs of every fork's commit in p, as approving does for the head that the
// person saw. It refuses a commit that has a Run and no approval. One that has none joins without, and build asks again.
func (s *MergeQueueService) runsApproved(ctx context.Context, repo *model.Repository, p *mergePlan, approving bool) (bool, error) {
	approved := true
	var theirs []string
	for _, m := range p.members {
		if untrusted, err := s.bringsForkCode(ctx, repo, &m.pr, m.head.String()); err != nil {
			return false, err
		} else if !untrusted {
			continue
		}
		theirs = append(theirs, m.head.String())
		ran, err := s.queue.RunApproved(ctx, m.pr.ID, m.head.String())
		if err != nil {
			return false, err
		}
		approved = approved && ran
	}
	if approved {
		return true, nil
	}
	runs, err := s.startsRuns(ctx, repo, append(theirs, p.tip.String())...)
	if err != nil || !runs {
		return false, err
	}
	if !approving {
		return false, errRunUnapproved
	}
	return true, nil
}

// startsRuns reports whether a Workflow in one of the commits runs for a merge queue.
func (s *MergeQueueService) startsRuns(ctx context.Context, repo *model.Repository, commits ...string) (bool, error) {
	runs := s.svc.WorkflowRun
	if _, on, err := runs.eligible(ctx, repo); err != nil || !on {
		return false, err
	}
	for _, sha := range commits {
		files, err := s.svc.Code.WorkflowFilesAt(ctx, FullView(repo), sha)
		if err != nil {
			return false, err
		}
		for _, f := range files {
			wf, _, perr := runs.parseHead(f.Path, f.Content, f.Err)
			if perr == "" && wf.On.Matches(workflow.Event{Name: model.RunEventQueue, Action: "checks_requested"}) {
				return true, nil
			}
		}
	}
	return false, nil
}

// untrusted reports whether p brings changes that nobody who writes to repo pushed.
func (s *MergeQueueService) untrusted(ctx context.Context, repo *model.Repository, p *mergePlan) (bool, error) {
	for _, m := range p.members {
		if theirs, err := s.bringsForkCode(ctx, repo, &m.pr, m.head.String()); err != nil || theirs {
			return theirs, err
		}
	}
	return false, nil
}

// bringsForkCode reports whether nobody who can write to repo is known to have pushed head, as OnPullRequest decides it for a
// Run of the pull request.
func (s *MergeQueueService) bringsForkCode(ctx context.Context, repo *model.Repository, pr *model.PullRequest, head string) (bool, error) {
	if pr.CrossRepo {
		return true, nil
	}
	if tip, err := s.svc.Code.BranchTip(ctx, FullView(repo), pr.HeadBranch); err != nil || tip.String() != head {
		return true, err
	}
	return s.svc.Pull.pulls.IsMaintainerCommit(ctx, repo.ID, head)
}

func (s *MergeQueueService) Remove(ctx context.Context, repo *model.Repository, pr *model.PullRequest, actor CloseActor) error {
	if !s.svc.Repo.CanWrite(ctx, repo, actor.UserID) {
		return ErrForbidden
	}
	e, _, err := s.queue.EntryOf(ctx, pr.ID)
	if err != nil {
		return err
	}
	if e == nil {
		return &MergeRefusal{MergeBlocked, "the pull request is in no merge queue"}
	}
	gone, err := s.leave(ctx, repo, e, "", &actor)
	if err != nil {
		return err
	}
	if !gone {
		return &MergeRefusal{MergeRaced, "the pull request is merging now"}
	}
	s.Wake(repo.ID)
	return nil
}

// reasonFor is reason as the event and the webhook of pulls[i] give it, which must not tell its readers of a private pull
// request or branch in the same Stack. The Bottom is first in pulls.
func reasonFor(pulls []*model.PullRequest, i int, reason string) string {
	if reason == "" {
		return ""
	}
	for j, other := range pulls {
		switch {
		case listsWithin(other.Lists, pulls[i].Lists):
		case j < i:
			return "what it is stacked on can't merge"
		default:
			return "a pull request above it can't merge"
		}
	}
	return reason
}

// leave removes e with the reason for it, or for by, who needs none. It reports false when the branch is moving to e.
func (s *MergeQueueService) leave(ctx context.Context, repo *model.Repository, e *model.MergeQueueEntry, reason string, by *CloseActor) (bool, error) {
	gone, err := s.queue.Remove(ctx, e.ID)
	if err != nil || !gone {
		return false, err
	}
	// Nothing would come back to an entry that is gone.
	ctx = context.WithoutCancel(ctx)
	s.cleanUp(ctx, repo, e)
	actor := CloseActor{Username: e.AddedByName}
	if e.AddedBy != nil {
		actor.UserID = *e.AddedBy
	}
	if by != nil {
		actor = *by
	}
	var pulls []*model.PullRequest
	for _, m := range e.Pulls {
		pr, err := s.svc.Pull.GetByID(ctx, m.PullID)
		if err != nil {
			if !errors.Is(err, sql.ErrNoRows) {
				slog.Error("merge queue: a pull request that left wasn't told", "pull_id", m.PullID, "error", err)
			}
			continue
		}
		pulls = append(pulls, pr)
	}
	var last *model.PullRequest
	for i, pr := range pulls {
		last = pr
		if pr.State == model.PRStateMerged {
			continue
		}
		who := actor
		if who.UserID == 0 {
			who = CloseActor{UserID: pr.AuthorID, Username: pr.AuthorName}
		}
		said := reasonFor(pulls, i, reason)
		s.svc.PullEvent.RecordBestEffort(ctx, pr, who.UserID, who.Username, model.PullEventUnqueued, said)
		s.dispatch(repo, pr, "dequeued", said)
	}
	if last != nil && last.State != model.PRStateMerged {
		told := last.Authors()
		if e.AddedBy != nil {
			told = append(told, *e.AddedBy)
		}
		for _, userID := range dedupeIDs(told) {
			if by == nil || by.UserID != userID {
				s.svc.Notification.NotifyLeftMergeQueue(ctx, *repo, *last, actor, userID)
			}
		}
	}
	return true, nil
}

// cleanUp removes what an entry leaves outside the database: its ref and its open Runs.
func (s *MergeQueueService) cleanUp(ctx context.Context, repo *model.Repository, e *model.MergeQueueEntry) {
	ctx = context.WithoutCancel(ctx)
	s.dropRef(ctx, repo, e)
	number := e.Top().Number
	if err := s.svc.WorkflowRun.CancelQueueRuns(ctx, repo, number); err != nil {
		slog.Error("merge queue: cancelling runs failed", "repo_id", repo.ID, "pull_number", number, "error", err)
	}
}

func (s *MergeQueueService) dropRef(ctx context.Context, repo *model.Repository, e *model.MergeQueueEntry) {
	number := e.Top().Number
	if err := s.svc.Code.SetQueueRef(ctx, FullView(repo), number, plumbing.ZeroHash); err != nil {
		slog.Error("merge queue: removing a ref failed", "repo_id", repo.ID, "pull_number", number, "error", err)
	}
}

func (s *MergeQueueService) dispatch(repo *model.Repository, pr *model.PullRequest, action, reason string) {
	payload := s.svc.Webhook.PullPayload(action, *repo, *pr)
	if reason != "" {
		payload["reason"] = reason
	}
	s.svc.Webhook.DispatchPullAsync(repo.ID, pr.ID, "pull_request", payload)
}

// Deleting takes the entry of a pull request out before the pull request is deleted for good.
func (s *MergeQueueService) Deleting(ctx context.Context, repo *model.Repository, pullID int64) error {
	e, _, err := s.queue.EntryOf(ctx, pullID)
	if err != nil || e == nil {
		return err
	}
	number := strconv.Itoa(e.Pulls[slices.IndexFunc(e.Pulls, func(m model.MergeQueuePull) bool { return m.PullID == pullID })].Number)
	reason := "#" + number + " was deleted"
	if gone, err := s.leave(ctx, repo, e, reason, nil); err != nil {
		return err
	} else if !gone {
		return &MergeRefusal{MergeRaced, "the pull request is merging now"}
	}
	s.Wake(repo.ID)
	return nil
}

// Hiding takes out the entries of branches that actor is about to make private. It gives no reason, which everybody who
// reads the webhook could read.
func (s *MergeQueueService) Hiding(ctx context.Context, repo *model.Repository, actorID int64, branches []string) error {
	entries, err := s.queue.EntriesFrom(ctx, repo.ID, branches)
	if err != nil || len(entries) == 0 {
		return err
	}
	u, err := s.svc.User.GetByID(ctx, actorID)
	if err != nil {
		return err
	}
	actor := CloseActor{UserID: u.ID, Username: u.Username}
	defer s.Wake(repo.ID)
	for i := range entries {
		if gone, err := s.leave(ctx, repo, &entries[i], "", &actor); err != nil {
			return err
		} else if !gone {
			return &MergeRefusal{MergeRaced, "a pull request of the branch is merging now: try again once it has"}
		}
	}
	return nil
}

// Wake looks at the queues of a repository now, instead of at the next tick. While one of them takes long, the others have
// the tick.
func (s *MergeQueueService) Wake(repoID int64) {
	if s == nil {
		return
	}
	s.wakes.Go("merge_queue.wake", repoID, func() { s.lookAt(context.Background(), repoID) })
}
