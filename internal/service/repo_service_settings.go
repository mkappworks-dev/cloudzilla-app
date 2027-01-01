package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func archiveGuard(isOwner bool) error {
	if !isOwner {
		return fmt.Errorf("only the repo owner or org owner can archive a repo: %w", ErrForbidden)
	}
	return nil
}

func templateGuard(isOwner bool) error {
	if !isOwner {
		return fmt.Errorf("only the repo owner or org owner can change template status: %w", ErrForbidden)
	}
	return nil
}

func (s *RepoService) Archive(ctx context.Context, repoID, userID int64) error {
	repo, err := s.repos.GetByID(ctx, repoID)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	if err := archiveGuard(s.IsOwner(ctx, repo, userID)); err != nil {
		return err
	}
	return s.repos.SetArchived(ctx, repoID, true)
}

func (s *RepoService) Unarchive(ctx context.Context, repoID, userID int64) error {
	repo, err := s.repos.GetByID(ctx, repoID)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	if err := archiveGuard(s.IsOwner(ctx, repo, userID)); err != nil {
		return err
	}
	return s.repos.SetArchived(ctx, repoID, false)
}

func (s *RepoService) SetTemplate(ctx context.Context, repoID, userID int64, isTemplate bool) error {
	repo, err := s.repos.GetByID(ctx, repoID)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	if err := templateGuard(s.IsOwner(ctx, repo, userID)); err != nil {
		return err
	}
	return s.repos.SetTemplate(ctx, repoID, isTemplate)
}

func (s *RepoService) UpdateMeta(ctx context.Context, repoID, userID int64, description, website, license string) error {
	repo, err := s.repos.GetByID(ctx, repoID)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	if !s.CanManage(ctx, repo, userID) {
		return fmt.Errorf("manage permission required: %w", ErrForbidden)
	}
	return s.repos.UpdateMeta(ctx, repoID, strings.TrimSpace(description), strings.TrimSpace(website), strings.TrimSpace(license))
}

func (s *RepoService) UpdateGeneral(ctx context.Context, repoID, userID int64, description, website, defaultBranch string) error {
	var refs *RefAccessService
	if s.code != nil {
		refs = s.code.refAccess
	}
	var moved bool
	// Make private holds the same lock, so a branch can't become private and the default at once.
	err := refs.whileRefsStay(repoID, func() (err error) {
		moved, err = s.updateGeneral(ctx, refs, repoID, userID, description, website, defaultBranch)
		return err
	})
	if err == nil && moved && s.defaultBranchMoved != nil {
		s.defaultBranchMoved(context.WithoutCancel(ctx), repoID)
	}
	return err
}

func (s *RepoService) updateGeneral(ctx context.Context, refs *RefAccessService, repoID, userID int64, description, website, defaultBranch string) (moved bool, err error) {
	repo, err := s.repos.GetByID(ctx, repoID)
	if err != nil {
		return false, fmt.Errorf("repo not found: %w", err)
	}
	if !s.CanManage(ctx, repo, userID) {
		return false, fmt.Errorf("manage permission required: %w", ErrForbidden)
	}
	branch := strings.TrimSpace(defaultBranch)
	if branch == "" {
		branch = repo.DefaultBranch
	}
	if branch != repo.DefaultBranch {
		if err := CheckContentWritable(repo); err != nil {
			return false, err
		}
		if refs != nil {
			live, err := refs.lists.LiveBranches(ctx, repoID)
			if err != nil {
				return false, err
			}
			if live[branch] != 0 {
				return false, ErrDefaultPrivate
			}
		}
	}
	branchRef := plumbing.NewBranchReferenceName(branch)
	if err := branchRef.Validate(); err != nil {
		return false, fmt.Errorf("%w: %q is not a valid branch name", ErrInvalidDefaultBranch, branch)
	}

	gitDir, _ := repoDirs(s.cfg.ReposRoot, repo.OwnerName, repo.Name)
	bare, err := gogit.PlainOpen(gitDir)
	if err != nil {
		return false, fmt.Errorf("open repo: %w", err)
	}
	if err := requireBranchUnlessEmpty(bare, branchRef); err != nil {
		return false, err
	}
	oldHead, err := bare.Storer.Reference(plumbing.HEAD)
	if err != nil {
		return false, fmt.Errorf("read HEAD: %w", err)
	}
	// Rewritten even when unchanged so a save repairs a HEAD that drifted from the column.
	if err := bare.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, branchRef)); err != nil {
		return false, fmt.Errorf("set HEAD: %w", err)
	}
	if err := s.repos.UpdateGeneral(ctx, repoID, strings.TrimSpace(description), strings.TrimSpace(website), branch); err != nil {
		if rbErr := bare.Storer.SetReference(oldHead); rbErr != nil {
			slog.Error("restore HEAD after failed settings update", "repo_id", repoID, "error", rbErr)
		}
		return false, err
	}
	return branch != repo.DefaultBranch, nil
}

