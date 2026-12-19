package service

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var (
	ErrWikiQueryBlank    = errors.New("wiki search: blank query")
	ErrWikiQueryTooShort = errors.New("wiki search: every word is under 2 characters")
)

const (
	wikiSearchMaxHits = 50
	wikiSearchMaxBlob = 1 << 20
	wikiMaxQuery      = 200
	wikiMinWord       = 2
	wikiSnippetLen    = 160
	// wikiSnippetLead is how much of the line a snippet keeps before the match.
	wikiSnippetLead = 60
)

// WikiTextSegment is a run of plain text; Match marks a run that matched the query.
type WikiTextSegment struct {
	Text  string
	Match bool
}

type WikiSearchHit struct {
	Slug          string
	Title         string
	TitleSegments []WikiTextSegment
	// Snippet is the first matching line after the title, cut around the match.
	Snippet []WikiTextSegment
	Matches int
	// TitleMatch is true when a word matched the title or the slug.
	TitleMatch bool
	// LastEdit is nil when the history could not be read.
	LastEdit *WikiRevision
}

type WikiSearchResult struct {
	// Query is the trimmed query, cut at wikiMaxQuery characters.
	Query string
	Hits  []WikiSearchHit
	// Pages counts the wiki's pages, so an empty wiki can be told from no matches.
	Pages int
}

// WikiSearch matches every word of query, ignoring case, against each HEAD page's
// slug and Markdown. There is no index: pages are read per request, skipping blobs
// over 1 MiB.
func (s *CodeService) WikiSearch(ctx context.Context, owner, repoName, query string) (WikiSearchResult, error) {
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > wikiMaxQuery {
		query = strings.TrimSpace(string([]rune(query)[:wikiMaxQuery]))
	}
	res := WikiSearchResult{Query: query}
	if query == "" {
		return res, ErrWikiQueryBlank
	}
	words := wikiSearchWords(query)
	if len(words) == 0 {
		return res, ErrWikiQueryTooShort
	}
	wordREs := make([]*regexp.Regexp, len(words))
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = regexp.QuoteMeta(w)
		wordREs[i] = regexp.MustCompile("(?i)" + quoted[i])
	}
	anyRE := regexp.MustCompile("(?i)(?:" + strings.Join(quoted, "|") + ")")

	repo, err := s.openWikiHistory(ctx, owner, repoName)
	if err != nil || repo == nil {
		return res, err
	}
	commit, err := wikiHeadCommit(repo)
	if err != nil || commit == nil {
		return res, err
	}
	tree, err := commit.Tree()
	if err != nil {
		return res, err
	}

	var slugs []string
	var hits []WikiSearchHit
	for _, entry := range tree.Entries {
		if !strings.HasSuffix(entry.Name, ".md") {
			continue
		}
		slug := strings.TrimSuffix(entry.Name, ".md")
		slugs = append(slugs, slug)
		blob, err := repo.BlobObject(entry.Hash)
		if err != nil {
			return res, err
		}
		if blob.Size > wikiSearchMaxBlob {
			continue
		}
		content, err := readBlobString(blob)
		if err != nil {
			return res, err
		}
		if hit, ok := matchWikiPage(slug, content, wordREs, anyRE); ok {
			hits = append(hits, hit)
		}
	}
	res.Pages = len(slugs)

	position := make(map[string]int, len(slugs))
	for i, slug := range orderWikiSlugs(slugs, readWikiOrder(commit, owner, repoName)) {
		position[slug] = i
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.TitleMatch != b.TitleMatch {
			return a.TitleMatch
		}
		if a.Matches != b.Matches {
			return a.Matches > b.Matches
		}
		return position[a.Slug] < position[b.Slug]
	})
	if len(hits) > wikiSearchMaxHits {
		hits = hits[:wikiSearchMaxHits]
	}
	found := make([]string, len(hits))
	for i, hit := range hits {
		found[i] = hit.Slug
	}
	// A failed history walk costs only the results' last edits, not the search.
	if edits, err := wikiPageLastEdits(repo, found); err != nil {
		slog.Error("failed to read wiki last edits", "owner", owner, "repo", repoName, "error", err)
	} else {
		for i := range hits {
			if rev, ok := edits[hits[i].Slug]; ok {
				hits[i].LastEdit = &rev
			}
		}
	}
	res.Hits = hits
	return res, nil
}

func wikiSearchWords(query string) []string {
	seen := map[string]bool{}
	var words []string
	for _, w := range strings.Fields(strings.ToLower(query)) {
		if utf8.RuneCountInString(w) < wikiMinWord || seen[w] {
			continue
		}
		seen[w] = true
		words = append(words, w)
	}
	// Longer words first, so the alternation marks "releases" whole rather than "release".
	sort.SliceStable(words, func(i, j int) bool { return len(words[i]) > len(words[j]) })
	return words
}

