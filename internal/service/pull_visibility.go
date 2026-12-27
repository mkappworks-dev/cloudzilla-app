package service

import (
	"context"
	"errors"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrPullNotInvited = errors.New("this person can't see the pull request; invite them first")

// SeesPull is RefView.SeesPull for a caller without a view. A nil service knows no lists and shows no hidden pull request.
func (s *RefAccessService) SeesPull(ctx context.Context, pr *model.PullRequest, viewerID *int64) (bool, error) {
	if !pr.Lists.Hidden() {
		return true, nil
	}
	if s == nil {
		return false, nil
	}
	repo, err := s.repos.GetByID(ctx, pr.RepoID)
	if err != nil {
		return false, err
	}
	v, err := s.View(ctx, repo, viewerID)
	return err == nil && v.SeesPull(pr), err
}

// unopened stands for a pull request that isn't made yet, so the pickers on its form can ask who would see it. A branch
// that v's viewer can't see changes nothing, or the pickers would tell them that it exists.
func (s *RefAccessService) unopened(ctx context.Context, v RefView, repo *model.Repository, head, base string, crossRepo bool) (*model.PullRequest, error) {
	pr := &model.PullRequest{RepoID: repo.ID, HeadBranch: head, BaseBranch: base, CrossRepo: crossRepo, Lists: &model.PullLists{}}
	if s == nil {
		return pr, nil
	}
	live, err := s.lists.LiveBranches(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	if list, ok := live[head]; ok && !crossRepo && v.SeesBranch(head) {
		pr.Lists.Head = &list
	}
	if list, ok := live[base]; ok && v.SeesBranch(base) {
		pr.Lists.Base = &list
	}
	return pr, nil
}

// checkPullBranches refuses a branch the author can't see as one that doesn't exist. A name that is no branch, such as a
// commit, has to be public, because no Invite list would follow it.
func (s *RefAccessService) checkPullBranches(ctx context.Context, repo *model.Repository, v RefView, head, base string, crossRepo bool) error {
	if s == nil {
		return nil
	}
	if strict, err := s.lists.Strict(ctx, repo.ID); err != nil || !strict {
		return err
	}
	public, err := s.PublicView(ctx, repo)
	if err != nil {
		return err
	}
	readable := func(name string) bool {
		if s.code.RefHash(ctx, v, plumbing.NewBranchReferenceName(name)) != "" {
			return true
		}
		_, _, err := s.code.ResolveRef(ctx, public, name)
		return err == nil
	}
	if !readable(base) {
		return ErrPullBaseBranchMissing
	}
	if !crossRepo && !readable(head) {
		return ErrPullHeadBranchMissing
	}
	return nil
}

// refuseHiddenCommits stops a pull request from a fork, whose head everybody may read, from showing a commit that only a
// private branch of repo holds.
func (s *RefAccessService) refuseHiddenCommits(ctx context.Context, repo *model.Repository, git *gogit.Repository, tip plumbing.Hash) error {
	if s == nil {
		return nil
	}
	live, err := s.lists.LiveBranches(ctx, repo.ID)
	if err != nil {
		return err
	}
	held, err := s.privateListsOf(ctx, repo, git, live, tip, 0)
	if err != nil {
		return fmt.Errorf("private commits: %w", err)
	}
	if len(held) > 0 {
		return ErrPullShowsPrivate
	}
	return nil
}
