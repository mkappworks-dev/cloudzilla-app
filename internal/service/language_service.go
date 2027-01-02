package service

import (
	"context"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitattributes"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// README/Markdown/configs/lockfiles are intentionally excluded — composition is about *code*.
var extToLang = map[string]string{
	".go":    "Go",
	".js":    "JavaScript",
	".jsx":   "JavaScript",
	".ts":    "TypeScript",
	".tsx":   "TypeScript",
	".py":    "Python",
	".rb":    "Ruby",
	".rs":    "Rust",
	".java":  "Java",
	".kt":    "Kotlin",
	".swift": "Swift",
	".c":     "C",
	".h":     "C",
	".cpp":   "C++",
	".hpp":   "C++",
	".cs":    "C#",
	".php":   "PHP",
	".sh":    "Shell",
	".html":  "HTML",
	".css":   "CSS",
	".scss":  "Sass",
	".templ": "Templ",
	".sql":   "SQL",
}

var excludedDirs = map[string]bool{
	"node_modules": true,
	"vendor":       true,
	".git":         true,
	"dist":         true,
	"build":        true,
	"target":       true,
}

// languageNames is what linguist-language may name, by its lower case: what is counted, and the others with a colour in
// components.LangColor. Anything else is text that somebody pushed.
var languageNames = func() map[string]string {
	names := map[string]string{}
	for _, l := range extToLang {
		names[strings.ToLower(l)] = l
	}
	for _, l := range []string{"Bash", "Dart", "Elixir", "Haskell", "Lua", "PLpgSQL", "Scala", "Vue"} {
		names[strings.ToLower(l)] = l
	}
	// Linguist's own name for what extToLang calls Sass.
	names["scss"] = "Sass"
	return names
}()

type LanguageService struct {
	code         *CodeService
	repos        *RepoService
	cache        sync.Map // langCacheKey → cacheEntry
	cacheInserts atomic.Int64
}

// Keyed by commit so any new commit, pushed or made in the web UI, misses; by
// repo ID rather than owner/name, which a transfer hands to a different repo.
type langCacheKey struct {
	repoID int64
	commit plumbing.Hash
}

// Negative entries (err != nil) use the shorter TTL so a permanent failure can't hammer the tree walk on every refresh.
type cacheEntry struct {
	comp     map[string]int64
	err      error
	cachedAt time.Time
}

const (
	langCacheTTL         = 10 * time.Minute
	langCacheNegativeTTL = 30 * time.Second
	// Entries for superseded commits are never read again, so expired ones are swept every this many inserts.
	langCacheSweepEvery = 1024
)

func NewLanguageService(code *CodeService, repos *RepoService) *LanguageService {
	return &LanguageService{code: code, repos: repos}
}

func (s *LanguageService) Composition(ctx context.Context, repo *model.Repository, ref string) (map[string]int64, error) {
	// ResolveRef treats "" as HEAD; the literal "HEAD" would be tried as a branch/tag/SHA and fail.
	if ref == "HEAD" {
		ref = ""
	}
	commit, _, err := s.code.ResolveRef(ctx, FullView(repo), ref)
	if err != nil {
		return nil, err
	}
	key := langCacheKey{repoID: repo.ID, commit: commit.Hash}
	if v, ok := s.cache.Load(key); ok {
		e := v.(cacheEntry)
		ttl := langCacheTTL
		if e.err != nil {
			ttl = langCacheNegativeTTL
		}
		if time.Since(e.cachedAt) < ttl {
			return e.comp, e.err
		}
	}
	comp, err := s.code.languageBytes(ctx, FullView(repo), commit)
	if err != nil {
		// A cancelled request says nothing about the commit, so it must not fail the next ones.
		if ctx.Err() == nil {
			s.storeEntry(key, cacheEntry{err: err, cachedAt: time.Now()})
		}
		return nil, err
	}
	s.storeEntry(key, cacheEntry{comp: comp, cachedAt: time.Now()})
	return comp, nil
}

func (s *CodeService) languageBytes(ctx context.Context, v RefView, commit *object.Commit) (map[string]int64, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	attrs := &attributeReader{b: newWalkBudget(ctx, repo.Storer), set: gitattributes.New(languageAttributeSteps)}
	attrs.b.enter = attrs.add
	byName, byAttributes := map[string]int64{}, map[string]int64{}
	err = attrs.b.walkBlobs(commit.TreeHash, func(path string, size int64) {
		lang, left := extToLang[strings.ToLower(filepath.Ext(path))], inExcludedDir(path)
		if lang != "" && !left {
			byName[lang] += size
		}
		a, ok := attrs.set.Of(path)
		if !ok {
			return
		}
		if named, known := languageNames[strings.ToLower(a.Language)]; known {
			lang = named
		}
		if a.Vendored != nil {
			left = *a.Vendored
		}
		if lang != "" && !left && !a.Generated {
			byAttributes[lang] += size
		}
	})
	if err != nil {
		return nil, err
	}
	if attrs.set.Spent() {
		return byName, nil
	}
	return byAttributes, nil
}

func inExcludedDir(path string) bool {
	for dir := filepath.Dir(path); dir != "." && dir != "/" && dir != ""; dir = filepath.Dir(dir) {
		if excludedDirs[filepath.Base(dir)] {
			return true
		}
	}
	return false
}

func (s *LanguageService) storeEntry(key langCacheKey, e cacheEntry) {
	s.cache.Store(key, e)
	if s.cacheInserts.Add(1)%langCacheSweepEvery != 0 {
		return
	}
	s.cache.Range(func(k, v any) bool {
		if time.Since(v.(cacheEntry).cachedAt) >= langCacheTTL {
			s.cache.Delete(k)
		}
		return true
	})
}

type LangPercent struct {
	Name    string
	Percent int
}

func (s *LanguageService) Percentages(ctx context.Context, repo *model.Repository, ref string) ([]LangPercent, error) {
	comp, err := s.Composition(ctx, repo, ref)
	if err != nil {
		return nil, err
	}
	return rankLanguages(comp, 0), nil
}

func (s *LanguageService) TopLanguageFor(ctx context.Context, repo *model.Repository, ref string) (string, error) {
	comp, err := s.Composition(ctx, repo, ref)
	if err != nil {
		return "", err
	}
	var top string
	var topBytes int64
	for name, b := range comp {
		if b > topBytes || (b == topBytes && name < top) {
			top = name
			topBytes = b
		}
	}
	return top, nil
}

// PrimaryLanguage prefers the column written at push time. Nil and "" fall back
// to a cached tree walk; only a NULL column stores its result, so forks and
// older rows no push filled heal for column-only readers like org cards, while
// a push's "" is never replaced by a walk of an older tree. README-only repos
// store nothing and keep walking.
func (s *LanguageService) PrimaryLanguage(ctx context.Context, repo *model.Repository) string {
	if repo.PrimaryLanguage != nil && *repo.PrimaryLanguage != "" {
		return *repo.PrimaryLanguage
	}
	lang, err := s.TopLanguageFor(ctx, repo, repo.DefaultBranch)
	if err != nil || lang == "" {
		return ""
	}
	if err := s.repos.FillPrimaryLanguage(ctx, repo.ID, lang); err != nil {
		slog.WarnContext(ctx, "language_service: store primary language failed", "repo_id", repo.ID, "err", err)
	}
	return lang
}

// Only repos viewerID can read count, so private code never shapes a visitor's
// view. Per-repo failures (empty repo, bad ref) are skipped so one broken repo
// can't blank out the whole composition. limit <= 0 returns all languages.
func (s *LanguageService) AggregateForUser(ctx context.Context, username string, viewerID *int64, limit int) ([]LangPercent, error) {
	repos, err := s.repos.ListByOwnerVisibleTo(ctx, username, viewerID)
	if err != nil {
		return nil, err
	}
	totals := make(map[string]int64)
	for _, r := range repos {
		comp, err := s.Composition(ctx, &r, r.DefaultBranch)
		if err != nil {
			slog.WarnContext(ctx, "language_service: composition failed for repo",
				"owner", r.OwnerName, "name", r.Name, "ref", r.DefaultBranch, "err", err)
			continue
		}
		for name, b := range comp {
			totals[name] += b
		}
	}
	return rankLanguages(totals, limit), nil
}

// AggregateForOrg counts the cached primary language of repos the caller
// already filtered for the viewer, rather than walking every tree.
func (s *LanguageService) AggregateForOrg(ctx context.Context, repos []model.Repository, limit int) []LangPercent {
	counts := make(map[string]int64)
	for _, r := range repos {
		if r.PrimaryLanguage != nil && *r.PrimaryLanguage != "" {
			counts[*r.PrimaryLanguage]++
		}
	}
	return rankLanguages(counts, limit)
}

// rankLanguages keeps the top limit languages by weight (all when limit <= 0)
// and computes percentages over the kept ones only, so a top-N bar fills to
// ~100% instead of leaving the dropped tail as a gap.
func rankLanguages(weights map[string]int64, limit int) []LangPercent {
	names := make([]string, 0, len(weights))
	for name, w := range weights {
		if w > 0 {
			names = append(names, name)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		if weights[names[i]] != weights[names[j]] {
			return weights[names[i]] > weights[names[j]]
		}
		return names[i] < names[j]
	})
	if limit > 0 && len(names) > limit {
		names = names[:limit]
	}
	var total int64
	for _, name := range names {
		total += weights[name]
	}
	out := make([]LangPercent, 0, len(names))
	for _, name := range names {
		if pct := int(weights[name] * 100 / total); pct > 0 {
			out = append(out, LangPercent{Name: name, Percent: pct})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Percent != out[j].Percent {
			return out[i].Percent > out[j].Percent
		}
		return out[i].Name < out[j].Name
	})
	return out
}
