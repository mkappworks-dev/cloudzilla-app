package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func headDeleteRefusal(err error) error {
	if errors.Is(err, ErrForcePushBlocked) {
		return &MergeRefusal{MergeBlocked, "cannot delete a branch whose protection rule blocks force pushes"}
	}
	if IsRuleRefusal(err) {
		return &MergeRefusal{MergeBlocked, err.Error()}
	}
	return err
}

// DeleteHead deletes the head branch of a merged pull request. at, when non-zero, is the commit the branch must still point at, so commits pushed since the merge survive.
func (s *MergeService) DeleteHead(ctx context.Context, repo *model.Repository, pr *model.PullRequest, actor CloseActor, at plumbing.Hash) error {
	name := pr.HeadBranch
	switch {
	case pr.CrossRepo:
		return &MergeRefusal{MergeBlocked, "the head branch is in another repository"}
	case repo.ContentReadOnly():
		return &MergeRefusal{MergeBlocked, "this repository is read-only"}
	case name == repo.DefaultBranch || name == pr.BaseBranch:
		return &MergeRefusal{MergeBlocked, "cannot delete the default or base branch"}
	}
	// The actor's view, because the name may since have gone to a private branch that they can't see.
	refs, err := s.svc.RefAccess.View(ctx, repo, &actor.UserID)
	if err != nil {
		return fmt.Errorf("ref view: %w", err)
	}
	tip := plumbing.NewHash(s.svc.Code.RefHash(ctx, refs, plumbing.NewBranchReferenceName(name)))
	if tip.IsZero() {
		return &MergeRefusal{MergeBlocked, "the head branch no longer exists"}
	}
	if at.IsZero() {
		at = tip
	}
	if err := s.svc.BranchProtection.CheckDelete(ctx, repo.ID, actor.UserID, name); err != nil {
		return headDeleteRefusal(err)
	}
	others, err := s.svc.Repo.OpenPullsFromHead(ctx, repo, name)
	if err != nil {
		return fmt.Errorf("list pull requests from head: %w", err)
	}
	if len(others) > 0 {
		return &MergeRefusal{MergeBlocked, "another open pull request uses this branch as its head"}
	}
	stacked, err := s.svc.Stack.IsMemberBase(ctx, repo.ID, name)
	if err != nil {
		return fmt.Errorf("check stacks on branch: %w", err)
	}
	if stacked {
		return &MergeRefusal{MergeBlocked, StackedBaseMessage}
	}
	wasPrivate, err := s.svc.Code.DeleteBranchAt(ctx, refs, name, at)
	if err != nil {
		if errors.Is(err, ErrRefMoved) {
			return &MergeRefusal{MergeRaced, MergeRacedMessage}
		}
		return err
	}
	s.svc.PullEvent.RecordBestEffort(ctx, pr, actor.UserID, actor.Username, model.PullEventHeadDeleted, name)
	if !wasPrivate {
		s.svc.Webhook.DispatchAsync(repo.ID, "delete", s.svc.Webhook.RefPayload(*repo, actor.Username, "branch", name, at.String()))
		s.svc.PushMirror.OnRefsChangedAsync(repo.ID)
	}
	return nil
}
