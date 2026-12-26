package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// A layer may take importFileTimeout; the sweep must not drop the pending package under it.
const importPendingTTL = importFileTimeout + time.Hour

var (
	errImageNameInvalid = errors.New("the image's name isn't valid here")
	errImageNameTaken   = errors.New("the image's name is in use here")
	errImageNeedsAdmin  = errors.New("the image's name needs admin rights on the repository")
	errLayerMismatch    = errors.New("a layer doesn't match its digest or size")
	errLayerTooBig      = errors.New("a layer is larger than registry.max_blob_bytes")
)

// importTarget finds or starts the package that takes an imported image. Unlike a push it doesn't count toward
// registry.max_pending_per_user, so an import can't block its importer's docker push.
func (s *RegistryService) importTarget(ctx context.Context, repo *model.Repository, userID int64, image string) (int64, error) {
	if !ValidRegistryName(strings.ToLower(repo.OwnerName) + "/" + image) {
		return 0, errImageNameInvalid
	}
	owner := importOwner(repo)
	if first, _, _ := strings.Cut(image, "/"); !strings.EqualFold(first, repo.Name) {
		find, err := s.reposOf(ctx, owner.Name)
		if err != nil {
			return 0, err
		}
		if find(first) != nil {
			return 0, errImageNameTaken
		}
		if !s.repos.CanManage(ctx, repo, userID) {
			return 0, errImageNeedsAdmin
		}
	}
	id, repoID, err := s.registry.LinkedPackage(ctx, owner, image)
	switch {
	case err == nil && repoID == repo.ID:
		return id, nil
	case err == nil:
		return 0, errImageNameTaken
	case !errors.Is(err, sql.ErrNoRows):
		return 0, err
	}
	now := s.now()
	stale, err := s.registry.DeleteExpiredPending(ctx, owner, image, userID, now)
	if err != nil {
		return 0, err
	}
	removeSpool(stale)
	id, err = s.registry.CreatePending(ctx, owner, image, userID, now.Add(importPendingTTL))
	if errors.Is(err, store.ErrPendingExists) {
		id, err = s.registry.PendingPackage(ctx, owner, image, userID, now)
	}
	return id, err
}

func importOwner(repo *model.Repository) store.PathOwner {
	return store.PathOwner{UserID: repo.OwnerID, OrgID: repo.OrgID, Name: repo.OwnerName}
}

type repoLimitError struct{ limit int64 }

func (e *repoLimitError) Error() string {
	return "the packages of the repository would hold more than " + FormatBytes(e.limit)
}

// importRoom checks the owner's package quota for the layers that no package of the owner has yet, and most, unless it is
// 0, for those that no package of the repository has and for the image's manifests.
func (s *RegistryService) importRoom(ctx context.Context, repo *model.Repository, packageID int64, layers map[string]int64, manifests, most int64) error {
	digests, sizes := make([]string, 0, len(layers)), make([]int64, 0, len(layers))
	for d, size := range layers {
		if size < 0 || size > s.cfg.MaxBlobBytes {
			return errLayerTooBig
		}
		digests, sizes = append(digests, d), append(sizes, size)
	}
	adding, here, err := s.registry.MissingBytes(ctx, importOwner(repo), repo.ID, packageID, digests, sizes)
	if err != nil {
		return err
	}
	if err := s.repoRoom(ctx, repo.ID, packageID, here+manifests, most); err != nil {
		return err
	}
	return s.packages.CheckQuota(ctx, RepoQuotaOwner(repo), adding)
}

func (s *RegistryService) repoRoom(ctx context.Context, repoID, packageID, adding, most int64) error {
	if most <= 0 || adding == 0 {
		return nil
	}
	held, err := s.registry.HeldBytes(ctx, repoID, packageID)
	if err == nil && held+adding > most {
		err = &repoLimitError{most}
	}
	return err
}

// importLayer stores and links one layer. fetch writes the content to an empty file and is not called when a package of
// the same Repository already has the layer.
func (s *RegistryService) importLayer(ctx context.Context, repo *model.Repository, packageID int64, digest string, size int64, fetch func(*os.File) error) error {
	if s.backend == nil || s.spoolDir == "" {
		return ErrStorageUnconfigured
	}
	if ok, err := s.registry.ExtendPending(ctx, packageID, repo.ID, s.now().Add(importPendingTTL)); err != nil {
		return err
	} else if !ok {
		return store.ErrImportPackageGone
	}
	if linked, err := s.registry.LinkRepoBlob(ctx, packageID, repo.ID, digest, size); err != nil || linked {
		return err
	}
	if err := s.importRoom(ctx, repo, packageID, map[string]int64{digest: size}, 0, 0); err != nil {
		return err
	}
	id, err := newUUID()
	if err != nil {
		return err
	}
	path := filepath.Join(s.spoolDir, "import-"+id)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("create spool file: %w", err)
	}
	defer func() { _ = os.Remove(path) }()
	err = fetch(f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	sum, got, err := hashFile(path)
	if err != nil {
		return err
	}
	if got != size || "sha256:"+sum != digest {
		return errLayerMismatch
	}
	return s.storeBlob(ctx, packageID, digest, path, size)
}
