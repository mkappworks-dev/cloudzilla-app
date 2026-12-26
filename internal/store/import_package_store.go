package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var (
	ErrImportPackageGone = errors.New("the package is no longer linked to the repository")
	ErrImportTagTaken    = errors.New("the tag names another image here")
)

// MissingLayersError names layers whose link the sweep took since they were stored.
type MissingLayersError struct{ Digests []string }

func (e *MissingLayersError) Error() string {
	return "layers no longer linked: " + strings.Join(e.Digests, ", ")
}

type ImportedImage struct {
	PackageID int64
	// SourceKey is the image's name at the source.
	SourceKey string
	Tag       string
	Created   time.Time
	// Children come before the manifests that name them; the last one is what Tag names.
	Manifests []ManifestRecord
}

func (s *ImportItemStore) AddImage(ctx context.Context, repoID int64, it model.ImportItem, img ImportedImage) error {
	return s.add(ctx, repoID, it, func(tx *sql.Tx) (int64, error) {
		if err := linkImportedPackage(ctx, tx, repoID, img); err != nil {
			return 0, err
		}
		if err := renewLinks(ctx, tx, img); err != nil {
			return 0, err
		}
		var manifestID int64
		for _, m := range img.Manifests {
			var err error
			if manifestID, err = insertManifest(ctx, tx, img.PackageID, m, &img.Created); err != nil {
				return 0, err
			}
		}
		id, err := scanID(tx.QueryRowContext(ctx, `INSERT INTO package_tags (package_id, name, manifest_id, created_at, updated_at) VALUES ($1, $2, $3, $4, $4)
			ON CONFLICT (package_id, name) DO UPDATE SET name = EXCLUDED.name WHERE package_tags.manifest_id = EXCLUDED.manifest_id RETURNING id`,
			img.PackageID, img.Tag, manifestID, img.Created))
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrImportTagTaken
		}
		if err != nil {
			return 0, fmt.Errorf("insert tag: %w", err)
		}
		return id, nil
	})
}

func linkImportedPackage(ctx context.Context, tx *sql.Tx, repoID int64, img ImportedImage) error {
	var linked sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT repo_id FROM packages WHERE id = $1 FOR UPDATE`, img.PackageID).Scan(&linked)
	if errors.Is(err, sql.ErrNoRows) || err == nil && linked.Valid && linked.Int64 != repoID {
		return ErrImportPackageGone
	}
	if err != nil {
		return fmt.Errorf("lock package: %w", err)
	}
	if linked.Valid {
		_, err = tx.ExecContext(ctx, `UPDATE packages SET created_at = LEAST(created_at, $2), updated_at = GREATEST(updated_at, $2) WHERE id = $1`,
			img.PackageID, img.Created)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE packages SET repo_id = $2, pending_expires_at = NULL, creator_id = NULL, created_at = $3, updated_at = $3 WHERE id = $1`,
			img.PackageID, repoID, img.Created)
	}
	if isUniqueViolation(err) {
		return ErrImageNameTaken
	}
	if err != nil {
		return fmt.Errorf("link package: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO import_items (repo_id, kind, source_key, local_id, state) VALUES ($1, $2, $3, $4, 'done')
		ON CONFLICT (repo_id, kind, source_key) DO UPDATE SET local_id = EXCLUDED.local_id, state = 'done'`,
		repoID, model.ImportPackageLink, img.SourceKey, img.PackageID)
	if err != nil {
		return fmt.Errorf("map package: %w", err)
	}
	return nil
}

// Renewing locks the rows, so the sweep can't take a link between this check and the manifests that name it.
func renewLinks(ctx context.Context, tx *sql.Tx, img ImportedImage) error {
	named := map[string]bool{}
	for _, m := range img.Manifests {
		for _, d := range m.Blobs {
			named[d] = true
		}
	}
	digests := make([]string, 0, len(named))
	for d := range named {
		digests = append(digests, d)
	}
	slices.Sort(digests)
	rows, err := tx.QueryContext(ctx, `UPDATE package_blobs SET created_at = NOW() WHERE package_id = $1 AND digest = ANY($2) RETURNING digest`,
		img.PackageID, digests)
	if err != nil {
		return fmt.Errorf("renew layer links: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return fmt.Errorf("renew layer links: %w", err)
		}
		delete(named, d)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("renew layer links: %w", err)
	}
	if len(named) == 0 {
		return nil
	}
	return &MissingLayersError{Digests: slices.DeleteFunc(digests, func(d string) bool { return !named[d] })}
}

// ImportedPackage answers 0 when nothing of the image arrived yet.
func (s *ImportItemStore) ImportedPackage(ctx context.Context, repoID int64, sourceKey string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT local_id FROM import_items WHERE repo_id = $1 AND kind = $2 AND source_key = $3`,
		repoID, model.ImportPackageLink, sourceKey).Scan(&id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("imported package: %w", err)
	}
	return id, nil
}

