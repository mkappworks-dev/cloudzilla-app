package store

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
)

// SymbolStore answers by file content only. Which commit holds a content, and who may see it, is the caller's to check.
type SymbolStore struct{ db *sql.DB }

func NewSymbolStore(db *sql.DB) *SymbolStore { return &SymbolStore{db: db} }

// SymbolBlob is a file's content read as one language: a header can be both C and C++.
type SymbolBlob struct {
	Blob     [20]byte
	Language string
}

type SymbolFile struct {
	SymbolBlob
	Skipped bool
	symbols.Packed
}

func blobColumns(blobs []SymbolBlob) (hashes [][]byte, languages []string) {
	hashes, languages = make([][]byte, len(blobs)), make([]string, len(blobs))
	for i := range blobs {
		hashes[i], languages[i] = blobs[i].Blob[:], blobs[i].Language
	}
	return hashes, languages
}

func (s *SymbolStore) Missing(ctx context.Context, repoID int64, blobs []SymbolBlob) (map[SymbolBlob]bool, error) {
	if len(blobs) == 0 {
		return nil, nil
	}
	hashes, languages := blobColumns(blobs)
	rows, err := s.db.QueryContext(ctx,
		`SELECT want.blob, want.language FROM unnest($2::bytea[], $3::text[]) AS want(blob, language)
		 WHERE NOT EXISTS (SELECT 1 FROM symbol_files f
		     WHERE f.repo_id = $1 AND f.blob = want.blob AND f.language = want.language AND f.version = $4)`,
		repoID, hashes, languages, symbols.Version)
	if err != nil {
		return nil, fmt.Errorf("missing symbol files: %w", err)
	}
	found, err := scanSymbolBlobs(rows)
	if err != nil {
		return nil, fmt.Errorf("missing symbol files: %w", err)
	}
	missing := make(map[SymbolBlob]bool, len(found))
	for _, b := range found {
		missing[b] = true
	}
	return missing, nil
}

