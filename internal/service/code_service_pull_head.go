package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/revlist"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// PullHeadRef is the ref in the base repository that holds a cross-repository pull request's head commit.
func PullHeadRef(number int) plumbing.ReferenceName {
	return plumbing.ReferenceName(fmt.Sprintf("refs/pull/%d/head", number))
}

const queueRefs = "refs/queue/"

// QueueRef is the ref that holds the commit a merge queue tests for the entry of a pull request, which is the top one of a
// Stack.
func QueueRef(number int) plumbing.ReferenceName {
	return plumbing.ReferenceName(queueRefs + strconv.Itoa(number))
}

// CopyPullHead writes no ref: the PR number is not known until the row exists.
//
// It reads the head repository as everybody does: a pull request in base can't be hidden by an Invite list of its fork.
func (s *CodeService) CopyPullHead(ctx context.Context, headRepo *model.Repository, headBranch string, baseRepo *model.Repository) (plumbing.Hash, error) {
	headView := FullView(headRepo)
	if s.refAccess != nil {
		var err error
		if headView, err = s.refAccess.PublicView(ctx, headRepo); err != nil {
			return plumbing.ZeroHash, err
		}
	}
	head, err := s.openView(ctx, headView)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("open head repository: %w", err)
	}
	base, err := s.openView(ctx, FullView(baseRepo))
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("open base repository: %w", err)
	}
	tipRef, err := head.Reference(plumbing.NewBranchReferenceName(headBranch), true)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("head branch %q: %w", headBranch, err)
	}
	tip := tipRef.Hash()
	if err := s.copyObjects(ctx, head, base, tip, headRepo, baseRepo, packLimits(s.cfg)); err != nil {
		return plumbing.ZeroHash, err
	}
	if err := s.refAccess.refuseHiddenCommits(ctx, baseRepo, base, tip); err != nil {
		return plumbing.ZeroHash, err
	}
	return tip, nil
}

func (s *CodeService) copyObjects(ctx context.Context, src, dst *gogit.Repository, tip plumbing.Hash, from, to *model.Repository, limits gittransport.PackLimits) error {
	fromDir, err := s.repoPath(ctx, from.OwnerName, from.Name)
	if err != nil {
		return err
	}
	toDir, err := s.repoPath(ctx, to.OwnerName, to.Name)
	if err != nil {
		return err
	}
	// The walk may only skip commits the source store can read; a dst-only commit would fail it.
	var have []plumbing.Hash
	branches, err := dst.Branches()
	if err != nil {
		return fmt.Errorf("list base branches: %w", err)
	}
	_ = branches.ForEach(func(ref *plumbing.Reference) error {
		if src.Storer.HasEncodedObject(ref.Hash()) == nil {
			have = append(have, ref.Hash())
		}
		return nil
	})

	hashes, err := revlist.Objects(src.Storer, []plumbing.Hash{tip}, have)
	if err != nil {
		return fmt.Errorf("list head objects: %w", err)
	}
	missing := slices.DeleteFunc(hashes, func(h plumbing.Hash) bool { return dst.Storer.HasEncodedObject(h) == nil })
	err = gittransport.StoreLoose(ctx, filepath.Join(toDir, "objects"), limits, func() (int64, error) { return DirSize(fromDir) }, missing,
		func(h plumbing.Hash) (plumbing.EncodedObject, error) {
			return src.Storer.EncodedObject(plumbing.AnyObject, h)
		})
	if err != nil {
		return fmt.Errorf("copy head objects: %w", err)
	}
	return nil
}

func (s *CodeService) SetPullHeadRef(ctx context.Context, v RefView, number int, commit plumbing.Hash) error {
	return s.writeServerRef(ctx, v, PullHeadRef(number), commit)
}

// SetQueueRef removes the ref when commit is zero.
func (s *CodeService) SetQueueRef(ctx context.Context, v RefView, number int, commit plumbing.Hash) error {
	if !commit.IsZero() {
		return s.writeServerRef(ctx, v, QueueRef(number), commit)
	}
	repo, err := s.openView(ctx, v)
	if err != nil {
		return err
	}
	return repo.Storer.RemoveReference(QueueRef(number))
}

func (s *CodeService) writeServerRef(ctx context.Context, v RefView, name plumbing.ReferenceName, commit plumbing.Hash) error {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return err
	}
	gitDir, err := s.repoPath(ctx, v.repo.OwnerName, v.repo.Name)
	if err != nil {
		return err
	}
	return setServerRef(repo, gitDir, name, commit)
}

// setServerRef makes room for name when somebody pushed a ref with the name of its folder, which was once allowed.
func setServerRef(repo *gogit.Repository, gitDir string, name plumbing.ReferenceName, commit plumbing.Hash) error {
	err := gitref.Replace(gitDir, name, commit)
	if err == nil {
		return nil
	}
	parts := strings.SplitN(name.String(), "/", 3)
	folder := plumbing.ReferenceName(parts[0] + "/" + parts[1])
	blocker, lookup := repo.Storer.Reference(folder)
	if lookup != nil {
		return err
	}
	if rerr := repo.Storer.RemoveReference(folder); rerr != nil {
		return errors.Join(err, rerr)
	}
	slog.Warn("removed a ref that was in the way of the server's own", "ref", folder, "commit", blocker.Hash())
	return gitref.Replace(gitDir, name, commit)
}
