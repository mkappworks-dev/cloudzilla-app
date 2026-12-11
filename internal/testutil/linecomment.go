package testutil

import (
	"database/sql"
	"testing"
)

// InsertLineComment starts a review thread at path, side and line and puts one comment in it; a non-empty
// suggestion makes the comment a suggestion. It returns the comment's id.
func InsertLineComment(t *testing.T, db *sql.DB, pullID, repoID, authorID int64, authorName, path, side string, line int, body, suggestion string) int64 {
	t.Helper()
	var threadID, id int64
	if err := db.QueryRow(
		`INSERT INTO pull_review_threads (pull_id, repo_id, path, diff_side, line, started_by_id, started_by_name)
		 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
		pullID, repoID, path, side, line, authorID, authorName,
	).Scan(&threadID); err != nil {
		t.Fatalf("insert review thread: %v", err)
	}
	if err := db.QueryRow(
		`INSERT INTO pull_line_comments (pull_id, repo_id, author_id, author_name, thread_id, body, is_suggestion, suggestion_body)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
		pullID, repoID, authorID, authorName, threadID, body, suggestion != "", suggestion,
	).Scan(&id); err != nil {
		t.Fatalf("insert line comment: %v", err)
	}
	return id
}
