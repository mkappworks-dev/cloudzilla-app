// Package listquery parses the search string of the issue, pull request and discussion lists into qualifiers.
package listquery

import (
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	KeyIs        = "is"
	KeyClose     = "close"
	KeyCategory  = "category"
	KeyAuthor    = "author"
	KeyAssignee  = "assignee"
	KeyLabel     = "label"
	KeyMilestone = "milestone"
	KeyNo        = "no"
	KeyReview    = "review"
	KeyCI        = "ci"
	KeyReason    = "reason"
	KeyReviewer  = "reviewer"
	KeyMentions  = "mentions"
	KeyRepo      = "repo"
	KeySort      = "sort"
	KeyText      = "text"
)

// Me is the author/assignee value that handlers resolve to the signed-in user.
const Me = "@me"

const defaultSort = "newest"

var (
	validStates = []string{"open", "closed", "answered", "draft", "merged", "ready", "saved", "unread", "read"}
	validNo     = []string{KeyLabel, KeyMilestone, KeyAssignee}
	validReview = []string{"none", "required", "approved", "changes_requested"}
	validCI     = []string{"passing", "failing", "pending", "none"}
	validReason = []string{"mention", "review_requested", "assigned", "subscribed"}
	validClose  = []string{"completed", "not_planned"}
	validSorts  = []string{"newest", "oldest", "updated", "comments"}
)

// Query is a parsed list search. Which states and sorts a list honours is up to its handler.
type Query struct {
	Text  string
	State string
	// Close is an issue's close reason; the pull request lists ignore it.
	Close string
	// Category is a discussion category name, unresolved; the issue and pull request lists ignore it.
	Category  string
	Author    string
	Assignee  string
	Labels    []string
	Milestone string
	No        []string
	// Review is a pull request list qualifier; the issue list ignores it.
	Review string
	// CI is a pull request list qualifier: the head commit's checks. The issue list ignores it.
	CI     string
	Reason string
	// Reviewer is a pull request list qualifier: someone with a pending review request. The issue list ignores it.
	Reviewer string
	Mentions string
	// Repo is "owner/name"; only the account lists, which span repositories, honour it.
	Repo string
	Sort string

	// MilestoneID comes only from the legacy milestone= param, which names an ID, and String drops it: the caller must
	// resolve it to a title before building links.
	MilestoneID int64
}

// Parse never fails: a token that is not a known qualifier with a valid value stays free text.
func Parse(raw string) Query {
	var q Query
	var text []string
	for _, tok := range tokenize(raw) {
		key, val, ok := strings.Cut(tok, ":")
		if !ok || val == "" || !q.set(strings.ToLower(key), val) {
			text = append(text, tok)
		}
	}
	q.Text = strings.Join(text, " ")
	q.normalize()
	return q
}

// FromValues reads q, then fills any qualifier q left unset from the legacy state, label, milestone and sort params.
func FromValues(v url.Values) Query {
	q := Parse(v.Get("q"))
	if q.State == "" {
		q.set(KeyIs, v.Get("state"))
	}
	if len(q.Labels) == 0 {
		for _, l := range v["label"] {
			q.set(KeyLabel, l)
		}
	}
	if q.Milestone == "" {
		if id, err := strconv.ParseInt(v.Get("milestone"), 10, 64); err == nil && id > 0 {
			q.MilestoneID = id
		}
	}
	if q.Sort == "" {
		sort := v.Get("sort")
		if sort == "recently-updated" {
			sort = "updated"
		}
		q.set(KeySort, sort)
	}
	q.normalize()
	return q
}

// String is canonical: equal filters give equal strings, so equal URLs.
func (q Query) String() string {
	var parts []string
	if q.State != "" {
		parts = append(parts, KeyIs+":"+q.State)
	}
	if q.Close != "" {
		parts = append(parts, KeyClose+":"+q.Close)
	}
	if q.Category != "" {
		parts = append(parts, KeyCategory+":"+quote(q.Category))
	}
	if q.Author != "" {
		parts = append(parts, KeyAuthor+":"+quote(q.Author))
	}
	if q.Assignee != "" {
		parts = append(parts, KeyAssignee+":"+quote(q.Assignee))
	}
	for _, l := range q.Labels {
		parts = append(parts, KeyLabel+":"+quote(l))
	}
	if q.Milestone != "" {
		parts = append(parts, KeyMilestone+":"+quote(q.Milestone))
	}
	for _, n := range q.No {
		parts = append(parts, KeyNo+":"+n)
	}
	if q.Reviewer != "" {
		parts = append(parts, KeyReviewer+":"+quote(q.Reviewer))
	}
	if q.Mentions != "" {
		parts = append(parts, KeyMentions+":"+quote(q.Mentions))
	}
	if q.Repo != "" {
		parts = append(parts, KeyRepo+":"+quote(q.Repo))
	}
	if q.Review != "" {
		parts = append(parts, KeyReview+":"+q.Review)
	}
	if q.CI != "" {
		parts = append(parts, KeyCI+":"+q.CI)
	}
	if q.Reason != "" {
		parts = append(parts, KeyReason+":"+q.Reason)
	}
	if q.Sort != "" {
		parts = append(parts, KeySort+":"+q.Sort)
	}
	if q.Text != "" {
		parts = append(parts, q.Text)
	}
	return strings.Join(parts, " ")
}

