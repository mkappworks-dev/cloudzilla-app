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

// searchTSQuery is the tsquery for the prefix string in param. The English dictionary discards stop words, so a query
// made only of them ("a", "the") parses to nothing and matches nothing; that case falls back to the simple
// configuration, which keeps every word. A stop word beside a real word is still ignored, so "the tracker" is "tracker".
func searchTSQuery(param string) string {
	return "(CASE WHEN numnode(to_tsquery('english', " + param + ")) = 0 THEN to_tsquery('simple', " + param +
		") ELSE to_tsquery('english', " + param + ") END)"
}

// StopWordsOnly reports whether every word of q is one the English dictionary discards ("the", "a and"): such a query
// falls back to the simple configuration, which can't match the indexes, since those were built without stop words.
func (s *SearchStore) StopWordsOnly(ctx context.Context, q string) (bool, error) {
	prefix := prefixTSQuery(q)
	if prefix == "" {
		return false, nil
	}
	var only bool
	if err := s.db.QueryRowContext(ctx, `SELECT numnode(to_tsquery('english', $1)) = 0`, prefix).Scan(&only); err != nil {
		return false, fmt.Errorf("search stop words: %w", err)
	}
	return only, nil
}

// SearchStore provides full-text search queries across repos, issues, PRs, and users.
type SearchStore struct{ db *sql.DB }

// NewSearchStore creates a SearchStore backed by the given database.
func NewSearchStore(db *sql.DB) *SearchStore { return &SearchStore{db: db} }

// Search sort orders. Best match is ts_rank for repos, issues and pull requests, and the name for users and orgs.
const (
	SearchSortBest    = ""
	SearchSortNewest  = "newest"
	SearchSortUpdated = "updated"
)

// SearchOpts is one page of a search. Every order ends on the id, so pages don't overlap when the sort key ties.
type SearchOpts struct {
	Limit, Offset int
	Sort          string
	// CloseReason narrows issues to closed ones with that close_reason; the other kinds ignore it.
	CloseReason string
}

func searchOrder(sort, alias, best string) string {
	switch sort {
	case SearchSortNewest:
		return alias + ".created_at DESC, " + alias + ".id DESC"
	case SearchSortUpdated:
		return alias + ".updated_at DESC, " + alias + ".id DESC"
	}
	return best + ", " + alias + ".id DESC"
}

var (
	searchReposFrom = `
FROM repositories r
WHERE r.search_vector @@ ` + searchTSQuery("$1") + `
  AND r.deleted_at IS NULL`
	searchIssuesFrom = `
FROM issues i
JOIN users u ON u.id = i.author_id
JOIN repositories r ON r.id = i.repo_id
WHERE i.search_vector @@ ` + searchTSQuery("$1") + `
  AND r.deleted_at IS NULL`
	searchPullsFrom = `
FROM pull_requests p
JOIN users u ON u.id = p.author_id
JOIN repositories r ON r.id = p.repo_id
WHERE p.search_vector @@ ` + searchTSQuery("$1") + `
  AND r.deleted_at IS NULL`
	searchUsersFrom = `
FROM users
WHERE lower(username) LIKE lower($1) || '%' AND ` + notGhost
	searchOrgsFrom = `
FROM organizations o
WHERE lower(o.name) LIKE $1 OR lower(o.display_name) LIKE $1`
)

func (s *SearchStore) SearchRepos(ctx context.Context, query string, requestingUserID *int64, opts SearchOpts) ([]model.Repository, error) {
	tsq := prefixTSQuery(query)
	if tsq == "" {
		return nil, nil
	}
	q := `
SELECT r.id, r.owner_id, r.owner_name, r.org_id, r.name, r.description, r.private,
       r.default_branch, r.created_at, r.updated_at, r.is_fork, r.fork_of_id, r.fork_count` + searchReposFrom + `
  AND ` + readableBy("r", "$2") + `
ORDER BY ` + searchOrder(opts.Sort, "r", "ts_rank(r.search_vector, "+searchTSQuery("$1")+") DESC") + `
LIMIT $3 OFFSET $4`

	rows, err := s.db.QueryContext(ctx, q, tsq, viewerID(requestingUserID), opts.Limit, opts.Offset)
	if err != nil {
		return nil, fmt.Errorf("search repos: %w", err)
	}
	defer rows.Close()
	return scanSearchRepos(rows)
}

func (s *SearchStore) CountRepos(ctx context.Context, query string, requestingUserID *int64) (int, error) {
	tsq := prefixTSQuery(query)
	if tsq == "" {
		return 0, nil
	}
	return s.count(ctx, "count repos", `SELECT COUNT(*)`+searchReposFrom+` AND `+readableBy("r", "$2"), tsq, viewerID(requestingUserID))
}

// issueSearchFrom is searchIssuesFrom narrowed by a close reason in $3, "" for any. With no words ($1 empty) it matches
// every issue, which a caller allows only with a close reason.
func issueSearchFrom(tsq string) string {
	from := searchIssuesFrom
	if tsq == "" {
		from = strings.Replace(from, `i.search_vector @@ `+searchTSQuery("$1"), `$1::text = ''`, 1)
	}
	return from + `
  AND ($3::text = '' OR (i.state = 'closed' AND i.close_reason = $3))
  AND ` + readableBy("r", "$2") + `
  AND ` + issueVisibleTo("i", "$2")
}

