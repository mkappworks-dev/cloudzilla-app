package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type CodeSearchStore struct{ db *sql.DB }

func NewCodeSearchStore(db *sql.DB) *CodeSearchStore { return &CodeSearchStore{db: db} }

// ErrNotIndexable is for content that PostgreSQL can't store or search, such as text that isn't UTF-8.
var ErrNotIndexable = errors.New("the file can't be indexed")

// Index writes nothing unless ref is the default branch, which may have changed since the caller read it.
func (s *CodeSearchStore) Index(ctx context.Context, repoID int64, ref, filePath, content string) error {
	const q = `
INSERT INTO code_search_index (repo_id, ref, file_path, content)
SELECT id, $2::text, $3, $4 FROM repositories WHERE id = $1 AND default_branch = $2::text
ON CONFLICT (repo_id, file_path) DO UPDATE
    SET content = $4, ref = $2, indexed_at = NOW()`
	_, err := s.db.ExecContext(ctx, q, repoID, ref, filePath, content)
	var pgErr *pgconn.PgError
	// Class 22 is invalid data, and class 54 a limit such as the size of a search vector.
	if errors.As(err, &pgErr) && (strings.HasPrefix(pgErr.Code, "22") || strings.HasPrefix(pgErr.Code, "54")) {
		return fmt.Errorf("%w: %s", ErrNotIndexable, pgErr.Message)
	}
	if err != nil {
		return fmt.Errorf("code search index upsert: %w", err)
	}
	return nil
}

// DefaultBranch also returns the database's time, which a run compares the rows it wrote with.
func (s *CodeSearchStore) DefaultBranch(ctx context.Context, repoID int64) (name string, private bool, now time.Time, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT default_branch, EXISTS (SELECT 1 FROM private_branches b WHERE b.repo_id = r.id AND b.name = r.default_branch AND b.deleted_at IS NULL), NOW()
		 FROM repositories r WHERE id = $1`, repoID).Scan(&name, &private, &now)
	if err != nil {
		return "", false, now, fmt.Errorf("code search default branch: %w", err)
	}
	return name, private, now, nil
}

func (s *CodeSearchStore) Paths(ctx context.Context, repoID int64, after string, limit int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT file_path FROM code_search_index WHERE repo_id = $1 AND file_path > $2 ORDER BY file_path LIMIT $3`, repoID, after, limit)
	if err != nil {
		return nil, fmt.Errorf("code search paths: %w", err)
	}
	return scanNames(rows)
}

func (s *CodeSearchStore) DeletePaths(ctx context.Context, repoID int64, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	return s.remove(ctx, `repo_id = $1 AND file_path = ANY($2)`, repoID, paths)
}

func (s *CodeSearchStore) DeleteOtherRefs(ctx context.Context, repoID int64, ref string) error {
	return s.remove(ctx, `repo_id = $1 AND ref <> $2`, repoID, ref)
}

func (s *CodeSearchStore) DeleteOlder(ctx context.Context, repoID int64, than time.Time) error {
	return s.remove(ctx, `repo_id = $1 AND indexed_at < $2`, repoID, than)
}

func (s *CodeSearchStore) remove(ctx context.Context, where string, args ...any) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM code_search_index WHERE `+where, args...); err != nil {
		return fmt.Errorf("code search delete: %w", err)
	}
	return nil
}

// lang is matched as a file extension suffix (e.g. ".go").
func (s *CodeSearchStore) Search(ctx context.Context, query string, viewer, repoID *int64, lang string, page, pageSize int) ([]model.CodeSearchResult, int, error) {
	args := []interface{}{query, viewerID(viewer)}
	argIdx := 3

	filters := []string{"csi.tsv @@ plainto_tsquery('simple', $1)", readableBy("r", "$2"), "r.deleted_at IS NULL"}
	if repoID != nil {
		filters = append(filters, fmt.Sprintf("csi.repo_id = $%d", argIdx))
		args = append(args, *repoID)
		argIdx++
	}
	if lang != "" {
		safeLang := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(lang)
		filters = append(filters, fmt.Sprintf(`csi.file_path LIKE $%d ESCAPE '\'`, argIdx))
		args = append(args, "%"+safeLang)
		argIdx++
	}

	where := strings.Join(filters, " AND ")

	countQ := fmt.Sprintf(`
SELECT COUNT(*)
FROM code_search_index csi
JOIN repositories r ON r.id = csi.repo_id
WHERE %s`, where)

	var total int
	if err := s.db.QueryRowContext(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("code search count: %w", err)
	}

	offset := (page - 1) * pageSize
	searchArgs := append(args, pageSize, offset)

	// The newline count runs on the page of rows only, so the content is read for those and not for every match.
	selectQ := fmt.Sprintf(`
SELECT q.repo_id, q.repo_name, q.owner_name, q.file_path, q.snippet, q.rank,
       CASE WHEN p.pos = 0 THEN 0 ELSE length(p.before) - length(replace(p.before, E'\n', '')) + 1 END AS line
FROM (
    SELECT csi.repo_id,
           r.name        AS repo_name,
           r.owner_name  AS owner_name,
           csi.file_path,
           csi.content,
           ts_headline('simple', csi.content, plainto_tsquery('simple', $1),
                       'MaxWords=15, MinWords=5, StartSel=%[1]s, StopSel=%[2]s') AS snippet,
           ts_rank(csi.tsv, plainto_tsquery('simple', $1))                 AS rank
    FROM code_search_index csi
    JOIN repositories r ON r.id = csi.repo_id
    WHERE %[3]s
    ORDER BY rank DESC
    LIMIT $%[4]d OFFSET $%[5]d
) q
CROSS JOIN LATERAL (
    SELECT pos, left(q.content, GREATEST(pos, 1) - 1) AS before
    FROM (SELECT strpos(q.content, replace(replace(q.snippet, '%[1]s', ''), '%[2]s', '')) AS pos) s
) p
ORDER BY q.rank DESC`, model.SnippetMarkStart, model.SnippetMarkEnd, where, argIdx, argIdx+1)

	rows, err := s.db.QueryContext(ctx, selectQ, searchArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("code search query: %w", err)
	}
	defer rows.Close()

	var results []model.CodeSearchResult
	for rows.Next() {
		var res model.CodeSearchResult
		if err := rows.Scan(&res.RepoID, &res.RepoName, &res.OwnerName, &res.FilePath, &res.Snippet, &res.Rank, &res.Line); err != nil {
			return nil, 0, err
		}
		results = append(results, res)
	}
	return results, total, rows.Err()
}

func (s *CodeSearchStore) DeleteByRepo(ctx context.Context, repoID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM code_search_index WHERE repo_id = $1`, repoID)
	return err
}
