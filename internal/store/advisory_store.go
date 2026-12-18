package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// AdvisoryStore holds the OSV advisories loaded by `cz-admin advisories sync`.
type AdvisoryStore struct{ db *sql.DB }

// NewAdvisoryStore creates an AdvisoryStore backed by the given database.
func NewAdvisoryStore(db *sql.DB) *AdvisoryStore { return &AdvisoryStore{db: db} }

const advisoryChunk = 1000

// ReplaceEcosystem replaces one package manager's advisories in one transaction and records the sync in
// advisory_feeds. Each document's Affected must hold only entries of mgr, and OSV ids must be unique.
func (s *AdvisoryStore) ReplaceEcosystem(ctx context.Context, mgr string, docs []model.AdvisoryDocument, source string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("advisory replace begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM advisory_affected WHERE package_mgr = $1`, mgr); err != nil {
		return fmt.Errorf("advisory replace delete: %w", err)
	}
	for start := 0; start < len(docs); start += advisoryChunk {
		chunk := docs[start:min(start+advisoryChunk, len(docs))]
		ids, err := upsertAdvisories(ctx, tx, chunk)
		if err != nil {
			return err
		}
		if err := insertAffected(ctx, tx, mgr, chunk, ids); err != nil {
			return err
		}
	}
	// An advisory left with no affected rows was dropped from this ecosystem's feed; shared ones keep their other rows.
	if _, err := tx.ExecContext(ctx, `
DELETE FROM advisories a WHERE NOT EXISTS (SELECT 1 FROM advisory_affected af WHERE af.advisory_id = a.id)`); err != nil {
		return fmt.Errorf("advisory replace prune: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO advisory_feeds (package_mgr, synced_at, advisory_count, source) VALUES ($1, NOW(), $2, $3)
ON CONFLICT (package_mgr) DO UPDATE SET synced_at = NOW(), advisory_count = EXCLUDED.advisory_count, source = EXCLUDED.source`,
		mgr, len(docs), source); err != nil {
		return fmt.Errorf("advisory replace feed: %w", err)
	}
	return tx.Commit()
}

func upsertAdvisories(ctx context.Context, tx *sql.Tx, docs []model.AdvisoryDocument) (map[string]int64, error) {
	placeholders := make([]string, len(docs))
	args := make([]any, 0, len(docs)*5)
	for i, d := range docs {
		b := i * 5
		placeholders[i] = fmt.Sprintf("($%d, $%d, $%d, $%d, $%d)", b+1, b+2, b+3, b+4, b+5)
		a := d.Advisory
		args = append(args, a.OSVID, a.Summary, a.Severity, a.PublishedAt, a.ModifiedAt)
	}
	rows, err := tx.QueryContext(ctx, `
INSERT INTO advisories (osv_id, summary, severity, published_at, modified_at) VALUES `+strings.Join(placeholders, ", ")+`
ON CONFLICT (osv_id) DO UPDATE SET summary = EXCLUDED.summary, severity = EXCLUDED.severity,
	published_at = EXCLUDED.published_at, modified_at = EXCLUDED.modified_at
RETURNING id, osv_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("advisory upsert: %w", err)
	}
	defer func() { _ = rows.Close() }()
	ids := make(map[string]int64, len(docs))
	for rows.Next() {
		var id int64
		var osvID string
		if err := rows.Scan(&id, &osvID); err != nil {
			return nil, fmt.Errorf("advisory upsert scan: %w", err)
		}
		ids[osvID] = id
	}
	return ids, rows.Err()
}

func insertAffected(ctx context.Context, tx *sql.Tx, mgr string, docs []model.AdvisoryDocument, ids map[string]int64) error {
	var rows [][]any
	for _, d := range docs {
		for _, a := range d.Affected {
			ranges, err := json.Marshal(a.Ranges)
			if err != nil {
				return fmt.Errorf("advisory ranges: %w", err)
			}
			versions := a.Versions
			if versions == nil {
				versions = []string{}
			}
			rows = append(rows, []any{ids[d.Advisory.OSVID], mgr, a.Package, string(ranges), versions})
		}
	}
	for start := 0; start < len(rows); start += advisoryChunk {
		chunk := rows[start:min(start+advisoryChunk, len(rows))]
		placeholders := make([]string, len(chunk))
		args := make([]any, 0, len(chunk)*5)
		for i, r := range chunk {
			b := i * 5
			placeholders[i] = fmt.Sprintf("($%d, $%d, $%d, $%d::jsonb, $%d::text[])", b+1, b+2, b+3, b+4, b+5)
			args = append(args, r...)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO advisory_affected (advisory_id, package_mgr, package, ranges, versions) VALUES `+
			strings.Join(placeholders, ", "), args...); err != nil {
			return fmt.Errorf("advisory affected insert: %w", err)
		}
	}
	return nil
}

// ListFeeds returns every package manager's last sync, by manager.
func (s *AdvisoryStore) ListFeeds(ctx context.Context) ([]model.AdvisoryFeed, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT package_mgr, synced_at, advisory_count, source FROM advisory_feeds ORDER BY package_mgr`)
	if err != nil {
		return nil, fmt.Errorf("list advisory feeds: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var feeds []model.AdvisoryFeed
	for rows.Next() {
		var f model.AdvisoryFeed
		if err := rows.Scan(&f.PackageMgr, &f.SyncedAt, &f.AdvisoryCount, &f.Source); err != nil {
			return nil, fmt.Errorf("scan advisory feed: %w", err)
		}
		feeds = append(feeds, f)
	}
	return feeds, rows.Err()
}

// ListAffected returns the affected entries, joined to their advisories, of every package in pairs, in one query.
func (s *AdvisoryStore) ListAffected(ctx context.Context, pairs []model.PackageRef) ([]model.AffectedAdvisory, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(pairs))
	args := make([]any, 0, len(pairs)*2)
	for i, p := range pairs {
		placeholders[i] = fmt.Sprintf("($%d, $%d)", i*2+1, i*2+2)
		args = append(args, p.PackageMgr, p.Package)
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT a.id, a.osv_id, a.summary, a.severity, a.published_at, a.modified_at,
       af.id, af.package_mgr, af.package, af.ranges, af.versions
FROM advisory_affected af
JOIN advisories a ON a.id = af.advisory_id
WHERE (af.package_mgr, af.package) IN (`+strings.Join(placeholders, ", ")+`)
ORDER BY af.package_mgr, af.package, a.osv_id, af.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("list affected advisories: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []model.AffectedAdvisory
	for rows.Next() {
		var r model.AffectedAdvisory
		var ranges []byte
		if err := rows.Scan(&r.Advisory.ID, &r.Advisory.OSVID, &r.Advisory.Summary, &r.Advisory.Severity,
			&r.Advisory.PublishedAt, &r.Advisory.ModifiedAt, &r.Affected.ID, &r.Affected.PackageMgr, &r.Affected.Package,
			&ranges, &r.Affected.Versions); err != nil {
			return nil, fmt.Errorf("scan affected advisory: %w", err)
		}
		if err := json.Unmarshal(ranges, &r.Affected.Ranges); err != nil {
			return nil, fmt.Errorf("decode advisory ranges: %w", err)
		}
		r.Affected.AdvisoryID = r.Advisory.ID
		out = append(out, r)
	}
	return out, rows.Err()
}
