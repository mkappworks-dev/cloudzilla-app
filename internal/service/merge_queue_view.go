package service

import (
	"context"
	"errors"
	"slices"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// QueueLine is the queue of a branch as one viewer sees it, the next one to merge first.
type QueueLine struct {
	// Rule is nil when the branch has no queue.
	Rule   *model.BranchProtection
	Places []QueuePlace
}

// QueuePlace is one entry. Entry is nil for one that the viewer can't see.
type QueuePlace struct {
	Entry *model.MergeQueueEntry
	// Pulls are those of Entry, in its order.
	Pulls []model.PullRequest
	// Checks are those of the commit that is tested, if there is one, and Statuses what reported on it.
	Checks   RequiredChecks
	Statuses []model.CommitStatus
}

// Line answers ErrRefNotFound for a branch that the viewer of v can't see.
func (s *MergeQueueService) Line(ctx context.Context, v RefView, repo *model.Repository, branch string) (*QueueLine, error) {
	if !s.svc.Code.HasBranch(ctx, v, branch) {
		return nil, ErrRefNotFound
	}
	rule, err := s.svc.BranchProtection.QueueRule(ctx, repo.ID, branch)
	if err != nil {
		return nil, err
	}
	line := &QueueLine{Rule: rule}
	if rule == nil {
		return line, nil
	}
	entries, err := s.queue.EntriesOf(ctx, repo.ID, branch)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		place, err := s.place(ctx, v, rule, &entries[i])
		if err != nil {
			return nil, err
		}
		line.Places = append(line.Places, place)
	}
	return line, nil
}

func (s *MergeQueueService) place(ctx context.Context, v RefView, rule *model.BranchProtection, e *model.MergeQueueEntry) (QueuePlace, error) {
	place := QueuePlace{Entry: e}
	for _, m := range e.Pulls {
		pr, err := s.svc.Pull.GetByID(ctx, m.PullID)
		if err != nil {
			return QueuePlace{}, err
		}
		if !v.SeesPull(pr) {
			return QueuePlace{}, nil
		}
		place.Pulls = append(place.Pulls, *pr)
	}
	if e.TestedSHA == "" {
		return place, nil
	}
	var err error
	if place.Statuses, err = s.svc.BranchProtection.commitStatuses.ListBySHA(ctx, rule.RepoID, e.TestedSHA); err != nil {
		return QueuePlace{}, err
	}
	place.Checks = requiredChecks(rule, place.Statuses)
	return place, nil
}

// Standing is how a pull request stands with the queue it merges through, as one viewer sees it.
type Standing struct {
	Branch string
	Line   *QueueLine
	// In is set while the pull request is in the queue. Place counts from 1, and is 0 when its entry also holds a pull
	// request that the viewer can't see.
	In    bool
	Place int
	// Left says why the queue took it out last, or is nil.
	Left *model.PullEvent
}

// StandingOf returns nil when pr merges through no queue, or through that of a branch which the viewer can't see.
func (s *MergeQueueService) StandingOf(ctx context.Context, v RefView, repo *model.Repository, pr *model.PullRequest) (*Standing, error) {
	rule, branch, err := s.RuleFor(ctx, pr)
	if err != nil || rule == nil || !v.SeesBranch(branch) {
		return nil, err
	}
	line, err := s.Line(ctx, v, repo, branch)
	if err != nil {
		return nil, err
	}
	out := &Standing{Branch: branch, Line: line}
	for i, p := range line.Places {
		if slices.ContainsFunc(p.Pulls, func(m model.PullRequest) bool { return m.ID == pr.ID }) {
			out.In, out.Place = true, i+1
			return out, nil
		}
	}
	queued, err := s.queue.Queued(ctx, []int64{pr.ID})
	if err != nil || queued[pr.ID] {
		out.In = queued[pr.ID]
		return out, err
	}
	events, err := s.svc.PullEvent.ListByPull(ctx, pr.ID)
	if err != nil {
		return nil, err
	}
	for i := range events {
		switch events[i].Type {
		case model.PullEventQueued:
			out.Left = nil
		case model.PullEventUnqueued:
			if out.Left = nil; events[i].Detail != "" {
				out.Left = &events[i]
			}
		}
	}
	return out, nil
}

// ApprovesRun returns the first head among pulls that adding them by hand to the queue of branch approves a Run of, or "".
// It judges the commits of seen where that names one for each of pulls, and otherwise their heads now.
func (s *MergeQueueService) ApprovesRun(ctx context.Context, repo *model.Repository, branch string, pulls []model.PullRequest, seen SeenHeads) (string, error) {
	shown := append(slices.Clone(seen.Below), seen.Head)
	if len(shown) != len(pulls) {
		shown = make([]string, len(pulls))
	}
	var theirs []string
	for i := range pulls {
		head := shown[i]
		if head == "" {
			commit, _, err := s.svc.Code.ResolveRef(ctx, FullView(repo), pulls[i].HeadRef())
			if err != nil {
				return "", err
			}
			head = commit.Hash.String()
		}
		if untrusted, err := s.bringsForkCode(ctx, repo, &pulls[i], head); err != nil {
			return "", err
		} else if untrusted {
			theirs = append(theirs, head)
		}
	}
	if len(theirs) == 0 {
		return "", nil
	}
	tip, _, err := s.svc.Code.ResolveRef(ctx, FullView(repo), branch)
	if err != nil {
		return "", err
	}
	if runs, err := s.startsRuns(ctx, repo, append(theirs, tip.Hash.String())...); err != nil || !runs {
		return "", err
	}
	return theirs[0], nil
}

// Branches lists the branches with a queue that the viewer of v can see, the default branch first.
func (s *MergeQueueService) Branches(ctx context.Context, v RefView, repo *model.Repository) ([]string, error) {
	rules, err := s.svc.BranchProtection.List(ctx, repo.ID)
	if err != nil || !slices.ContainsFunc(rules, func(r *model.BranchProtection) bool { return r.MergeQueue }) {
		return nil, err
	}
	refs, err := s.svc.Code.ListRefs(ctx, v, repo.DefaultBranch)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, b := range refs.Branches {
		if rule := store.MatchProtection(rules, b.Name); rule == nil || !rule.MergeQueue {
			continue
		}
		if b.IsDefault {
			out = slices.Insert(out, 0, b.Name)
		} else {
			out = append(out, b.Name)
		}
	}
	return out, nil
}

func (s *MergeQueueService) Count(ctx context.Context, repoID int64, branches []string) (int, error) {
	return s.queue.Count(ctx, repoID, branches)
}

// Places says where each of the pull requests is queued, except in the queue of a branch that viewer can't see. All of them must be visible to viewer.
func (s *MergeQueueService) Places(ctx context.Context, pullIDs []int64, viewer *int64) (map[int64]model.MergeQueuePlace, error) {
	return s.queue.Places(ctx, pullIDs, viewer)
}

// Untested reports whether no Workflow on branch runs for its queue, so that only external CI can report there. It
// answers false when Workflows are off, where external CI is the only kind.
func (s *MergeQueueService) Untested(ctx context.Context, repo *model.Repository, branch string) (bool, error) {
	if _, on, err := s.svc.WorkflowRun.eligible(ctx, repo); err != nil || !on {
		return false, err
	}
	tip, _, err := s.svc.Code.ResolveRef(ctx, FullView(repo), branch)
	if errors.Is(err, ErrRefNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	runs, err := s.startsRuns(ctx, repo, tip.Hash.String())
	return !runs, err
}
