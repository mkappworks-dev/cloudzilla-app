package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// CodeSearchStore provides database operations for code search indexing and queries.
type CodeSearchStore struct{ db *sql.DB }

// NewCodeSearchStore creates a CodeSearchStore backed by the given database.
func NewCodeSearchStore(db *sql.DB) *CodeSearchStore { return &CodeSearchStore{db: db} }

// Index upserts a file's content into the search index.
func (s *CodeSearchStore) Index(ctx context.Context, repoID int64, ref, filePath, content string) error {
	const q = `
INSERT INTO code_search_index (repo_id, ref, file_path, content)
VALUES ($1, $2, $3, $4)
ON CONFLICT (repo_id, file_path) DO UPDATE
    SET content = $4, ref = $2, indexed_at = NOW()`
	_, err := s.db.ExecContext(ctx, q, repoID, ref, filePath, content)
	if err != nil {
		return fmt.Errorf("code search index upsert: %w", err)
	}
	return nil
}

// Search performs full-text search across the code index of the repos viewer can read.
// query is required; viewer, repoID and lang are optional.
// lang is matched as a file extension suffix (e.g. ".go", ".py").
// Returns results, total hit count, and any error.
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
		// Escape LIKE special characters so user input is treated as a literal suffix.
		safeLang := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(lang)
		filters = append(filters, fmt.Sprintf(`csi.file_path LIKE $%d ESCAPE '\'`, argIdx))
		args = append(args, "%"+safeLang)
		argIdx++
	}

	where := strings.Join(filters, " AND ")

	// Count total matches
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

	// The outer query counts the newlines before the snippet in the content, for the first line's number. It runs on the
	// page of rows only, so the content of a hit is read for those rows and not for every match.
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

// DeleteByRepo removes all indexed files for a given repo (used when a repo is deleted).
func (s *CodeSearchStore) DeleteByRepo(ctx context.Context, repoID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM code_search_index WHERE repo_id = $1`, repoID)
	return err
}