func (s *SearchStore) SearchIssues(ctx context.Context, query string, requestingUserID *int64, opts SearchOpts) ([]model.Issue, error) {
	tsq := prefixTSQuery(query)
	if tsq == "" && opts.CloseReason == "" {
		return nil, nil
	}
	rank := "ts_rank(i.search_vector, " + searchTSQuery("$1") + ") DESC"
	if tsq == "" {
		rank = "i.created_at DESC"
	}
	q := `
SELECT i.id, i.repo_id, i.number, i.author_id, u.username, i.title, i.body, i.state,
       i.created_at, i.updated_at, i.closed_at, i.visibility, r.owner_name, r.name, COALESCE(i.close_reason, '')` +
		issueSearchFrom(tsq) + `
ORDER BY ` + searchOrder(opts.Sort, "i", rank) + `
LIMIT $4 OFFSET $5`
	rows, err := s.db.QueryContext(ctx, q, tsq, viewerID(requestingUserID), opts.CloseReason, opts.Limit, opts.Offset)
	if err != nil {
		return nil, fmt.Errorf("search issues: %w", err)
	}
	defer rows.Close()
	return scanIssues(rows)
}

func (s *SearchStore) CountIssues(ctx context.Context, query string, requestingUserID *int64, closeReason string) (int, error) {
	tsq := prefixTSQuery(query)
	if tsq == "" && closeReason == "" {
		return 0, nil
	}
	return s.count(ctx, "count issues", `SELECT COUNT(*)`+issueSearchFrom(tsq), tsq, viewerID(requestingUserID), closeReason)
}

func (s *SearchStore) SearchPulls(ctx context.Context, query string, requestingUserID *int64, opts SearchOpts) ([]model.PullRequest, error) {
	tsq := prefixTSQuery(query)
	if tsq == "" {
		return nil, nil
	}
	q := `
SELECT p.id, p.repo_id, p.number, p.author_id, u.username, p.title, p.body, p.state,
       p.head_branch, p.base_branch, p.created_at, p.updated_at, p.merged_at, p.closed_at,
       p.is_draft, r.owner_name, r.name` + searchPullsFrom + `
  AND ` + readableBy("r", "$2") + `
ORDER BY ` + searchOrder(opts.Sort, "p", "ts_rank(p.search_vector, "+searchTSQuery("$1")+") DESC") + `
LIMIT $3 OFFSET $4`
	rows, err := s.db.QueryContext(ctx, q, tsq, viewerID(requestingUserID), opts.Limit, opts.Offset)
	if err != nil {
		return nil, fmt.Errorf("search pulls: %w", err)
	}
	defer rows.Close()
	return scanPulls(rows)
}

func (s *SearchStore) CountPulls(ctx context.Context, query string, requestingUserID *int64) (int, error) {
	tsq := prefixTSQuery(query)
	if tsq == "" {
		return 0, nil
	}
	return s.count(ctx, "count pulls", `SELECT COUNT(*)`+searchPullsFrom+` AND `+readableBy("r", "$2"), tsq, viewerID(requestingUserID))
}

func (s *SearchStore) SearchUsers(ctx context.Context, query string, opts SearchOpts) ([]model.User, error) {
	q := `
SELECT users.id, username, email, bio, avatar_url, avatar_key, created_at, updated_at` + searchUsersFrom + `
ORDER BY ` + searchOrder(opts.Sort, "users", "username") + `
LIMIT $2 OFFSET $3`
	rows, err := s.db.QueryContext(ctx, q, query, opts.Limit, opts.Offset)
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

func (s *SearchStore) CountUsers(ctx context.Context, query string) (int, error) {
	return s.count(ctx, "count users", `SELECT COUNT(*)`+searchUsersFrom, query)
}

func (s *SearchStore) count(ctx context.Context, what, q string, args ...any) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("%s: %w", what, err)
	}
	return n, nil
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
	return s.orgsByPrefix(ctx, query, SearchOpts{Limit: limit})
}

// SearchOrgs is the results-page twin of SuggestOrgs, with a larger limit from the caller.
func (s *SearchStore) SearchOrgs(ctx context.Context, query string, opts SearchOpts) ([]model.Organization, error) {
	return s.orgsByPrefix(ctx, query, opts)
}

func (s *SearchStore) CountOrgs(ctx context.Context, query string) (int, error) {
	return s.count(ctx, "count orgs", `SELECT COUNT(*)`+searchOrgsFrom, likePrefix(query))
}

func (s *SearchStore) orgsByPrefix(ctx context.Context, query string, opts SearchOpts) ([]model.Organization, error) {
	q := `
SELECT o.id, o.name, o.display_name, o.description, o.avatar_url, o.avatar_key` + searchOrgsFrom + `
ORDER BY ` + searchOrder(opts.Sort, "o", "o.name") + `
LIMIT $2 OFFSET $3`
	rows, err := s.db.QueryContext(ctx, q, likePrefix(query), opts.Limit, opts.Offset)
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
			&i.Visibility, &i.RepoOwner, &i.RepoName, &i.CloseReason,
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
       i.created_at, i.updated_at, i.closed_at, i.visibility, r.owner_name, r.name, COALESCE(i.close_reason, '')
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
	return a + ".search_vector @@ " + searchTSQuery("$5"),
		"ts_rank(" + a + ".search_vector, " + searchTSQuery("$5") + ") DESC", tsq
}