func (s *RepoService) WithDefaultBranchMoved(fn func(ctx context.Context, repoID int64)) *RepoService {
	s.defaultBranchMoved = fn
	return s
}

// A repo with no branches is let through: the first push creates the branch.
func requireBranchUnlessEmpty(bare *gogit.Repository, branchRef plumbing.ReferenceName) error {
	_, err := bare.Storer.Reference(branchRef)
	if !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return err
	}
	branches, err := bare.Branches()
	if err != nil {
		return fmt.Errorf("list branches: %w", err)
	}
	defer branches.Close()
	_, err = branches.Next()
	switch {
	case errors.Is(err, io.EOF):
		return nil
	case err != nil:
		return fmt.Errorf("list branches: %w", err)
	}
	return fmt.Errorf("%w: %q is not a branch in this repository", ErrInvalidDefaultBranch, branchRef.Short())
}

func (s *RepoService) UpdateFeatureToggles(ctx context.Context, repoID, userID int64, f model.FeatureSettings) error {
	repo, err := s.repos.GetByID(ctx, repoID)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	if !s.CanManage(ctx, repo, userID) {
		return fmt.Errorf("manage permission required: %w", ErrForbidden)
	}
	if err := s.repos.UpdateFeatureToggles(ctx, repoID, f); err != nil {
		return err
	}
	s.featuresChanged(repoID, f)
	return nil
}

var ErrCodeNavigationOff = errors.New("code navigation is turned off for this instance, so a repository can't change it")

func (s *RepoService) SetCodeNavigation(ctx context.Context, repo *model.Repository, userID int64, on bool) error {
	if !s.CanManage(ctx, repo, userID) {
		return fmt.Errorf("manage permission required: %w", ErrForbidden)
	}
	if s.symbols == nil || !s.symbols.Enabled(ctx) {
		return ErrCodeNavigationOff
	}
	if err := s.repos.SetCodeNavigation(ctx, repo.ID, on); err != nil {
		return err
	}
	s.featuresChanged(repo.ID, model.FeatureSettings{CodeNavigation: on})
	return nil
}

func (s *RepoService) featuresChanged(repoID int64, f model.FeatureSettings) {
	if s.symbols != nil && !f.CodeNavigation {
		s.symbols.Forget(repoID)
	}
}

var ErrNoMergeMethod = errors.New("at least one merge method must stay enabled")

func (s *RepoService) PullSettings(ctx context.Context, repoID int64) (model.PullSettings, error) {
	return s.repos.GetPullSettings(ctx, repoID)
}

func (s *RepoService) UpdatePullSettings(ctx context.Context, repoID, userID int64, p model.PullSettings) error {
	repo, err := s.repos.GetByID(ctx, repoID)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	if !s.CanManage(ctx, repo, userID) {
		return fmt.Errorf("manage permission required: %w", ErrForbidden)
	}
	if !p.AllowsAny() {
		return ErrNoMergeMethod
	}
	return s.repos.UpdatePullSettings(ctx, repoID, p)
}

func (s *RepoService) UpdateVisibility(ctx context.Context, repoID, userID int64, private bool) error {
	repo, err := s.repos.GetByID(ctx, repoID)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	if !s.CanManage(ctx, repo, userID) {
		return fmt.Errorf("manage permission required: %w", ErrForbidden)
	}
	return s.repos.UpdateVisibility(ctx, repoID, private)
}
