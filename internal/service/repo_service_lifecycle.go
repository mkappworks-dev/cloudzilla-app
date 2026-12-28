package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func deleteGuard(isOwner bool) error {
	if !isOwner {
		return fmt.Errorf("only the repo owner or org owner can delete a repo: %w", ErrForbidden)
	}
	return nil
}

func (s *RepoService) Delete(ctx context.Context, repoID, userID int64) error {
	repo, err := s.repos.GetByID(ctx, repoID)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	if err := deleteGuard(s.IsOwner(ctx, repo, userID)); err != nil {
		return err
	}

	// deleted_at carries the suffix's second so Restore and purge find this
	// row's copy among other holders' copies of the name.
	now := time.Now()
	gitDir, _ := repoDirs(s.cfg.ReposRoot, repo.OwnerName, repo.Name)
	dirs := []string{gitDir}
	wikiDir, err := s.ownWikiDir(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		return err
	}
	if wikiDir != "" {
		dirs = append(dirs, wikiDir)
	}
	var moved []dirMove
	move := func() (err error) {
		if moved, err = renameDirs(movesAside(deletedSuffix(now), dirs...)); err != nil {
			return fmt.Errorf("rename git dir for soft delete: %w", err)
		}
		return nil
	}
	if err := s.repos.Delete(ctx, repoID, repo.OwnerName, userID, now, move); err != nil {
		revertDirs(moved)
		return err
	}
	s.closeFromDeletedHead(ctx, repoID, userID)
	return nil
}

func (s *RepoService) closeFromDeletedHead(ctx context.Context, repoID, actorID int64) {
	if s.pulls == nil {
		return
	}
	if _, err := s.pulls.CloseFromHead(ctx, repoID, "", "head repository was deleted", actorID, []int64{}); err != nil {
		slog.Warn("repo delete: closing pull requests from this head failed", "repo_id", repoID, "error", err)
	}
}

func (s *RepoService) Restore(ctx context.Context, repoID, requesterID int64, isSuperadmin bool) error {
	repo, err := s.repos.GetDeletedByID(ctx, repoID)
	if err != nil {
		return fmt.Errorf("deleted repo not found: %w", err)
	}
	if !isSuperadmin && !s.IsOwner(ctx, repo, requesterID) {
		return fmt.Errorf("forbidden: only the repo's owner or a superadmin can restore a repo")
	}
	if err := s.quota.CheckNewRepo(ctx, RepoQuotaOwner(repo)); err != nil {
		return err
	}

	// A soft-deleted org repo does not hold its name, so the name may have a new
	// holder even when this row's copy is gone; restoring beside it would share
	// its dirs.
	// The live wiki path is not checked: repos deleted before wikis moved with
	// them left theirs there, and renameDirs never overwrites one.
	gitDir, wikiDir := repoDirs(s.cfg.ReposRoot, repo.OwnerName, repo.Name)
	_, err = s.repos.GetByOwnerName(ctx, repo.OwnerName, repo.Name)
	switch {
	case err == nil, pathTaken(gitDir):
		return fmt.Errorf("restore conflict: %w", ErrRepoNameTaken)
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	suffix, ok := deletedCopySuffix(s.cfg.ReposRoot, *repo)
	if !ok {
		return fmt.Errorf("restore: no soft-deleted copy of %s/%s on disk", repo.OwnerName, repo.Name)
	}
	var restored []dirMove
	move := func() (err error) {
		if restored, err = renameDirs([]dirMove{{from: gitDir + suffix, to: gitDir}, {from: wikiDir + suffix, to: wikiDir}}); err != nil {
			return fmt.Errorf("rename git dir back on restore: %w", err)
		}
		return nil
	}

	if err := s.repos.Restore(ctx, repoID, repo.OwnerName, move); err != nil {
		revertDirs(restored)
		return err
	}
	s.quota.Recompute(repo)
	return nil
}

func (s *RepoService) GetDeleted(ctx context.Context, ownerName, name string) (*model.Repository, error) {
	return s.repos.GetDeletedByOwnerAndName(ctx, ownerName, name)
}

func (s *RepoService) GetDeletedByID(ctx context.Context, id int64) (*model.Repository, error) {
	return s.repos.GetDeletedByID(ctx, id)
}

func (s *RepoService) PurgeExpired(ctx context.Context) error {
	cutoff := time.Now().Add(-model.DeletedRepoRetention)
	// The purge cascades to the asset rows, so their keys are read first.
	var assets []model.ReleaseAsset
	if s.releaseAssets != nil {
		var err error
		if assets, err = s.releaseAssets.listByReposDeletedBefore(ctx, cutoff); err != nil {
			slog.Warn("repo purge: list release assets failed; their objects stay as orphans", "error", err)
		}
	}
	var packageKeys map[int64][]string
	if s.packages != nil {
		var err error
		if packageKeys, err = s.packages.GenericKeysByRepo(ctx, cutoff); err != nil {
			slog.Warn("repo purge: list generic package files failed; their objects stay as orphans", "error", err)
		}
	}
	expired, err := s.repos.PurgeExpired(ctx, cutoff)
	if err != nil {
		return fmt.Errorf("purge expired repos: %w", err)
	}
	for _, r := range expired {
		removeDeletedCopy(s.cfg.ReposRoot, r)
		s.removeStrandedWiki(ctx, r.OwnerName, r.Name)
		if s.releaseAssets != nil {
			s.releaseAssets.DeleteObjects(ctx, assetsOfRepo(assets, r.ID))
		}
		if s.packages != nil {
			s.packages.DeleteObjects(ctx, packageKeys[r.ID])
		}
		if s.workflowLogs != nil {
			if err := s.workflowLogs.DeleteForRepo(ctx, r.ID); err != nil {
				slog.Warn("repo purge: delete CI logs and artifacts failed; the sweep will retry", "repo_id", r.ID, "error", err)
			}
		}
		if s.attachments != nil {
			if err := s.attachments.DeleteForRepo(ctx, r.ID); err != nil {
				slog.Warn("repo purge: delete attachments failed; the sweep will retry", "repo_id", r.ID, "error", err)
			}
		}
	}
	return nil
}

func assetsOfRepo(assets []model.ReleaseAsset, repoID int64) []model.ReleaseAsset {
	var out []model.ReleaseAsset
	for _, a := range assets {
		if a.RepoID == repoID {
			out = append(out, a)
		}
	}
	return out
}
