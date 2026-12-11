package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// prefixTSQuery turns what was typed into a to_tsquery string in which every word is a prefix, so
// "bra" finds "brave". Only letters and digits survive, which keeps tsquery syntax out of the
// query and is why the result can be passed to to_tsquery unchecked.
func prefixTSQuery(q string) string {
	words := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for i, w := range words {
		words[i] = w + ":*"
	}
	return strings.Join(words, " & ")
}

// SearchStore provides full-text search queries across repos, issues, PRs, and users.
type SearchStore struct{ db *sql.DB }

// NewSearchStore creates a SearchStore backed by the given database.
func NewSearchStore(db *sql.DB) *SearchStore { return &SearchStore{db: db} }

func (s *SearchStore) SearchRepos(ctx context.Context, query string, requestingUserID *int64, limit int) ([]model.Repository, error) {
	tsq := prefixTSQuery(query)
	if tsq == "" {
		return nil, nil
	}
	q := `
SELECT r.id, r.owner_id, r.owner_name, r.org_id, r.name, r.description, r.private,
       r.default_branch, r.created_at, r.updated_at, r.is_fork, r.fork_of_id, r.fork_count
FROM repositories r
WHERE r.search_vector @@ to_tsquery('english', $1)
  AND r.deleted_at IS NULL
  AND ` + readableBy("r", "$2") + `
ORDER BY ts_rank(r.search_vector, to_tsquery('english', $1)) DESC
LIMIT $3`

	rows, err := s.db.QueryContext(ctx, q, tsq, viewerID(requestingUserID), limit)
	if err != nil {
		return nil, fmt.Errorf("search repos: %w", err)
	}
	defer rows.Close()
	return scanSearchRepos(rows)
}

func (s *SearchStore) SearchIssues(ctx context.Context, query string, requestingUserID *int64, limit int) ([]model.Issue, error) {
	tsq := prefixTSQuery(query)
	if tsq == "" {
		return nil, nil
	}
	q := `
SELECT i.id, i.repo_id, i.number, i.author_id, u.username, i.title, i.body, i.state,
       i.created_at, i.updated_at, i.closed_at, i.visibility, r.owner_name, r.name
FROM issues i
JOIN users u ON u.id = i.author_id
JOIN repositories r ON r.id = i.repo_id
WHERE i.search_vector @@ to_tsquery('english', $1)
  AND r.deleted_at IS NULL
  AND ` + readableBy("r", "$2") + `
  AND ` + issueVisibleTo("i", "$2") + `
ORDER BY ts_rank(i.search_vector, to_tsquery('english', $1)) DESC
LIMIT $3`
	rows, err := s.db.QueryContext(ctx, q, tsq, viewerID(requestingUserID), limit)
	if err != nil {
		return nil, fmt.Errorf("search issues: %w", err)
	}
	defer rows.Close()
	return scanIssues(rows)
}

func (s *SearchStore) SearchPulls(ctx context.Context, query string, requestingUserID *int64, limit int) ([]model.PullRequest, error) {
	tsq := prefixTSQuery(query)
	if tsq == "" {
		return nil, nil
	}
	q := `
SELECT p.id, p.repo_id, p.number, p.author_id, u.username, p.title, p.body, p.state,
       p.head_branch, p.base_branch, p.created_at, p.updated_at, p.merged_at, p.closed_at,
       p.is_draft, r.owner_name, r.name
FROM pull_requests p
JOIN users u ON u.id = p.author_id
JOIN repositories r ON r.id = p.repo_id
WHERE p.search_vector @@ to_tsquery('english', $1)
  AND r.deleted_at IS NULL
  AND ` + readableBy("r", "$2") + `
ORDER BY ts_rank(p.search_vector, to_tsquery('english', $1)) DESC
LIMIT $3`
	rows, err := s.db.QueryContext(ctx, q, tsq, viewerID(requestingUserID), limit)
	if err != nil {
		return nil, fmt.Errorf("search pulls: %w", err)
	}
	defer rows.Close()
	return scanPulls(rows)
}