// Token renders one qualifier the way String does, for form values.
func Token(key, value string) string {
	return key + ":" + quote(value)
}

func (q Query) OnlyStates(allowed ...string) Query {
	if !slices.Contains(allowed, q.State) {
		q.State = ""
	}
	return q
}

// HasFilters reports whether q narrows the list beyond its state tab and sort.
func (q Query) HasFilters() bool {
	return q.Text != "" || q.Close != "" || q.Category != "" || q.Author != "" || q.Assignee != "" || len(q.Labels) > 0 || q.Milestone != "" ||
		q.MilestoneID != 0 || len(q.No) > 0 || q.Review != "" || q.CI != "" || q.Reason != "" ||
		q.Reviewer != "" || q.Mentions != "" || q.Repo != ""
}

// With returns q with the qualifier added; a single-valued one replaces its current value. An invalid key or value
// returns q unchanged rather than leaking the token into the free text.
func (q Query) With(key, value string) Query {
	if added := Parse(key + ":" + quote(value)); added.Text != "" {
		return q
	}
	return Parse(q.String() + " " + key + ":" + quote(value))
}

// Without returns q with the qualifier removed. value picks which label or no: entry; the other keys ignore it.
func (q Query) Without(key, value string) Query {
	q.Labels = slices.Clone(q.Labels)
	q.No = slices.Clone(q.No)
	switch key {
	case KeyIs:
		q.State = ""
	case KeyClose:
		q.Close = ""
	case KeyCategory:
		q.Category = ""
	case KeyAuthor:
		q.Author = ""
	case KeyAssignee:
		q.Assignee = ""
	case KeyLabel:
		q.Labels = without(q.Labels, value)
	case KeyMilestone:
		q.Milestone, q.MilestoneID = "", 0
	case KeyNo:
		q.No = without(q.No, value)
	case KeyReview:
		q.Review = ""
	case KeyCI:
		q.CI = ""
	case KeyReason:
		q.Reason = ""
	case KeyReviewer:
		q.Reviewer = ""
	case KeyMentions:
		q.Mentions = ""
	case KeyRepo:
		q.Repo = ""
	case KeySort:
		q.Sort = ""
	case KeyText:
		q.Text = ""
	}
	return q
}

// Has reports whether q holds the qualifier; value is ignored for text and compared case-insensitively.
func (q Query) Has(key, value string) bool {
	switch key {
	case KeyIs:
		return q.State != "" && q.State == strings.ToLower(value)
	case KeyClose:
		return q.Close != "" && q.Close == strings.ToLower(value)
	case KeyCategory:
		return q.Category != "" && strings.EqualFold(q.Category, value)
	case KeyAuthor:
		return strings.EqualFold(q.Author, value)
	case KeyAssignee:
		return strings.EqualFold(q.Assignee, value)
	case KeyLabel:
		return containsFold(q.Labels, value)
	case KeyMilestone:
		return strings.EqualFold(q.Milestone, value)
	case KeyNo:
		return containsFold(q.No, value)
	case KeyReview:
		return q.Review != "" && q.Review == strings.ToLower(value)
	case KeyCI:
		return q.CI != "" && q.CI == strings.ToLower(value)
	case KeyReason:
		return q.Reason != "" && q.Reason == strings.ToLower(value)
	case KeyReviewer:
		return strings.EqualFold(q.Reviewer, value)
	case KeyMentions:
		return strings.EqualFold(q.Mentions, value)
	case KeyRepo:
		return strings.EqualFold(q.Repo, value)
	case KeySort:
		return q.Sort != "" && q.Sort == strings.ToLower(value)
	case KeyText:
		return q.Text != ""
	}
	return false
}

// set applies one qualifier and reports whether it was valid.
func (q *Query) set(key, val string) bool {
	val = strings.TrimSpace(val)
	if val == "" {
		return false
	}
	switch key {
	case KeyIs:
		return setEnum(&q.State, validStates, val)
	case KeyClose:
		return setEnum(&q.Close, validClose, val)
	case KeyReview:
		return setEnum(&q.Review, validReview, val)
	case KeyCI:
		return setEnum(&q.CI, validCI, val)
	case KeyReason:
		return setEnum(&q.Reason, validReason, val)
	case KeySort:
		if !setEnum(&q.Sort, validSorts, val) {
			return false
		}
		// The default sort is not a qualifier, so equal lists share one canonical string.
		if q.Sort == defaultSort {
			q.Sort = ""
		}
		return true
	case KeyCategory:
		q.Category = val
	case KeyAuthor:
		q.Author = val
	case KeyAssignee:
		q.Assignee = val
	case KeyMilestone:
		q.Milestone = val
	case KeyReviewer:
		q.Reviewer = val
	case KeyMentions:
		q.Mentions = val
	case KeyRepo:
		q.Repo = val
	case KeyLabel:
		q.Labels = append(q.Labels, val)
	case KeyNo:
		v := strings.ToLower(val)
		if !slices.Contains(validNo, v) {
			return false
		}
		q.No = append(q.No, v)
	default:
		return false
	}
	return true
}