func scanSymbolBlobs(rows *sql.Rows) ([]SymbolBlob, error) {
	defer rows.Close()
	var out []SymbolBlob
	for rows.Next() {
		var b SymbolBlob
		var hash []byte
		if err := rows.Scan(&hash, &b.Language); err != nil {
			return nil, err
		}
		copy(b.Blob[:], hash)
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *SymbolStore) Put(ctx context.Context, repoID int64, files []SymbolFile) error {
	if len(files) == 0 {
		return nil
	}
	// Two requests that store the same files would otherwise lock them in different orders and deadlock.
	slices.SortFunc(files, func(a, b SymbolFile) int {
		return cmp.Or(bytes.Compare(a.Blob[:], b.Blob[:]), strings.Compare(a.Language, b.Language))
	})
	const columns = 6
	args := []any{repoID, symbols.Version}
	values := make([]string, 0, len(files))
	for i := range files {
		f := &files[i]
		n := 3 + i*columns
		values = append(values, fmt.Sprintf("($1, $2, $%d, $%d, $%d, $%d, $%d, $%d)", n, n+1, n+2, n+3, n+4, n+5))
		args = append(args, f.Blob[:], f.Language, f.Skipped, notNil(f.Defines), notNil(f.Uses), append([]byte{}, f.Data...))
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO symbol_files (repo_id, version, blob, language, skipped, defines, uses, data) VALUES `+strings.Join(values, ", ")+`
		 ON CONFLICT (repo_id, blob, language) DO UPDATE SET version = EXCLUDED.version, used_on = CURRENT_DATE,
		     skipped = EXCLUDED.skipped, defines = EXCLUDED.defines, uses = EXCLUDED.uses, data = EXCLUDED.data
		 WHERE symbol_files.version <> EXCLUDED.version`, args...)
	if err != nil {
		return fmt.Errorf("put symbol files: %w", err)
	}
	return nil
}

// Touch keeps rows from DeleteUnused. It leaves alone those touched in the last fresh days.
// It never waits for a row, or it could deadlock with the deletion of the repository.
func (s *SymbolStore) Touch(ctx context.Context, repoID int64, blobs []SymbolBlob, fresh int) error {
	hashes, languages := blobColumns(blobs)
	_, err := s.db.ExecContext(ctx,
		`WITH stale AS (
		     SELECT f.blob, f.language FROM symbol_files f
		     JOIN unnest($2::bytea[], $3::text[]) AS want(blob, language) ON f.blob = want.blob AND f.language = want.language
		     WHERE f.repo_id = $1 AND f.used_on < CURRENT_DATE - $4::int
		     FOR NO KEY UPDATE OF f SKIP LOCKED)
		 UPDATE symbol_files f SET used_on = CURRENT_DATE FROM stale
		 WHERE f.repo_id = $1 AND f.blob = stale.blob AND f.language = stale.language`,
		repoID, hashes, languages, fresh)
	if err != nil {
		return fmt.Errorf("touch symbol files: %w", err)
	}
	return nil
}

func (s *SymbolStore) Defining(ctx context.Context, repoID int64, keys []int64) ([]SymbolBlob, error) {
	return s.holding(ctx, "defines", repoID, keys)
}

func (s *SymbolStore) Using(ctx context.Context, repoID int64, keys []int64) ([]SymbolBlob, error) {
	return s.holding(ctx, "uses", repoID, keys)
}

func (s *SymbolStore) holding(ctx context.Context, column string, repoID int64, keys []int64) ([]SymbolBlob, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT blob, language FROM symbol_files WHERE repo_id = $1 AND version = $2 AND `+column+` && $3::bigint[]`,
		repoID, symbols.Version, keys)
	if err != nil {
		return nil, fmt.Errorf("symbol files by name: %w", err)
	}
	out, err := scanSymbolBlobs(rows)
	if err != nil {
		return nil, fmt.Errorf("symbol files by name: %w", err)
	}
	return out, nil
}

func (s *SymbolStore) Data(ctx context.Context, repoID int64, blobs []SymbolBlob) (map[SymbolBlob]symbols.Packed, error) {
	if len(blobs) == 0 {
		return nil, nil
	}
	hashes, languages := blobColumns(blobs)
	rows, err := s.db.QueryContext(ctx,
		`SELECT f.blob, f.language, f.data FROM symbol_files f
		 JOIN unnest($2::bytea[], $3::text[]) AS want(blob, language) ON f.blob = want.blob AND f.language = want.language
		 WHERE f.repo_id = $1 AND f.version = $4`, repoID, hashes, languages, symbols.Version)
	if err != nil {
		return nil, fmt.Errorf("symbol data: %w", err)
	}
	defer rows.Close()
	out := make(map[SymbolBlob]symbols.Packed, len(blobs))
	for rows.Next() {
		var b SymbolBlob
		var hash, data []byte
		if err := rows.Scan(&hash, &b.Language, &data); err != nil {
			return nil, fmt.Errorf("symbol data: %w", err)
		}
		copy(b.Blob[:], hash)
		out[b] = symbols.Packed{Data: data}
	}
	return out, rows.Err()
}

// DeleteUnused removes up to limit rows and returns how many it removed.
func (s *SymbolStore) DeleteUnused(ctx context.Context, keepDays, limit int) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM symbol_files WHERE (repo_id, blob, language) IN (
		     SELECT repo_id, blob, language FROM symbol_files WHERE used_on < CURRENT_DATE - $1::int LIMIT $2
		     FOR UPDATE SKIP LOCKED) AND used_on < CURRENT_DATE - $1::int`, keepDays, limit)
	if err != nil {
		return 0, fmt.Errorf("delete unused symbol files: %w", err)
	}
	return res.RowsAffected()
}

// DeleteTurnedOff removes up to limit rows of repositories that turned code navigation off: of one, or of all for 0.
func (s *SymbolStore) DeleteTurnedOff(ctx context.Context, repoID int64, limit int) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM symbol_files WHERE (repo_id, blob, language) IN (
		     SELECT f.repo_id, f.blob, f.language FROM symbol_files f JOIN repositories r ON r.id = f.repo_id
		     WHERE NOT r.allow_code_navigation AND ($1 = 0 OR r.id = $1) LIMIT $2 FOR UPDATE OF f SKIP LOCKED)`, repoID, limit)
	if err != nil {
		return 0, fmt.Errorf("delete turned off symbol files: %w", err)
	}
	return res.RowsAffected()
}