func (s *SearchStore) SearchUsers(ctx context.Context, query string, limit int) ([]model.User, error) {
	const q = `
SELECT id, username, email, bio, avatar_url, avatar_key, created_at, updated_at
FROM users
WHERE lower(username) LIKE lower($1) || '%' AND ` + notGhost + `
ORDER BY username
LIMIT $2`
	rows, err := s.db.QueryContext(ctx, q, query, limit)
	if err != nil {
		return nil, fmt.Errorf("search users: %w", err)
	}
	defer rows.Close()
	var users []model.User
	for rows.Next() {
		var u model.User
		if err := rows.Scan(&u.ID, &u.Username, &u.Email, &u.Bio, &u.AvatarURL, &u.AvatarKey, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// SuggestRepos matches a prefix of owner/name or of any word in the repo name (split on -, _ and .).
func (s *SearchStore) SuggestRepos(ctx context.Context, query string, requestingUserID *int64, limit int) ([]model.Repository, error) {
	q := `
SELECT r.id, r.owner_id, r.owner_name, r.org_id, r.name, r.description, r.private,
       r.default_branch, r.created_at, r.updated_at, r.is_fork, r.fork_of_id, r.fork_count
FROM repositories r
WHERE (lower(r.name) LIKE $1 OR lower(r.owner_name || '/' || r.name) LIKE $1
       OR lower(r.name) LIKE '%-' || $1 OR lower(r.name) LIKE '%\_' || $1 OR lower(r.name) LIKE '%.' || $1)
  AND r.deleted_at IS NULL
  AND ` + readableBy("r", "$2") + `
ORDER BY (lower(r.name) = lower($4)) DESC, (lower(r.name) LIKE $1) DESC, r.updated_at DESC
LIMIT $3`

	rows, err := s.db.QueryContext(ctx, q, likePrefix(query), viewerID(requestingUserID), limit, query)
	if err != nil {
		return nil, fmt.Errorf("suggest repos: %w", err)
	}
	defer rows.Close()
	return scanSearchRepos(rows)
}

// SuggestUsers matches a prefix of the username.
func (s *SearchStore) SuggestUsers(ctx context.Context, query string, limit int) ([]model.User, error) {
	const q = `
SELECT id, username, email, bio, avatar_url, avatar_key, created_at, updated_at
FROM users
WHERE lower(username) LIKE $1 AND ` + notGhost + `
ORDER BY username
LIMIT $2`
	rows, err := s.db.QueryContext(ctx, q, likePrefix(query), limit)
	if err != nil {
		return nil, fmt.Errorf("suggest users: %w", err)
	}
	defer rows.Close()
	var users []model.User
	for rows.Next() {
		var u model.User
		if err := rows.Scan(&u.ID, &u.Username, &u.Email, &u.Bio, &u.AvatarURL, &u.AvatarKey, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// SuggestOrgs matches a prefix of the org name or display name. Orgs are
// public, so there is no viewer filter.
func (s *SearchStore) SuggestOrgs(ctx context.Context, query string, limit int) ([]model.Organization, error) {
	return s.orgsByPrefix(ctx, query, limit)
}

// SearchOrgs is the results-page twin of SuggestOrgs, with a larger limit from the caller.
func (s *SearchStore) SearchOrgs(ctx context.Context, query string, limit int) ([]model.Organization, error) {
	return s.orgsByPrefix(ctx, query, limit)
}

func (s *SearchStore) orgsByPrefix(ctx context.Context, query string, limit int) ([]model.Organization, error) {
	const q = `
SELECT id, name, display_name, description, avatar_url, avatar_key
FROM organizations
WHERE lower(name) LIKE $1 OR lower(display_name) LIKE $1
ORDER BY name
LIMIT $2`
	rows, err := s.db.QueryContext(ctx, q, likePrefix(query), limit)
	if err != nil {
		return nil, fmt.Errorf("search orgs: %w", err)
	}
	defer rows.Close()
	var orgs []model.Organization
	for rows.Next() {
		var o model.Organization
		if err := rows.Scan(&o.ID, &o.Name, &o.DisplayName, &o.Description, &o.AvatarURL, &o.AvatarKey); err != nil {
			return nil, err
		}
		orgs = append(orgs, o)
	}
	return orgs, rows.Err()
}

func scanSearchRepos(rows *sql.Rows) ([]model.Repository, error) {
	var repos []model.Repository
	for rows.Next() {
		var r model.Repository
		var orgID, forkOfID sql.NullInt64
		if err := rows.Scan(
			&r.ID, zeroIfNull{&r.OwnerID}, &r.OwnerName, &orgID, &r.Name, &r.Description, &r.Private,
			&r.DefaultBranch, &r.CreatedAt, &r.UpdatedAt, &r.IsFork, &forkOfID, &r.ForkCount,
		); err != nil {
			return nil, err
		}
		if orgID.Valid {
			r.OrgID = orgID.Int64
		}
		if forkOfID.Valid {
			r.ForkOfID = &forkOfID.Int64
		}
		repos = append(repos, r)
	}
	return repos, rows.Err()
}

func scanIssues(rows *sql.Rows) ([]model.Issue, error) {
	var issues []model.Issue
	for rows.Next() {
		var i model.Issue
		var closedAt sql.NullTime
		if err := rows.Scan(
			&i.ID, &i.RepoID, &i.Number, &i.AuthorID, &i.AuthorName,
			&i.Title, &i.Body, &i.State, &i.CreatedAt, &i.UpdatedAt, &closedAt,
			&i.Visibility, &i.RepoOwner, &i.RepoName,
		); err != nil {
			return nil, err
		}
		if closedAt.Valid {
			i.ClosedAt = &closedAt.Time
		}
		issues = append(issues, i)
	}
	return issues, rows.Err()
}

func scanPulls(rows *sql.Rows) ([]model.PullRequest, error) {
	var pulls []model.PullRequest
	for rows.Next() {
		var p model.PullRequest
		var mergedAt, closedAt sql.NullTime
		if err := rows.Scan(
			&p.ID, &p.RepoID, &p.Number, &p.AuthorID, &p.AuthorName,
			&p.Title, &p.Body, &p.State, &p.HeadBranch, &p.BaseBranch,
			&p.CreatedAt, &p.UpdatedAt, &mergedAt, &closedAt,
			&p.IsDraft, &p.RepoOwner, &p.RepoName,
		); err != nil {
			return nil, err
		}
		if mergedAt.Valid {
			p.MergedAt = &mergedAt.Time
		}
		if closedAt.Valid {
			p.ClosedAt = &closedAt.Time
		}
		pulls = append(pulls, p)
	}
	return pulls, rows.Err()
}

// PaletteScope narrows palette issue and pull results to an owner's repositories, or to one repository when Repo is
// set. The zero value matches everywhere.
type PaletteScope struct{ Owner, Repo string }

// PaletteIssues finds issues by number when number > 0, else by prefix full-text on the title and body; an empty
// query lists the latest open ones.
func (s *SearchStore) PaletteIssues(ctx context.Context, query string, number int, scope PaletteScope, requestingUserID *int64, limit int) ([]model.Issue, error) {
	match, order, arg := paletteMatch("i", query, number)
	if match == "" {
		return nil, nil
	}
	q := `
SELECT i.id, i.repo_id, i.number, i.author_id, u.username, i.title, i.body, i.state,
       i.created_at, i.updated_at, i.closed_at, i.visibility, r.owner_name, r.name
FROM issues i
JOIN users u ON u.id = i.author_id
JOIN repositories r ON r.id = i.repo_id
WHERE ` + match + `
  AND r.deleted_at IS NULL
  AND ($2 = '' OR r.owner_name = $2) AND ($3 = '' OR r.name = $3)
  AND ` + readableBy("r", "$1") + `
  AND ` + issueVisibleTo("i", "$1") + `
ORDER BY ` + order + `
LIMIT $4`
	rows, err := s.db.QueryContext(ctx, q, viewerID(requestingUserID), scope.Owner, scope.Repo, limit, arg)
	if err != nil {
		return nil, fmt.Errorf("palette issues: %w", err)
	}
	defer rows.Close()
	return scanIssues(rows)
}

// PalettePulls is PaletteIssues for pull requests.
func (s *SearchStore) PalettePulls(ctx context.Context, query string, number int, scope PaletteScope, requestingUserID *int64, limit int) ([]model.PullRequest, error) {
	match, order, arg := paletteMatch("p", query, number)
	if match == "" {
		return nil, nil
	}
	q := `
SELECT p.id, p.repo_id, p.number, p.author_id, u.username, p.title, p.body, p.state,
       p.head_branch, p.base_branch, p.created_at, p.updated_at, p.merged_at, p.closed_at,
       p.is_draft, r.owner_name, r.name
FROM pull_requests p
JOIN users u ON u.id = p.author_id
JOIN repositories r ON r.id = p.repo_id
WHERE ` + match + `
  AND r.deleted_at IS NULL
  AND ($2 = '' OR r.owner_name = $2) AND ($3 = '' OR r.name = $3)
  AND ` + readableBy("r", "$1") + `
ORDER BY ` + order + `
LIMIT $4`
	rows, err := s.db.QueryContext(ctx, q, viewerID(requestingUserID), scope.Owner, scope.Repo, limit, arg)
	if err != nil {
		return nil, fmt.Errorf("palette pulls: %w", err)
	}
	defer rows.Close()
	return scanPulls(rows)
}

// paletteMatch returns the WHERE term, the ORDER BY and the value of $5 for alias a. An empty term means the query
// holds nothing searchable.
func paletteMatch(a, query string, number int) (match, order string, arg any) {
	if number > 0 {
		return a + ".number = $5", a + ".updated_at DESC", number
	}
	if query == "" {
		return a + ".state = $5", a + ".updated_at DESC", "open"
	}
	tsq := prefixTSQuery(query)
	if tsq == "" {
		return "", "", nil
	}
	return a + ".search_vector @@ to_tsquery('english', $5)",
		"ts_rank(" + a + ".search_vector, to_tsquery('english', $5)) DESC", tsq
}