func (s *ImportItemStore) HasProblem(ctx context.Context, repoID int64, kind model.ImportKind, key string) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM import_items WHERE repo_id = $1 AND kind = $2 AND source_key = $3 AND state = 'problem')`,
		repoID, kind, key).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("import problem: %w", err)
	}
	return found, nil
}

// ExtendPending never shortens the expiry. It answers false when the package is neither pending nor linked to the repository.
func (s *RegistryStore) ExtendPending(ctx context.Context, packageID, repoID int64, until time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE packages SET pending_expires_at = CASE WHEN repo_id IS NULL THEN GREATEST(pending_expires_at, $3) END
		WHERE id = $1 AND (repo_id IS NULL OR repo_id = $2)`, packageID, repoID, until)
	if err != nil {
		return false, fmt.Errorf("extend pending package: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// LinkRepoBlob links a layer that this package or another one of the same repository holds, and only that: a digest found
// elsewhere on the Instance must not be enough to get someone's layer.
func (s *RegistryStore) LinkRepoBlob(ctx context.Context, packageID, repoID int64, digest string, size int64) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin link layer: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var held string
	err = tx.QueryRowContext(ctx, `SELECT b.digest FROM registry_blobs b WHERE b.digest = $1 AND b.size = $2 AND EXISTS (
		SELECT 1 FROM package_blobs pb JOIN packages p ON p.id = pb.package_id WHERE pb.digest = b.digest AND (p.id = $3 OR p.repo_id = $4))
		FOR SHARE OF b`, digest, size, packageID, repoID).Scan(&held)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lock layer: %w", err)
	}
	if err := linkBlob(ctx, tx, packageID, digest); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// DropPending keeps a package that a docker push of the same person is using.
func (s *RegistryStore) DropPending(ctx context.Context, packageID int64) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM packages p WHERE id = $1 AND repo_id IS NULL
		AND NOT EXISTS (SELECT 1 FROM package_upload_sessions u WHERE u.package_id = p.id)`, packageID); err != nil {
		return fmt.Errorf("drop pending package: %w", err)
	}
	return nil
}

// HeldBytes is what the packages of a repository hold, and one that is still pending, each layer once.
func (s *RegistryStore) HeldBytes(ctx context.Context, repoID, packageID int64) (int64, error) {
	var held int64
	err := s.db.QueryRowContext(ctx, `
		SELECT ((SELECT COALESCE(SUM(b.size), 0) FROM registry_blobs b WHERE b.digest IN
		          (SELECT pb.digest FROM package_blobs pb JOIN packages p ON p.id = pb.package_id WHERE p.repo_id = $1 OR p.id = $2))
		      + (SELECT COALESCE(SUM(m.size), 0) FROM package_manifests m JOIN packages p ON p.id = m.package_id WHERE p.repo_id = $1 OR p.id = $2)
		      + (SELECT COALESCE(SUM(f.size), 0) FROM package_files f
		          JOIN package_versions v ON v.id = f.version_id JOIN packages p ON p.id = v.package_id WHERE p.repo_id = $1))::bigint`,
		repoID, packageID).Scan(&held)
	if err != nil {
		return 0, fmt.Errorf("package bytes of a repository: %w", err)
	}
	return held, nil
}

// MissingBytes sums the layers that the owner's packages, and those of the repository, don't hold yet. digests are unique.
func (s *RegistryStore) MissingBytes(ctx context.Context, owner PathOwner, repoID, packageID int64, digests []string, sizes []int64) (forOwner, forRepo int64, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(l.size) FILTER (WHERE NOT EXISTS (SELECT 1 FROM package_blobs pb JOIN packages p ON p.id = pb.package_id
		         WHERE pb.digest = l.digest AND `+ownerClause+`)), 0)::bigint,
		       COALESCE(SUM(l.size) FILTER (WHERE NOT EXISTS (SELECT 1 FROM package_blobs pb JOIN packages p ON p.id = pb.package_id
		         WHERE pb.digest = l.digest AND (p.repo_id = $3 OR p.id = $4))), 0)::bigint
		FROM unnest($5::text[], $6::bigint[]) AS l(digest, size)`,
		owner.UserID, owner.OrgID, repoID, packageID, digests, sizes).Scan(&forOwner, &forRepo)
	if err != nil {
		return 0, 0, fmt.Errorf("missing layers: %w", err)
	}
	return forOwner, forRepo, nil
}
