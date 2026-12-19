package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"

	"github.com/mkappworks-dev/cloudzilla-app/internal/listquery"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	// SearchPerPage is the rows per page of one type.
	SearchPerPage = 20
	// SearchPreviewPerGroup is the rows per group on the All tab, so a type with many matches doesn't push the
	// others below the fold; each group's "View all" link opens the full list.
	SearchPreviewPerGroup = 5
	// searchMaxPage bounds the OFFSET a request can ask Postgres to skip.
	searchMaxPage = 100
)

// Search sort orders; anything else is best match.
const (
	SearchSortBest    = store.SearchSortBest
	SearchSortNewest  = store.SearchSortNewest
	SearchSortUpdated = store.SearchSortUpdated
)

// searchTypes are the tab values Search honors; anything else, from a hand-typed or stale link, searches All.
var searchTypes = []string{"all", "repos", "issues", "pulls", "users", "orgs"}

// SearchTypeNames lists the types a search can narrow to, in tab order, for a page that names them.
func SearchTypeNames() []string {
	return []string{"repos", "orgs", "issues", "pulls", "users"}
}

// SearchParams is one search request. Page applies to a single type; the All tab shows only a preview per type.
type SearchParams struct {
	Query, Type, Sort string
	Page              int
	Viewer            *int64
}

// SearchTotals counts every match of each type, not just the rows returned.
type SearchTotals struct {
	Repos, Issues, Pulls, Users, Orgs int
}

// SearchResults holds one page of results across repos, issues, PRs, users and orgs.
type SearchResults struct {
	Repos  []model.Repository
	Issues []model.Issue
	Pulls  []model.PullRequest
	Users  []model.User
	Orgs   []model.Organization
	Totals SearchTotals
	Query  string
	Type   string // "all","repos","issues","pulls","users","orgs"
	Sort   string
	Page   int
	// IgnoredType is a type the request named that doesn't exist, so All was searched instead.
	IgnoredType string
	// StopWordsOnly is set on an empty result whose query was only words too common to index.
	StopWordsOnly bool
}

// Empty reports whether nothing matched in any group.
func (r *SearchResults) Empty() bool {
	return len(r.Repos)+len(r.Issues)+len(r.Pulls)+len(r.Users)+len(r.Orgs) == 0
}

// TotalPages is the page count of the selected type, 0 on the All tab.
func (r *SearchResults) TotalPages() int {
	var total int
	switch r.Type {
	case "repos":
		total = r.Totals.Repos
	case "issues":
		total = r.Totals.Issues
	case "pulls":
		total = r.Totals.Pulls
	case "users":
		total = r.Totals.Users
	case "orgs":
		total = r.Totals.Orgs
	default:
		return 0
	}
	return min((total+SearchPerPage-1)/SearchPerPage, searchMaxPage)
}

// SearchService provides full-text search across repositories, issues, PRs, and users.
type SearchService struct {
	search *store.SearchStore
}

// NewSearchService creates a SearchService backed by the given search store.
func NewSearchService(search *store.SearchStore) *SearchService {
	return &SearchService{search: search}
}

// SearchCloseQualifier takes a close:completed or close:not_planned token out of a search, the one qualifier the search
// page reads; it narrows the issues to closed ones and every other kind ignores it. Any other token stays text.
func SearchCloseQualifier(query string) (text, closeReason string) {
	var words []string
	for _, w := range strings.Fields(query) {
		if key, val, ok := strings.Cut(w, ":"); ok && strings.EqualFold(key, listquery.KeyClose) {
			if v := strings.ToLower(val); v == model.IssueCloseCompleted || v == model.IssueCloseNotPlanned {
				closeReason = v
				continue
			}
		}
		words = append(words, w)
	}
	return strings.Join(words, " "), closeReason
}

