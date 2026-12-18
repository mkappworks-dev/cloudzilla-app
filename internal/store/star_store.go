package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// StarStore provides database operations for repository stars.
type StarStore struct{ db *sql.DB }

// NewStarStore creates a StarStore backed by the given database.
func NewStarStore(db *sql.DB) *StarStore { return &StarStore{db: db} }

func (s *StarStore) Star(ctx context.Context, userID, repoID int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO stars (user_id, repo_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		userID, repoID,
	)
	return err
}

func (s *StarStore) Unstar(ctx context.Context, userID, repoID int64) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM stars WHERE user_id = $1 AND repo_id = $2`,
		userID, repoID,
	)
	return err
}

func (s *StarStore) CountByRepo(ctx context.Context, repoID int64) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM stars WHERE repo_id = $1`, repoID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("star count: %w", err)
	}
	return count, nil
}

func (s *StarStore) CountByRepoIDs(ctx context.Context, repoIDs []int64) (map[int64]int, error) {
	if len(repoIDs) == 0 {
		return map[int64]int{}, nil
	}
	placeholders := make([]string, len(repoIDs))
	args := make([]any, len(repoIDs))
	for i, id := range repoIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	q := `SELECT repo_id, COUNT(*) FROM stars WHERE repo_id IN (` +
		strings.Join(placeholders, ",") + `) GROUP BY repo_id`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("star count by repo ids: %w", err)
	}
	defer rows.Close()
	result := make(map[int64]int, len(repoIDs))
	for rows.Next() {
		var repoID int64
		var count int
		if err := rows.Scan(&repoID, &count); err != nil {
			return nil, err
		}
		result[repoID] = count
	}
	return result, rows.Err()
}

func (s *StarStore) IsStarred(ctx context.Context, userID, repoID int64) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM stars WHERE user_id = $1 AND repo_id = $2)`,
		userID, repoID,
	).Scan(&exists)
	return exists, err
}

func (s *StarStore) CountByUser(ctx context.Context, userID int64) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM stars st JOIN repositories r ON r.id = st.repo_id
		 WHERE st.user_id = $1 AND `+listedStarCond,
		userID,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("star count by user: %w", err)
	}
	return count, nil
}

func (s *StarStore) ListByUser(ctx context.Context, userID int64) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.id, r.owner_id, r.owner_name, r.org_id, r.name, r.description, r.private, r.default_branch, r.created_at, r.updated_at, r.primary_language
		 FROM repositories r JOIN stars st ON r.id = st.repo_id
		 WHERE st.user_id = $1 AND `+listedStarCond+`
		 ORDER BY st.created_at DESC`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("star list by user: %w", err)
	}
	defer rows.Close()
	return scanRepos(rows)
}

// listedStarCond limits a user's star listings and counts to repositories anyone can see: public, not in the trash.
const listedStarCond = `r.private = false AND r.deleted_at IS NULL`

// starredWhere matches the public repositories userID starred that pass f; $1 is userID.
func starredWhere(userID int64, f model.StarFilter) (string, []any) {
	args := []any{userID}
	w := `st.user_id = $1 AND ` + listedStarCond
	if f.Query != "" {
		args = append(args, "%"+escapeLike(f.Query)+"%")
		n := "$" + strconv.Itoa(len(args))
		w += ` AND ((r.owner_name || '/' || r.name) ILIKE ` + n + ` ESCAPE '\' OR r.description ILIKE ` + n + ` ESCAPE '\')`
	}
	if f.Language != "" {
		args = append(args, f.Language)
		w += ` AND r.primary_language = $` + strconv.Itoa(len(args))
	}
	return w, args
}

// starredOrder maps a sort key to a whitelisted ORDER BY, ending in r.id so pages never overlap.
func starredOrder(key string) string {
	switch key {
	case model.StarSortName:
		return `LOWER(r.owner_name), LOWER(r.name), r.id`
	case model.StarSortUpdated:
		return `r.updated_at DESC, r.id DESC`
	case model.StarSortStars:
		return `(SELECT COUNT(*) FROM stars c WHERE c.repo_id = r.id) DESC, st.created_at DESC, r.id DESC`
	default:
		return `st.created_at DESC, r.id DESC`
	}
}

// CountStarred counts the public repositories userID starred that match f.
func (s *StarStore) CountStarred(ctx context.Context, userID int64, f model.StarFilter) (int, error) {
	where, args := starredWhere(userID, f)
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM stars st JOIN repositories r ON r.id = st.repo_id WHERE `+where, args...,
	).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count starred: %w", err)
	}
	return n, nil
}

// ListStarred returns up to limit of the public repositories userID starred that match f, in f.Sort's order.
func (s *StarStore) ListStarred(ctx context.Context, userID int64, f model.StarFilter, limit, offset int) ([]model.Repository, error) {
	where, args := starredWhere(userID, f)
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.id, r.owner_id, r.owner_name, r.org_id, r.name, r.description, r.private, r.default_branch, r.created_at, r.updated_at, r.primary_language
		 FROM repositories r JOIN stars st ON r.id = st.repo_id
		 WHERE `+where+`
		 ORDER BY `+starredOrder(f.Sort)+`
		 LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)),
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("list starred: %w", err)
	}
	defer rows.Close()
	return scanRepos(rows)
}

// StarredLanguages lists the distinct primary languages of the public repositories userID starred, sorted.
func (s *StarStore) StarredLanguages(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT r.primary_language FROM stars st JOIN repositories r ON r.id = st.repo_id
		 WHERE st.user_id = $1 AND `+listedStarCond+` AND COALESCE(r.primary_language, '') <> ''`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("starred languages: %w", err)
	}
	defer rows.Close()
	var langs []string
	for rows.Next() {
		var l string
		if err := rows.Scan(&l); err != nil {
			return nil, err
		}
		langs = append(langs, l)
	}
	sort.Strings(langs)
	return langs, rows.Err()
}

func (s *StarStore) ListStargazers(ctx context.Context, repoID int64) ([]model.User, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT u.id, u.username, u.email, u.bio, u.avatar_url, u.avatar_key, u.is_superadmin, u.is_invited, u.created_at, u.updated_at
		 FROM users u JOIN stars st ON u.id = st.user_id
		 WHERE st.repo_id = $1 ORDER BY st.created_at DESC`,
		repoID,
	)
	if err != nil {
		return nil, fmt.Errorf("star list stargazers: %w", err)
	}
	defer rows.Close()
	return scanUsers(rows)
}

func scanRepos(rows *sql.Rows) ([]model.Repository, error) {
	var repos []model.Repository
	for rows.Next() {
		var r model.Repository
		var orgID sql.NullInt64
		var primaryLang sql.NullString
		if err := rows.Scan(&r.ID, zeroIfNull{&r.OwnerID}, &r.OwnerName, &orgID, &r.Name, &r.Description, &r.Private, &r.DefaultBranch, &r.CreatedAt, &r.UpdatedAt, &primaryLang); err != nil {
			return nil, err
		}
		if orgID.Valid {
			r.OrgID = orgID.Int64
		}
		if primaryLang.Valid {
			r.PrimaryLanguage = &primaryLang.String
		}
		repos = append(repos, r)
	}
	return repos, rows.Err()
}
