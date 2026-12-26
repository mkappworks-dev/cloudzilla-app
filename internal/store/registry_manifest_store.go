package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type ManifestRecord struct {
	Digest       string
	MediaType    string
	Content      []byte
	Subject      string
	ArtifactType string
	Platforms    string
	Blobs        []string
	Children     []string
}

type StoredManifest struct {
	ID        int64
	Digest    string
	MediaType string
	Content   []byte
	Platforms string
}

func inClause(start int, n int) string {
	ph := make([]string, n)
	for i := range ph {
		ph[i] = "$" + strconv.Itoa(start+i)
	}
	return strings.Join(ph, ",")
}

func digestArgs(first []any, digests []string) []any {
	args := first
	for _, d := range digests {
		args = append(args, d)
	}
	return args
}

func (s *RegistryStore) LinkedBlobs(ctx context.Context, packageID int64, digests []string) (map[string]bool, error) {
	return s.digestSet(ctx, `SELECT digest FROM package_blobs WHERE package_id = $1 AND digest IN (`, packageID, digests)
}

func (s *RegistryStore) ManifestDigests(ctx context.Context, packageID int64, digests []string) (map[string]bool, error) {
	return s.digestSet(ctx, `SELECT digest FROM package_manifests WHERE package_id = $1 AND digest IN (`, packageID, digests)
}

func (s *RegistryStore) digestSet(ctx context.Context, prefix string, packageID int64, digests []string) (map[string]bool, error) {
	found := map[string]bool{}
	if len(digests) == 0 {
		return found, nil
	}
	rows, err := s.db.QueryContext(ctx, prefix+inClause(2, len(digests))+`)`, digestArgs([]any{packageID}, digests)...)
	if err != nil {
		return nil, fmt.Errorf("package digests: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, fmt.Errorf("scan digest: %w", err)
		}
		found[d] = true
	}
	return found, rows.Err()
}

func (s *RegistryStore) PutManifest(ctx context.Context, packageID int64, m ManifestRecord, tag string, pusherID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin put manifest: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	id, err := insertManifest(ctx, tx, packageID, m, nil)
	if err != nil {
		return err
	}
	if tag != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO package_tags (package_id, name, manifest_id, pusher_id) VALUES ($1, $2, $3, $4)
			ON CONFLICT (package_id, name) DO UPDATE SET
			  pull_count = CASE WHEN package_tags.manifest_id = EXCLUDED.manifest_id THEN package_tags.pull_count ELSE 0 END,
			  manifest_id = EXCLUDED.manifest_id, pusher_id = EXCLUDED.pusher_id, updated_at = NOW()`,
			packageID, tag, id, pusherID); err != nil {
			return fmt.Errorf("upsert tag: %w", err)
		}
	}
	return tx.Commit()
}

func insertManifest(ctx context.Context, tx *sql.Tx, packageID int64, m ManifestRecord, created *time.Time) (int64, error) {
	var id int64
	var inserted bool
	err := tx.QueryRowContext(ctx, `INSERT INTO package_manifests (package_id, digest, media_type, size, content, subject_digest, artifact_type, platforms, created_at)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), NULLIF($7, ''), $8, COALESCE($9, NOW()))
		ON CONFLICT (package_id, digest) DO UPDATE SET digest = EXCLUDED.digest
		RETURNING id, (xmax = 0)`, packageID, m.Digest, m.MediaType, len(m.Content), m.Content, m.Subject, m.ArtifactType, m.Platforms, created).Scan(&id, &inserted)
	if err != nil {
		return 0, fmt.Errorf("insert manifest: %w", err)
	}
	if !inserted {
		return id, nil
	}
	for _, d := range m.Blobs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO package_manifest_blobs (manifest_id, digest) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, d); err != nil {
			return 0, fmt.Errorf("insert manifest blob: %w", err)
		}
	}
	for _, d := range m.Children {
		if _, err := tx.ExecContext(ctx, `INSERT INTO package_manifest_children (manifest_id, child_digest) VALUES ($1, $2) ON CONFLICT DO NOTHING`, id, d); err != nil {
			return 0, fmt.Errorf("insert manifest child: %w", err)
		}
	}
	return id, nil
}

func (s *RegistryStore) ManifestByDigest(ctx context.Context, packageID int64, digest string) (*StoredManifest, error) {
	var m StoredManifest
	err := s.db.QueryRowContext(ctx, `SELECT id, digest, media_type, content, platforms FROM package_manifests WHERE package_id = $1 AND digest = $2`,
		packageID, digest).Scan(&m.ID, &m.Digest, &m.MediaType, &m.Content, &m.Platforms)
	if err != nil {
		return nil, fmt.Errorf("manifest by digest: %w", err)
	}
	return &m, nil
}

func (s *RegistryStore) ManifestByTag(ctx context.Context, packageID int64, tag string) (*StoredManifest, error) {
	var m StoredManifest
	err := s.db.QueryRowContext(ctx, `SELECT m.id, m.digest, m.media_type, m.content, m.platforms FROM package_tags t
		JOIN package_manifests m ON m.id = t.manifest_id WHERE t.package_id = $1 AND t.name = $2`,
		packageID, tag).Scan(&m.ID, &m.Digest, &m.MediaType, &m.Content, &m.Platforms)
	if err != nil {
		return nil, fmt.Errorf("manifest by tag: %w", err)
	}
	return &m, nil
}

func (s *RegistryStore) IsManifestChild(ctx context.Context, packageID int64, digest string) (bool, error) {
	var held bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM package_manifest_children c
		JOIN package_manifests m ON m.id = c.manifest_id WHERE m.package_id = $1 AND c.child_digest = $2)`, packageID, digest).Scan(&held)
	if err != nil {
		return false, fmt.Errorf("manifest child check: %w", err)
	}
	return held, nil
}

