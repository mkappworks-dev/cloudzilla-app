package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const mergeQueueInterval = 10 * time.Second

// A look that hangs would keep its slot from every other queue. What a look has built by then is saved, and the next one
// goes on from there.
const mergeQueueLookTimeout = 10 * time.Minute

// Run looks at every queue until ctx ends. What nothing wakes a queue for, such as lost rights, it notices here.
func (s *MergeQueueService) Run(ctx context.Context) {
	concurrency.Every(ctx, mergeQueueInterval, mergeQueueInterval, func(ctx context.Context) {
		for _, q := range s.active(ctx, 0) {
			s.lookOrLog(ctx, q)
		}
	})
}

func (s *MergeQueueService) active(ctx context.Context, repoID int64) []model.MergeQueue {
	queues, err := s.queue.Active(ctx, repoID)
	if err != nil {
		slog.Error("merge queue: listing queues failed", "repo_id", repoID, "error", err)
	}
	return queues
}

func (s *MergeQueueService) lookOrLog(ctx context.Context, q model.MergeQueue) {
	if err := s.look(ctx, q); err != nil && ctx.Err() == nil {
		slog.Error("merge queue: look failed; the next one tries again", "repo_id", q.RepoID, "branch", q.Branch, "error", err)
	}
}

// look does everything that one queue is ready for. Another worker that has the queue does it instead.
func (s *MergeQueueService) look(ctx context.Context, q model.MergeQueue) error {
	select {
	case s.looks <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.looks }()
	ctx, cancel := context.WithTimeout(ctx, mergeQueueLookTimeout)
	defer cancel()
	lock, err := s.queue.Lock(ctx, q.ID)
	if err != nil || lock == nil {
		return err
	}
	defer lock.Release(context.WithoutCancel(ctx))
	for {
		again, err := s.round(ctx, lock, q)
		if err != nil || !again {
			return err
		}
	}
}

// queued is an entry with what it would merge now.
type queued struct {
	*model.MergeQueueEntry
	plan      *mergePlan
	untrusted bool
}

