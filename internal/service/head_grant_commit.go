package service

import (
	"context"
	"errors"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var (
	ErrBaseCommitsPrivateBranch = errors.New("the base branch is private, so its commits can't go into the fork")
	ErrBaseCommitsPrivate       = errors.New("the base repository is private, and people who can't read it can read the fork, so its commits can't go into the fork")
)

// MaintainerCommit is a commit the server makes on a fork's branch for somebody whom only edits by maintainers let in. A
// nil one is anybody else's.
type MaintainerCommit struct {
	svc    *HeadGrantService
	fork   *model.Repository
	branch string
	userID int64
	grant  *HeadGrant
}

// Commit answers ErrNoHeadGrant unless the grant holds.
func (s *HeadGrantService) Commit(ctx context.Context, fork *model.Repository, branch string, userID int64) (*MaintainerCommit, error) {
	if ok, err := s.Holds(ctx, fork, branch, userID); err != nil {
		return nil, err
	} else if !ok {
		return nil, ErrNoHeadGrant
	}
	return &MaintainerCommit{svc: s, fork: fork, branch: branch, userID: userID}, nil
}

// Check is HeadGrantService.Check for the commit, which every path that makes one must run.
func (c *MaintainerCommit) Check(ctx context.Context) RefCheck {
	return func(git *gogit.Repository, old, new plumbing.Hash) error {
		if c == nil {
			return nil
		}
		grant, err := c.svc.Check(ctx, c.fork, git, c.userID, &packp.Command{Name: plumbing.NewBranchReferenceName(c.branch), Old: old, New: new})
		c.grant = grant
		return err
	}
}

// Actor is a, and why they could commit.
func (c *MaintainerCommit) Actor(a CloseActor) CloseActor {
	if c != nil && c.grant != nil {
		a.Grants = map[plumbing.ReferenceName]*HeadGrant{plumbing.NewBranchReferenceName(c.branch): c.grant}
	}
	return a
}

// PullHead is where a commit to the head branch of a pull request goes.
type PullHead struct {
	Repo       *model.Repository
	Refs       RefView
	Maintainer *MaintainerCommit
}

// ForkHead is the PullHead of a pull request from a fork, or ErrNoHeadGrant when it doesn't let userID in. targets are the
// repositories their token is limited to.
func (s *HeadGrantService) ForkHead(ctx context.Context, pr *model.PullRequest, userID int64, targets []string) (PullHead, error) {
	fork, err := s.fork(ctx, pr)
	if errors.Is(err, ErrMaintainerEditsNotFork) {
		return PullHead{}, ErrNoHeadGrant
	}
	if err != nil {
		return PullHead{}, err
	}
	if len(targets) > 0 && !model.TargetsCover(targets, fork.OwnerName, fork.Name) {
		return PullHead{}, ErrNoHeadGrant
	}
	commit, err := s.Commit(ctx, fork, pr.HeadBranch, userID)
	if err != nil {
		return PullHead{}, err
	}
	if s.repos.writesOrdinarily(ctx, fork, userID) {
		commit = nil
	}
	refs, err := s.TransportView(ctx, fork, userID)
	if err != nil {
		return PullHead{}, err
	}
	return PullHead{Repo: fork, Refs: refs, Maintainer: commit}, nil
}

// CheckBaseCommits refuses to copy commits of the base branch into the fork when somebody who can't read them there could
// read them here.
func (s *HeadGrantService) CheckBaseCommits(ctx context.Context, base *model.Repository, pr *model.PullRequest, fork *model.Repository) error {
	if s.access.isPrivate(ctx, base.ID, pr.BaseBranch) {
		return ErrBaseCommitsPrivateBranch
	}
	if base.Private && (!fork.Private || !s.repos.CanRead(adminmode.Without(ctx), base, &pr.AuthorID)) {
		return ErrBaseCommitsPrivate
	}
	return nil
}