func (s *RegistryStore) DeleteManifest(ctx context.Context, packageID int64, digest string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM package_manifests WHERE package_id = $1 AND digest = $2`, packageID, digest)
	if err != nil {
		return false, fmt.Errorf("delete manifest: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *RegistryStore) DeleteBuild(ctx context.Context, packageID int64, digest string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM package_manifests m
		WHERE m.package_id = $1 AND (m.digest = $2 OR (
		  EXISTS (SELECT 1 FROM package_manifest_children c JOIN package_manifests root ON root.id = c.manifest_id
		          WHERE root.package_id = $1 AND root.digest = $2 AND c.child_digest = m.digest)
		  AND NOT EXISTS (SELECT 1 FROM package_manifest_children c JOIN package_manifests other ON other.id = c.manifest_id
		                  WHERE other.package_id = $1 AND other.digest <> $2 AND c.child_digest = m.digest)
		  AND NOT EXISTS (SELECT 1 FROM package_tags t WHERE t.manifest_id = m.id)))`, packageID, digest)
	if err != nil {
		return false, fmt.Errorf("delete build: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *RegistryStore) DeleteTag(ctx context.Context, packageID int64, name string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM package_tags WHERE package_id = $1 AND name = $2`, packageID, name)
	if err != nil {
		return false, fmt.Errorf("delete tag: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *RegistryStore) BlobReferenced(ctx context.Context, packageID int64, digest string) (bool, error) {
	var held bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM package_manifest_blobs b
		JOIN package_manifests m ON m.id = b.manifest_id WHERE m.package_id = $1 AND b.digest = $2)`, packageID, digest).Scan(&held)
	if err != nil {
		return false, fmt.Errorf("blob reference check: %w", err)
	}
	return held, nil
}

func (s *RegistryStore) UnlinkBlob(ctx context.Context, packageID int64, digest string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM package_blobs WHERE package_id = $1 AND digest = $2`, packageID, digest)
	if err != nil {
		return false, fmt.Errorf("unlink blob: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *RegistryStore) TagNames(ctx context.Context, packageID int64, last string, limit int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM package_tags
		WHERE package_id = $1 AND ($2 = '' OR name COLLATE "C" > $2 COLLATE "C")
		ORDER BY name COLLATE "C" LIMIT CASE WHEN $3 < 0 THEN NULL ELSE $3 END`, packageID, last, limit)
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	defer func() { _ = rows.Close() }()
	names := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("scan tag: %w", err)
		}
		names = append(names, n)
	}
	return names, rows.Err()
}

var ErrImageNameTaken = errors.New("image name taken")

func (s *RegistryStore) LinkPackage(ctx context.Context, packageID, repoID int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE packages SET repo_id = $2, pending_expires_at = NULL, updated_at = NOW()
		WHERE id = $1 AND repo_id IS NULL`, packageID, repoID)
	if isUniqueViolation(err) {
		return ErrImageNameTaken
	}
	if err != nil {
		return fmt.Errorf("link package: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

type Referrer struct {
	Digest       string
	MediaType    string
	Size         int64
	ArtifactType string
	Annotations  map[string]string
}

func (s *RegistryStore) Referrers(ctx context.Context, packageID int64, subject, artifactType string) ([]Referrer, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT digest, media_type, size, COALESCE(artifact_type, ''), content FROM package_manifests
		WHERE package_id = $1 AND subject_digest = $2 AND ($3 = '' OR artifact_type = $3)
		ORDER BY created_at, id`, packageID, subject, artifactType)
	if err != nil {
		return nil, fmt.Errorf("list referrers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Referrer{}
	for rows.Next() {
		var r Referrer
		var content []byte
		if err := rows.Scan(&r.Digest, &r.MediaType, &r.Size, &r.ArtifactType, &content); err != nil {
			return nil, fmt.Errorf("scan referrer: %w", err)
		}
		var doc struct {
			Annotations map[string]string `json:"annotations"`
		}
		// Content was validated as JSON when it was pushed.
		_ = json.Unmarshal(content, &doc)
		r.Annotations = doc.Annotations
		out = append(out, r)
	}
	return out, rows.Err()
}