// normalize dedupes case-insensitively, keeping the first spelling, and sorts: AND filters have no order.
func (q *Query) normalize() {
	q.Labels = sortedUnique(q.Labels)
	q.No = sortedUnique(q.No)
}

func setEnum(dst *string, allowed []string, val string) bool {
	v := strings.ToLower(val)
	if !slices.Contains(allowed, v) {
		return false
	}
	*dst = v
	return true
}

func sortedUnique(s []string) []string {
	var out []string
	for _, v := range s {
		if !containsFold(out, v) {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return out
}

func containsFold(s []string, v string) bool {
	return slices.ContainsFunc(s, func(e string) bool { return strings.EqualFold(e, v) })
}

func without(s []string, v string) []string {
	out := slices.DeleteFunc(s, func(e string) bool { return strings.EqualFold(e, v) })
	if len(out) == 0 {
		return nil
	}
	return out
}

// quote drops double quotes: the tokenizer has no escape syntax, so a value holding one could never round-trip. A label
// named 5" display therefore filters as "5 display".
func quote(v string) string {
	v = strings.ReplaceAll(v, `"`, "")
	if strings.ContainsFunc(v, unicode.IsSpace) {
		return `"` + v + `"`
	}
	return v
}

// tokenize splits on whitespace outside double quotes and drops the quotes, so a value can hold spaces but never a
// quote.
func tokenize(raw string) []string {
	var tokens []string
	var b strings.Builder
	inQuote := false
	flush := func() {
		if b.Len() > 0 {
			tokens = append(tokens, b.String())
			b.Reset()
		}
	}
	for _, r := range raw {
		switch {
		case r == '"':
			inQuote = !inQuote
		case unicode.IsSpace(r) && !inQuote:
			flush()
		default:
			b.WriteRune(r)
		}
	}
	flush()
	return tokens
}

// Unrecognized lists the free-text tokens that name a qualifier but carry a value it rejects, each with what the list
// accepts. Parse keeps them as text, so without this a typo such as sort:comments-desc just empties the list. Other
// word:value tokens (std::vector, 12:30) are ordinary search text and are not reported.
func (q Query) Unrecognized() []string {
	var out []string
	for _, tok := range tokenize(q.Text) {
		key, val, ok := strings.Cut(tok, ":")
		if !ok || val == "" {
			continue
		}
		var hint string
		switch strings.ToLower(key) {
		case KeyIs:
			hint = "is: takes " + strings.Join(validStates, ", ") + "."
		case KeyClose:
			hint = "close: takes " + strings.Join(validClose, ", ") + "."
		case KeyReview:
			hint = "review: takes " + strings.Join(validReview, ", ") + "."
		case KeyCI:
			hint = "ci: takes " + strings.Join(validCI, ", ") + "."
		case KeyReason:
			hint = "reason: takes " + strings.Join(validReason, ", ") + "."
		case KeySort:
			hint = "sort: takes " + strings.Join(validSorts, ", ") + "."
		case KeyNo:
			hint = "no: takes " + strings.Join(validNo, ", ") + "."
		default:
			continue
		}
		out = append(out, "“"+tok+"” isn’t a valid filter, so it was searched as text. "+hint)
	}
	return out
}

// UnknownKeys lists the free-text tokens shaped like a qualifier, a plain word, one colon and a value, whose key is no
// qualifier at all. They are ordinary text, so the list only reports them when nothing matched: std::vector, 12:30 and
// URLs never qualify, and a query with results is never second-guessed.
func (q Query) UnknownKeys() []string {
	var out []string
	for _, tok := range tokenize(q.Text) {
		key, val, ok := strings.Cut(tok, ":")
		if !ok || val == "" || strings.ContainsAny(val[:1], ":/") || !isWord(key) || knownKey(strings.ToLower(key)) {
			continue
		}
		out = append(out, tok)
	}
	return out
}

func knownKey(k string) bool {
	switch k {
	case KeyIs, KeyClose, KeyCategory, KeyAuthor, KeyAssignee, KeyLabel, KeyMilestone, KeyNo, KeyReview, KeyCI, KeyReason, KeyReviewer, KeyMentions, KeyRepo, KeySort:
		return true
	}
	return false
}

func isWord(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}
