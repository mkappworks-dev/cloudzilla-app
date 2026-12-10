package service

import (
	"context"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const searchLimit = 20

// SearchResults holds results across all entity types.
// SearchResults holds paginated results across repos, issues, PRs, and users.
type SearchResults struct {
	Repos  []model.Repository
	Issues []model.Issue
	Pulls  []model.PullRequest
	Users  []model.User
	Orgs   []model.Organization
	Query  string
	Type   string // "all","repos","issues","pulls","users"
}

// Empty reports whether nothing matched in any group.
func (r *SearchResults) Empty() bool {
	return len(r.Repos)+len(r.Issues)+len(r.Pulls)+len(r.Users)+len(r.Orgs) == 0
}

// SearchService provides full-text search across repositories, issues, PRs, and users.
type SearchService struct {
	search *store.SearchStore
}

// NewSearchService creates a SearchService backed by the given search store.
func NewSearchService(search *store.SearchStore) *SearchService {
	return &SearchService{search: search}
}

func (s *SearchService) Search(ctx context.Context, query, searchType string, requestingUserID *int64) (*SearchResults, error) {
	results := &SearchResults{Query: query, Type: searchType}

	g, ctx := errgroup.WithContext(ctx)

	if searchType == "all" || searchType == "repos" || searchType == "" {
		g.Go(func() error {
			repos, err := s.search.SearchRepos(ctx, query, requestingUserID, searchLimit)
			if err != nil {
				return nil // non-fatal: just omit results
			}
			results.Repos = repos
			return nil
		})
	}

	if searchType == "all" || searchType == "issues" || searchType == "" {
		g.Go(func() error {
			issues, err := s.search.SearchIssues(ctx, query, requestingUserID, searchLimit)
			if err != nil {
				return nil
			}
			results.Issues = issues
			return nil
		})
	}

	if searchType == "all" || searchType == "pulls" || searchType == "" {
		g.Go(func() error {
			pulls, err := s.search.SearchPulls(ctx, query, requestingUserID, searchLimit)
			if err != nil {
				return nil
			}
			results.Pulls = pulls
			return nil
		})
	}

	if searchType == "all" || searchType == "users" || searchType == "" {
		g.Go(func() error {
			users, err := s.search.SearchUsers(ctx, query, searchLimit)
			if err != nil {
				return nil
			}
			results.Users = users
			return nil
		})
	}

	if searchType == "all" || searchType == "orgs" || searchType == "" {
		g.Go(func() error {
			orgs, err := s.search.SearchOrgs(ctx, query, searchLimit)
			if err != nil {
				return nil
			}
			results.Orgs = orgs
			return nil
		})
	}

	_ = g.Wait()
	return results, nil
}

const (
	SuggestMinQuery  = 2
	suggestMaxQuery  = 100
	suggestRepoLimit = 4
	suggestUserLimit = 3
	suggestOrgLimit  = 3
)

// Suggestions are the few top matches shown under the topnav search field.
type Suggestions struct {
	Repos []model.Repository
	Users []model.User
	Orgs  []model.Organization
	Query string // trimmed and capped; what the "Search for" row links to
}

// Suggest returns nothing for a query under SuggestMinQuery characters, so a
// single keystroke never scans the tables.
func (s *SearchService) Suggest(ctx context.Context, query string, requestingUserID *int64) (*Suggestions, error) {
	query = strings.TrimSpace(query)
	if r := []rune(query); len(r) > suggestMaxQuery {
		query = string(r[:suggestMaxQuery])
	}
	out := &Suggestions{Query: query}
	if utf8.RuneCountInString(query) < SuggestMinQuery {
		return out, nil
	}

	var g errgroup.Group
	g.Go(func() error {
		if repos, err := s.search.SuggestRepos(ctx, query, requestingUserID, suggestRepoLimit); err == nil {
			out.Repos = repos
		}
		return nil
	})
	g.Go(func() error {
		if users, err := s.search.SuggestUsers(ctx, query, suggestUserLimit); err == nil {
			out.Users = users
		}
		return nil
	})
	g.Go(func() error {
		if orgs, err := s.search.SuggestOrgs(ctx, query, suggestOrgLimit); err == nil {
			out.Orgs = orgs
		}
		return nil
	})
	_ = g.Wait()
	return out, nil
}

const (
	paletteIssueLimit  = 5
	paletteRepoLimit   = 4
	palettePeopleLimit = 4

	PaletteModeDefault = ""
	PaletteModeIssues  = "issues"
	PaletteModePeople  = "people"
)

// PaletteScope is a repository, an owner or nothing, already resolved to canonical names.
type PaletteScope = store.PaletteScope

// PaletteIssue is an issue or pull request row.
type PaletteIssue struct {
	Pull        bool
	Number      int
	Title       string
	Owner, Repo string
}

// PalettePerson carries what a people row shows; there is no email.
type PalettePerson struct {
	Name      string
	AvatarKey string
	Org       bool
}

// PaletteResults are the groups under the ⌘K palette's query row.
type PaletteResults struct {
	Issues []PaletteIssue
	Repos  []model.Repository
	People []PalettePerson
}

// Palette searches for the ⌘K palette. Scope narrows issues and pull requests only; repositories, users and
// organizations are always searched everywhere. An empty query inside a repository lists its latest open issues and
// pull requests.
func (s *SearchService) Palette(ctx context.Context, query, mode string, scope PaletteScope, requestingUserID *int64) (*PaletteResults, error) {
	out := &PaletteResults{}
	query = strings.TrimSpace(query)
	query = strings.TrimSpace(strings.TrimLeft(query, "#@"))
	if r := []rune(query); len(r) > suggestMaxQuery {
		query = string(r[:suggestMaxQuery])
	}
	browse := query == "" && scope.Repo != "" && mode != PaletteModePeople
	// A number is exact, so #2 is worth a lookup even though it's one character.
	if !browse && utf8.RuneCountInString(query) < SuggestMinQuery && paletteNumber(query) == 0 {
		return out, nil
	}

	var g errgroup.Group
	var issues []model.Issue
	var pulls []model.PullRequest
	if mode != PaletteModePeople {
		number := paletteNumber(query)
		g.Go(func() error {
			if v, err := s.search.PaletteIssues(ctx, query, number, scope, requestingUserID, paletteIssueLimit); err == nil {
				issues = v
			}
			return nil
		})
		g.Go(func() error {
			if v, err := s.search.PalettePulls(ctx, query, number, scope, requestingUserID, paletteIssueLimit); err == nil {
				pulls = v
			}
			return nil
		})
	}
	var users []model.User
	var orgs []model.Organization
	if mode == PaletteModeDefault && !browse {
		g.Go(func() error {
			if v, err := s.search.SuggestRepos(ctx, query, requestingUserID, paletteRepoLimit); err == nil {
				out.Repos = v
			}
			return nil
		})
	}
	if mode != PaletteModeIssues && !browse {
		g.Go(func() error {
			if v, err := s.search.SuggestUsers(ctx, query, palettePeopleLimit); err == nil {
				users = v
			}
			return nil
		})
		g.Go(func() error {
			if v, err := s.search.SuggestOrgs(ctx, query, palettePeopleLimit); err == nil {
				orgs = v
			}
			return nil
		})
	}
	_ = g.Wait()

	out.Issues = interleaveIssues(issues, pulls, paletteIssueLimit)
	for _, u := range users {
		out.People = append(out.People, PalettePerson{Name: u.Username, AvatarKey: u.AvatarKey})
	}
	for _, o := range orgs {
		out.People = append(out.People, PalettePerson{Name: o.Name, AvatarKey: o.AvatarKey, Org: true})
	}
	if len(out.People) > palettePeopleLimit {
		out.People = out.People[:palettePeopleLimit]
	}
	return out, nil
}

// paletteNumber is the issue or pull request number a query names, or 0 when it is not purely digits.
func paletteNumber(q string) int {
	n, err := strconv.Atoi(q)
	if err != nil || n <= 0 || n > math.MaxInt32 {
		return 0
	}
	return n
}

// interleaveIssues alternates the two lists, each already ranked, so neither crowds the other out of limit rows.
func interleaveIssues(issues []model.Issue, pulls []model.PullRequest, limit int) []PaletteIssue {
	var out []PaletteIssue
	for i := 0; len(out) < limit && (i < len(issues) || i < len(pulls)); i++ {
		if i < len(issues) {
			v := issues[i]
			out = append(out, PaletteIssue{Number: v.Number, Title: v.Title, Owner: v.RepoOwner, Repo: v.RepoName})
		}
		if i < len(pulls) && len(out) < limit {
			v := pulls[i]
			out = append(out, PaletteIssue{Pull: true, Number: v.Number, Title: v.Title, Owner: v.RepoOwner, Repo: v.RepoName})
		}
	}
	return out
}