func matchWikiPage(slug, content string, wordREs []*regexp.Regexp, anyRE *regexp.Regexp) (WikiSearchHit, bool) {
	title := firstHeading(content)
	if title == "" {
		title = slug
	}
	hit := WikiSearchHit{Slug: slug, Title: title}
	for _, re := range wordREs {
		inText := len(re.FindAllStringIndex(content, -1))
		inSlug := re.MatchString(slug)
		if inText == 0 && !inSlug {
			return WikiSearchHit{}, false
		}
		hit.Matches += max(inText, 1)
		if inSlug || re.MatchString(title) {
			hit.TitleMatch = true
		}
	}
	hit.TitleSegments = markMatches(title, anyRE)
	hit.Snippet = wikiSnippet(content, anyRE)
	return hit, true
}

// wikiSnippet skips the title heading, which the result already shows.
func wikiSnippet(content string, anyRE *regexp.Regexp) []WikiTextSegment {
	titleSkipped := false
	inFence := false
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if !titleSkipped && strings.HasPrefix(line, "# ") {
			titleSkipped = true
			continue
		}
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			inFence = !inFence
			continue
		}
		if !inFence {
			line = plainMarkdownLine(line)
		}
		loc := anyRE.FindStringIndex(line)
		if loc == nil {
			continue
		}
		start, end := snippetWindow(line, loc[0], loc[1])
		segs := markMatches(line[start:end], anyRE)
		if start > 0 {
			segs = append([]WikiTextSegment{{Text: "…"}}, segs...)
		}
		if end < len(line) {
			segs = append(segs, WikiTextSegment{Text: "…"})
		}
		return segs
	}
	return nil
}

// snippetWindow picks about wikiSnippetLen bytes of line around the match at
// [ms, me), moved to rune and, where it does not cut the match, word boundaries.
func snippetWindow(line string, ms, me int) (int, int) {
	if len(line) <= wikiSnippetLen {
		return 0, len(line)
	}
	start := max(0, ms-wikiSnippetLead)
	end := start + wikiSnippetLen
	if end > len(line) {
		end = len(line)
		start = max(0, end-wikiSnippetLen)
	}
	for start > 0 && start < ms && !utf8.RuneStart(line[start]) {
		start++
	}
	if start > 0 && line[start-1] != ' ' {
		if i := strings.IndexByte(line[start:ms], ' '); i >= 0 {
			start += i + 1
		}
	}
	for end < len(line) && end > me && !utf8.RuneStart(line[end]) {
		end--
	}
	// A word longer than the window would leave end before the match end.
	if end < me {
		end = me
	}
	if end < len(line) && end > me && line[end] != ' ' {
		if i := strings.LastIndexByte(line[me:end], ' '); i >= 0 {
			end = me + i
		}
	}
	return start, end
}

func markMatches(text string, anyRE *regexp.Regexp) []WikiTextSegment {
	var segs []WikiTextSegment
	last := 0
	for _, loc := range anyRE.FindAllStringIndex(text, -1) {
		if loc[0] > last {
			segs = append(segs, WikiTextSegment{Text: text[last:loc[0]]})
		}
		segs = append(segs, WikiTextSegment{Text: text[loc[0]:loc[1]], Match: true})
		last = loc[1]
	}
	if last < len(text) {
		segs = append(segs, WikiTextSegment{Text: text[last:]})
	}
	return segs
}

var (
	mdBlockPrefix = regexp.MustCompile(`^(?:#{1,6}\s+|>\s?|[-*+]\s+(?:\[[ xX]\]\s+)?|\d+[.)]\s+)+`)
	mdImage       = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	mdLink        = regexp.MustCompile(`\[([^\]]+)\](?:\([^)]*\)|\[[^\]]*\])`)
	mdAutolink    = regexp.MustCompile(`<((?:https?|mailto):[^>]+)>`)
	mdStrong      = regexp.MustCompile(`(\*\*|__)(\S(?:.*?\S)?)(\*\*|__)`)
	mdEmphasis    = regexp.MustCompile(`(^|[^\w*])[*_](\S(?:[^*_]*\S)?)[*_]($|[^\w*])`)
	mdTableRule   = regexp.MustCompile(`^\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)*\|?$`)
)

// plainMarkdownLine drops one line's Markdown syntax so a snippet reads as text: block markers, link and image
// targets, emphasis, code spans and table pipes. It is a reading aid, not a renderer: nesting it doesn't know stays.
func plainMarkdownLine(line string) string {
	if mdTableRule.MatchString(line) {
		return ""
	}
	line = mdBlockPrefix.ReplaceAllString(line, "")
	line = mdImage.ReplaceAllString(line, "$1")
	line = mdLink.ReplaceAllString(line, "$1")
	line = mdAutolink.ReplaceAllString(line, "$1")
	line = mdStrong.ReplaceAllString(line, "$2")
	line = mdEmphasis.ReplaceAllString(line, "$1$2$3")
	line = strings.ReplaceAll(line, "`", "")
	if strings.HasPrefix(line, "|") {
		cells := strings.Split(strings.Trim(line, "| "), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		line = strings.Join(cells, " · ")
	}
	return strings.TrimSpace(line)
}