// Search returns what it could find even when a query fails; the error joins every failure.
func (s *SearchService) Search(ctx context.Context, p SearchParams) (*SearchResults, error) {
	if p.Sort != SearchSortNewest && p.Sort != SearchSortUpdated {
		p.Sort = SearchSortBest
	}
	var ignored string
	if !slices.Contains(searchTypes, p.Type) {
		ignored, p.Type = p.Type, ""
	}
	all := p.Type == "all" || p.Type == ""
	page := 1
	if !all {
		page = min(max(p.Page, 1), searchMaxPage)
	}
	results := &SearchResults{Query: p.Query, Type: p.Type, Sort: p.Sort, Page: page, IgnoredType: ignored}
	opts := store.SearchOpts{Limit: SearchPerPage, Offset: (page - 1) * SearchPerPage, Sort: p.Sort}
	if all {
		opts.Limit = SearchPreviewPerGroup
	}
	lists := func(kind string) bool { return all || p.Type == kind }

	var (
		g    errgroup.Group
		mu   sync.Mutex
		errs []error
	)
	run := func(what string, fn func() error) {
		g.Go(func() error {
			if err := fn(); err != nil {
				mu.Lock()
				errs = append(errs, fmt.Errorf("%s: %w", what, err))
				mu.Unlock()
			}
			return nil
		})
	}
	q, closeReason := SearchCloseQualifier(p.Query)
	viewer, t := p.Viewer, &results.Totals
	issueOpts := opts
	issueOpts.CloseReason = closeReason

	run("count repos", func() (err error) { t.Repos, err = s.search.CountRepos(ctx, q, viewer); return })
	run("count issues", func() (err error) { t.Issues, err = s.search.CountIssues(ctx, q, viewer, closeReason); return })
	run("count pulls", func() (err error) { t.Pulls, err = s.search.CountPulls(ctx, q, viewer); return })
	run("count users", func() (err error) { t.Users, err = s.search.CountUsers(ctx, q); return })
	run("count orgs", func() (err error) { t.Orgs, err = s.search.CountOrgs(ctx, q); return })
	if lists("repos") {
		run("repos", func() (err error) { results.Repos, err = s.search.SearchRepos(ctx, q, viewer, opts); return })
	}
	if lists("issues") {
		run("issues", func() (err error) { results.Issues, err = s.search.SearchIssues(ctx, q, viewer, issueOpts); return })
	}
	if lists("pulls") {
		run("pulls", func() (err error) { results.Pulls, err = s.search.SearchPulls(ctx, q, viewer, opts); return })
	}
	if lists("users") {
		run("users", func() (err error) { results.Users, err = s.search.SearchUsers(ctx, q, opts); return })
	}
	if lists("orgs") {
		run("orgs", func() (err error) { results.Orgs, err = s.search.SearchOrgs(ctx, q, opts); return })
	}
	_ = g.Wait()
	if len(errs) == 0 && results.Empty() {
		only, err := s.search.StopWordsOnly(ctx, q)
		if err != nil {
			errs = append(errs, err)
		}
		results.StopWordsOnly = only
	}
	return results, errors.Join(errs...)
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
		repos, err := s.search.SuggestRepos(ctx, query, requestingUserID, suggestRepoLimit)
		if err != nil {
			slog.Warn("search lookup failed", "query", "SuggestRepos", "error", err)
			return nil
		}
		out.Repos = repos
		return nil
	})
	g.Go(func() error {
		users, err := s.search.SuggestUsers(ctx, query, suggestUserLimit)
		if err != nil {
			slog.Warn("search lookup failed", "query", "SuggestUsers", "error", err)
			return nil
		}
		out.Users = users
		return nil
	})
	g.Go(func() error {
		orgs, err := s.search.SuggestOrgs(ctx, query, suggestOrgLimit)
		if err != nil {
			slog.Warn("search lookup failed", "query", "SuggestOrgs", "error", err)
			return nil
		}
		out.Orgs = orgs
		return nil
	})
	_ = g.Wait()
	return out, nil
}

// SuggestUsernames matches a username prefix, for a handle field's suggestions; under SuggestMinQuery characters it
// returns nothing.
func (s *SearchService) SuggestUsernames(ctx context.Context, query string, limit int) ([]model.User, error) {
	query = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(query), "@"))
	if utf8.RuneCountInString(query) < SuggestMinQuery || utf8.RuneCountInString(query) > suggestMaxQuery {
		return nil, nil
	}
	return s.search.SuggestUsers(ctx, query, limit)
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
			v, err := s.search.PaletteIssues(ctx, query, number, scope, requestingUserID, paletteIssueLimit)
			if err != nil {
				slog.Warn("search lookup failed", "query", "PaletteIssues", "error", err)
				return nil
			}
			issues = v
			return nil
		})
		g.Go(func() error {
			v, err := s.search.PalettePulls(ctx, query, number, scope, requestingUserID, paletteIssueLimit)
			if err != nil {
				slog.Warn("search lookup failed", "query", "PalettePulls", "error", err)
				return nil
			}
			pulls = v
			return nil
		})
	}
	var users []model.User
	var orgs []model.Organization
	if mode == PaletteModeDefault && !browse {
		g.Go(func() error {
			v, err := s.search.SuggestRepos(ctx, query, requestingUserID, paletteRepoLimit)
			if err != nil {
				slog.Warn("search lookup failed", "query", "SuggestRepos", "error", err)
				return nil
			}
			out.Repos = v
			return nil
		})
	}
	if mode != PaletteModeIssues && !browse {
		g.Go(func() error {
			v, err := s.search.SuggestUsers(ctx, query, palettePeopleLimit)
			if err != nil {
				slog.Warn("search lookup failed", "query", "SuggestUsers", "error", err)
				return nil
			}
			users = v
			return nil
		})
		g.Go(func() error {
			v, err := s.search.SuggestOrgs(ctx, query, palettePeopleLimit)
			if err != nil {
				slog.Warn("search lookup failed", "query", "SuggestOrgs", "error", err)
				return nil
			}
			orgs = v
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