// round brings the queue in line with its branch and lands the first entry if that one may. It reports whether the
// queue changed in a way that needs another.
func (s *MergeQueueService) round(ctx context.Context, lock *store.MergeQueueLock, q model.MergeQueue) (again bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	repo, err := s.svc.Repo.GetByID(ctx, q.RepoID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	entries, err := s.queue.Entries(ctx, q.ID)
	if err != nil || len(entries) == 0 {
		return false, err
	}
	for i := range entries {
		if entries[i].State == model.MergeQueueLanding {
			return true, s.recover(ctx, repo, q, &entries[i])
		}
	}

	rule, tip, reason, err := s.open(ctx, repo, q)
	if err != nil {
		return false, err
	}
	line := make([]queued, 0, len(entries))
	for i := range entries {
		e, why := &entries[i], reason
		var p *mergePlan
		if why == "" {
			if p, why, err = s.stays(ctx, repo, q, e, tip); err != nil {
				return false, err
			}
		}
		if why != "" {
			if _, err := s.leave(ctx, repo, e, why, nil); err != nil {
				return false, err
			}
			continue
		}
		untrusted, err := s.untrusted(ctx, repo, p)
		if err != nil {
			return false, err
		}
		line = append(line, queued{e, p, untrusted})
	}
	if len(line) == 0 {
		return false, nil
	}
	if again, err := s.buildLine(ctx, repo, q, rule, tip, line); again || err != nil {
		return again, err
	}
	return s.settle(ctx, lock, repo, q, rule, line[0])
}

// open returns the rule and the tip of the queue's branch, or the reason why nothing can merge through it any more.
func (s *MergeQueueService) open(ctx context.Context, repo *model.Repository, q model.MergeQueue) (*model.BranchProtection, plumbing.Hash, string, error) {
	if err := CheckContentWritable(repo); err != nil {
		return nil, plumbing.ZeroHash, "the repository became read-only", nil
	}
	rule, err := s.svc.BranchProtection.QueueRule(ctx, repo.ID, q.Branch)
	if err != nil {
		return nil, plumbing.ZeroHash, "", err
	}
	if rule == nil {
		return nil, plumbing.ZeroHash, "the merge queue was turned off", nil
	}
	tip, _, err := s.svc.Code.ResolveRef(ctx, FullView(repo), q.Branch)
	if s.svc.Code.branchGone(ctx, repo, q.Branch) {
		return nil, plumbing.ZeroHash, "the base branch was deleted", nil
	}
	if err != nil {
		return nil, plumbing.ZeroHash, "", err
	}
	return rule, tip.Hash, "", nil
}

// mergedReason marks an entry whose pull request merged past the queue, which nobody needs to hear about.
const mergedReason = "it has merged"

// stays returns what e would merge, or the reason why it can't stay in the queue. It leaves the checks out.
func (s *MergeQueueService) stays(ctx context.Context, repo *model.Repository, q model.MergeQueue, e *model.MergeQueueEntry, tip plumbing.Hash) (*mergePlan, string, error) {
	p, err := s.rejudge(ctx, repo, q, e, tip, MergeBy{Untested: true})
	if err == nil {
		err = s.sameAudience(ctx, repo, e)
	}
	var refusal *MergeRefusal
	if errors.As(err, &refusal) {
		return nil, refusal.Msg, nil
	}
	return p, "", err
}

var errAudienceChanged = &MergeRefusal{MergeBlocked, "other people can see its private commits once it merges: add it again to confirm"}

func (s *MergeQueueService) sameAudience(ctx context.Context, repo *model.Repository, e *model.MergeQueueEntry) error {
	to, err := s.svc.Merge.ShowsTo(ctx, repo, e.Top().Number, e.AddedBy)
	if err == nil && to != nil && (e.PublishTo == nil || *e.PublishTo != *to) {
		return errAudienceChanged
	}
	return err
}

// rejudge asks again, against the person who added e, for everything a merge asks for but the content.
func (s *MergeQueueService) rejudge(ctx context.Context, repo *model.Repository, q model.MergeQueue, e *model.MergeQueueEntry, tip plumbing.Hash, by MergeBy) (*mergePlan, error) {
	no := func(format string, args ...any) error {
		return &MergeRefusal{MergeBlocked, fmt.Sprintf(format, args...)}
	}
	pr, err := s.svc.Pull.GetByID(ctx, e.Top().PullID)
	if err != nil {
		return nil, err
	}
	if pr.State == model.PRStateMerged {
		return nil, no(mergedReason)
	}
	if e.AddedBy == nil {
		return nil, no("the account that added it was deleted")
	}
	user, err := s.svc.User.GetByID(ctx, *e.AddedBy)
	if err != nil {
		return nil, err
	}
	if user.Suspended() || !s.svc.Repo.CanWrite(ctx, repo, user.ID) {
		return nil, no("%s, who added it, can't write to this repository any more", user.Username)
	}
	if sees, err := s.svc.Pull.VisibleTo(ctx, pr, &user.ID); err != nil {
		return nil, err
	} else if !sees {
		return nil, no("%s, who added it, can't see it any more", user.Username)
	}
	by.UserID, by.Strategy, by.Queued = user.ID, e.Strategy, true
	p, err := s.svc.Merge.plan(ctx, repo, pr, mergeAsk{
		strategy: e.Strategy, message: e.Message, auto: e.Auto, by: by,
		actor: CloseActor{UserID: user.ID, Username: user.Username, Targets: e.Targets},
	}, tip)
	if err != nil {
		return nil, err
	}
	if p.base != q.Branch {
		return nil, no("its base branch changed")
	}
	same := slices.EqualFunc(p.members, e.Pulls, func(m stackMember, was model.MergeQueuePull) bool { return m.pr.ID == was.PullID })
	if !same {
		return nil, no("its Stack changed")
	}
	for i, m := range p.members {
		what := "it"
		if i < len(p.members)-1 {
			what = fmt.Sprintf("#%d, below it,", m.pr.Number)
		}
		switch {
		case m.pr.State == model.PRStateClosed:
			return nil, no("%s was closed", what)
		case m.pr.IsDraft:
			return nil, no("%s became a draft", what)
		case m.head.String() != e.Pulls[i].HeadSHA:
			return nil, no("%s has new commits", what)
		}
	}
	if err := p.readersSeeAllBelow(); err != nil {
		return nil, err
	}
	return p, s.svc.Merge.judgeMembers(ctx, p)
}

// readersSeeAllBelow refuses a Stack whose queue commit and Runs, which everybody who sees its top pull request can read,
// would show somebody commits that they can't see. The Bottom is on the Invite list of the branch that it lands on.
func (p *mergePlan) readersSeeAllBelow() error {
	top := p.top().pr
	for _, m := range p.members {
		if !listsWithin(m.pr.Lists, top.Lists) {
			return &MergeRefusal{MergeBlocked, fmt.Sprintf("not everybody who can see #%d can see all that it is stacked on", top.Number)}
		}
	}
	return nil
}

// buildLine gives each of the first entries a commit on top of the one ahead of it, and leaves those alone that have it.
func (s *MergeQueueService) buildLine(ctx context.Context, repo *model.Repository, q model.MergeQueue, rule *model.BranchProtection, tip plumbing.Hash, line []queued) (again bool, err error) {
	stopped := false
	for i, e := range line {
		note := waitsFor(line[:i], e)
		if stopped = stopped || note != "" || i >= rule.MergeQueueBuilds; stopped {
			if err := s.wait(ctx, repo, e, note, plumbing.ZeroHash); err != nil {
				return false, err
			}
			continue
		}
		conflicts := e.State == model.MergeQueueWaiting && e.BaseSHA == tip.String()
		if conflicts && i > 0 {
			stopped = true
			continue
		}
		if conflicts || e.BaseSHA != tip.String() {
			err := s.build(ctx, repo, rule, e, tip)
			var refusal *MergeRefusal
			switch {
			case err == nil:
			case !errors.As(err, &refusal):
				return false, err
			case i == 0 && refusal.Kind != MergeRaced:
				_, err := s.leave(ctx, repo, e.MergeQueueEntry, refusal.Msg, nil)
				return true, err
			case i == 0:
				// A head moved since it was read: the next round finds out.
				return true, nil
			default:
				stopped = true
				if err := s.wait(ctx, repo, e, model.MergeQueueNoteConflict, tip); err != nil {
					return false, err
				}
				continue
			}
		}
		tip = plumbing.NewHash(e.CommitSHA)
	}
	return false, nil
}

// waitsFor returns the note of an entry that may not be built on one ahead of it: its readers would find commits there that
// they can't see, or its Run would have secrets beside a fork's code. Nor may an approved Run hold a fork's code that
// joined without an approval, because nothing ran it.
func waitsFor(ahead []queued, e queued) string {
	readers := e.plan.top().pr.Lists
	for _, a := range ahead {
		for _, m := range a.plan.members {
			if !listsWithin(m.pr.Lists, readers) {
				return model.MergeQueueNotePrivate
			}
		}
	}
	for _, a := range ahead {
		if a.untrusted && (!e.untrusted || !a.RunsApproved) {
			return fmt.Sprintf("%s %d", model.MergeQueueNoteFork, a.Top().Number)
		}
	}
	return ""
}

// listsWithin reports whether everybody on the lists of readers is on those of hidden too.
func listsWithin(hidden, readers *model.PullLists) bool {
	if !hidden.Hidden() {
		return true
	}
	if hidden == nil || readers == nil {
		return false
	}
	for _, list := range []*int64{hidden.Head, hidden.Base} {
		is := func(other *int64) bool { return other != nil && *other == *list }
		if list != nil && !is(readers.Head) && !is(readers.Base) {
			return false
		}
	}
	return true
}

// wait takes the commit of an entry. on is the commit that a conflict is with.
func (s *MergeQueueService) wait(ctx context.Context, repo *model.Repository, e queued, note string, on plumbing.Hash) error {
	base := ""
	if !on.IsZero() {
		base = on.String()
	}
	if e.State == model.MergeQueueWaiting && e.Note == note && e.BaseSHA == base {
		return nil
	}
	if err := s.queue.Wait(ctx, e.ID, note, base); err != nil {
		return err
	}
	if e.CommitSHA != "" {
		s.cleanUp(ctx, repo, e.MergeQueueEntry)
	}
	return nil
}

// build makes the commit that e would leave on top of onto and starts its Runs. It is saved last: a stop before that
// builds it again, in place of the first one.
func (s *MergeQueueService) build(ctx context.Context, repo *model.Repository, rule *model.BranchProtection, e queued, onto plumbing.Hash) error {
	p, merge := e.plan, s.svc.Merge
	p.tip, p.bases[0] = onto, onto
	if err := merge.describe(ctx, p); err != nil {
		return err
	}
	author, err := merge.author(ctx, p.ask)
	if err != nil {
		return err
	}
	built, err := s.svc.Code.BuildStack(ctx, FullView(repo), p.base, onto, e.Strategy, author, p.merges)
	if err != nil {
		return p.mergeRefusalOf(err)
	}
	commit, top := built[len(built)-1].Result, p.top()
	// The branch can have got such a Workflow since the entry was added.
	if e.untrusted && !e.RunsApproved {
		if runs, err := s.startsRuns(ctx, repo, commit.String()); err != nil {
			return err
		} else if runs {
			return errRunUnapproved
		}
	}
	if err := s.svc.Code.SetQueueRef(ctx, FullView(repo), top.pr.Number, commit); err != nil {
		return err
	}
	e.BaseSHA, e.CommitSHA, e.TestedSHA = onto.String(), commit.String(), commit.String()
	same, err := s.svc.Code.SameFiles(ctx, FullView(repo), commit, top.head)
	if err != nil {
		return err
	}
	tested := false
	if same {
		checks, err := s.svc.BranchProtection.RequiredChecks(ctx, repo.ID, rule, top.head.String())
		if err != nil {
			return err
		}
		if tested = checks.AllPassed(); tested {
			e.TestedSHA = top.head.String()
		}
	}
	if tested {
		err = s.svc.WorkflowRun.CancelQueueRuns(ctx, repo, top.pr.Number)
	} else {
		err = s.svc.WorkflowRun.OnQueueCommit(ctx, repo, &top.pr, commit.String(), p.ask.actor.UserID, e.untrusted)
	}
	if err != nil {
		// External CI may still report, and the time limit takes care of the rest.
		slog.Error("merge queue: starting runs failed", "repo_id", repo.ID, "pull_number", top.pr.Number, "error", err)
	}
	for i := range e.Pulls {
		m := &e.Pulls[i]
		m.BaseSHA, m.ResultSHA, m.Message = built[i].Base.String(), built[i].Result.String(), p.merges[i].Message
	}
	still, err := s.queue.Built(ctx, e.MergeQueueEntry)
	if err != nil {
		return err
	}
	if !still {
		s.cleanUp(ctx, repo, e.MergeQueueEntry)
		return &MergeRefusal{MergeRaced, "it left the queue"}
	}
	return nil
}

// settle decides on the first entry. A failure further back can come from an entry ahead, so it waits until it is first.
func (s *MergeQueueService) settle(ctx context.Context, lock *store.MergeQueueLock, repo *model.Repository, q model.MergeQueue, rule *model.BranchProtection, first queued) (again bool, err error) {
	if first.State != model.MergeQueueTesting {
		return false, nil
	}
	checks, err := s.svc.BranchProtection.RequiredChecks(ctx, repo.ID, rule, first.TestedSHA)
	if err != nil {
		return false, err
	}
	limit := time.Duration(rule.MergeQueueTimeoutMinutes) * time.Minute
	reason := ""
	switch {
	case len(checks.Failed) > 0:
		reason = strings.Join(checks.Failed, ", ") + " failed"
	case checks.AllPassed():
		return s.land(ctx, lock, repo, q, first.MergeQueueEntry)
	case time.Since(*first.BuiltAt) > limit:
		reason = fmt.Sprintf("%s didn't report a result in %d minutes", strings.Join(checks.Missing, ", "), rule.MergeQueueTimeoutMinutes)
	default:
		return false, nil
	}
	_, err = s.leave(ctx, repo, first.MergeQueueEntry, reason, nil)
	return true, err
}

// land moves the branch to the commit of e, whose checks have passed, unless something a merge asks for no longer holds.
func (s *MergeQueueService) land(ctx context.Context, lock *store.MergeQueueLock, repo *model.Repository, q model.MergeQueue, e *model.MergeQueueEntry) (again bool, err error) {
	merge, tip := s.svc.Merge, plumbing.NewHash(e.BaseSHA)
	p, err := s.rejudge(ctx, repo, q, e, tip, MergeBy{TestedAt: e.TestedSHA})
	if err == nil {
		err = merge.describe(ctx, p)
	}
	if err == nil {
		for i := range p.merges {
			p.merges[i].Message = e.Pulls[i].Message
		}
		err = merge.judgeContent(ctx, p)
	}
	var refusal *MergeRefusal
	if errors.As(err, &refusal) {
		_, err := s.leave(ctx, repo, e, refusal.Msg, nil)
		return true, err
	}
	if err != nil {
		return false, err
	}
	// Another worker may have the queue once the connection is lost, and would take the mark below for a stop.
	if err := lock.Held(ctx); err != nil {
		return false, err
	}
	ctx = context.WithoutCancel(ctx)
	if still, err := s.queue.Landing(ctx, e.ID); err != nil || !still {
		return true, err
	}
	built := builtCommits(e)
	consent := func(ctx context.Context, audience int64) (bool, error) {
		to, err := s.queue.PublishTo(ctx, e.ID)
		return to != nil && *to == audience, err
	}
	err = s.svc.Code.LandBuilt(ctx, FullView(repo).Merging(p.ask.actor.UserID, consent), q.Branch, tip, built)
	if err != nil {
		if undo := s.queue.NotLanded(ctx, e.ID); undo != nil {
			return false, errors.Join(err, undo)
		}
		if errors.Is(err, ErrRefMoved) {
			return true, nil
		}
		if errors.Is(err, ErrPublishUnconfirmed) {
			_, err := s.leave(ctx, repo, e, errAudienceChanged.Msg, nil)
			return true, err
		}
		return false, err
	}
	return true, s.landed(ctx, p, e, built)
}

func builtCommits(e *model.MergeQueueEntry) []StackMerged {
	out := make([]StackMerged, len(e.Pulls))
	for i, m := range e.Pulls {
		out[i] = StackMerged{Base: plumbing.NewHash(m.BaseSHA), Head: plumbing.NewHash(m.HeadSHA), Result: plumbing.NewHash(m.ResultSHA)}
	}
	return out
}

// landed does the rest of the merge. The entry goes last, so that a stop on the way has the next look do it again.
func (s *MergeQueueService) landed(ctx context.Context, p *mergePlan, e *model.MergeQueueEntry, built []StackMerged) error {
	if _, err := s.svc.Merge.finish(ctx, p, built); err != nil {
		return err
	}
	// Its open Runs go on: the branch holds their commit now, and a cancelled one would leave a failed check on it.
	s.dropRef(ctx, p.repo, e)
	return s.queue.Landed(ctx, e.ID)
}

// recover settles an entry that a stop left while its branch was moving: the branch says whether it did.
func (s *MergeQueueService) recover(ctx context.Context, repo *model.Repository, q model.MergeQueue, e *model.MergeQueueEntry) error {
	held, err := s.svc.Code.Contains(ctx, FullView(repo), q.Branch, e.CommitSHA)
	if err != nil && !errors.Is(err, ErrRefNotFound) {
		return err
	}
	if !held {
		return s.queue.NotLanded(ctx, e.ID)
	}
	p := &mergePlan{repo: repo, base: q.Branch, tip: plumbing.NewHash(e.BaseSHA), ask: mergeAsk{
		strategy: e.Strategy, message: e.Message, auto: e.Auto, actor: CloseActor{Username: e.AddedByName, Targets: e.Targets},
	}}
	if e.AddedBy != nil {
		p.ask.actor.UserID = *e.AddedBy
	}
	if p.settings, err = s.svc.Repo.PullSettings(ctx, repo.ID); err != nil {
		return err
	}
	for _, m := range e.Pulls {
		pr, err := s.svc.Pull.GetByID(ctx, m.PullID)
		if err != nil {
			return err
		}
		pr.BaseBranch = q.Branch
		p.members = append(p.members, stackMember{pr: *pr, head: plumbing.NewHash(m.HeadSHA)})
		p.merges = append(p.merges, StackMergeMember{Branch: pr.HeadRef(), Head: plumbing.NewHash(m.HeadSHA), Message: m.Message})
		p.bases = append(p.bases, plumbing.NewHash(m.BaseSHA))
	}
	if top := p.top().pr; top.StackID != nil {
		st, err := s.svc.Stack.ForPull(ctx, repo.ID, top.Number)
		if err != nil {
			return err
		}
		if st.Index(top.ID) >= 0 {
			p.stack = st
		}
	}
	merge := s.svc.Merge
	if err := merge.describe(ctx, p); err != nil {
		return err
	}
	for _, m := range p.members {
		oids, err := merge.mergedLFS(ctx, repo, &m.pr, p.tip, m.head)
		if err != nil {
			slog.Error("merge queue: finding lfs objects to link failed", "repo_id", repo.ID, "pull_number", m.pr.Number, "error", err)
		}
		p.lfs = append(p.lfs, oids...)
	}
	if p.secrets, err = s.svc.PushScan.ForMerge(ctx, repo, p.ask.actor.UserID, q.Branch, p.heads()...); err != nil {
		return err
	}
	// Nothing was scanned before this, so the scan after the push must read every commit.
	p.secrets.mayPublish = true
	return s.landed(ctx, p, e, builtCommits(e))
}
