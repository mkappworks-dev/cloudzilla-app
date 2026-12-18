// Package commitquery parses the commit history search string into qualifiers. It follows internal/listquery's grammar:
// key:value tokens, double-quoted values, the last of a repeated key wins, and a token that is no valid qualifier stays
// free text.
package commitquery

import (
	"strings"
	"time"
	"unicode"
)

const (
	KeyAuthor = "author"
	KeySince  = "since"
	KeyUntil  = "until"
	KeyMerges = "merges"
	KeyText   = "text"
)

const (
	MergesOnly = "only"
	MergesHide = "hide"
)

const dateLayout = "2006-01-02"

// Query is a parsed history search. Text keeps a quoted phrase in its quotes, so Terms can tell it from words. Since and
// Until are author-date bounds in UTC, both inclusive: Until is the last instant of its day.
type Query struct {
	Text   string
	Author string
	Since  time.Time
	Until  time.Time
	Merges string
}

// Parse never fails: a token that is not a known qualifier with a valid value stays free text.
func Parse(raw string) Query {
	var q Query
	var text []string
	for _, tok := range tokenize(raw) {
		key, val, ok := strings.Cut(tok, ":")
		if !ok || !q.set(strings.ToLower(key), val) {
			text = append(text, quote(tok))
		}
	}
	q.Text = strings.Join(text, " ")
	return q
}

// String is canonical: equal filters give equal strings, so equal URLs.
func (q Query) String() string {
	var parts []string
	if q.Author != "" {
		parts = append(parts, Token(KeyAuthor, q.Author))
	}
	if !q.Since.IsZero() {
		parts = append(parts, KeySince+":"+q.Since.Format(dateLayout))
	}
	if !q.Until.IsZero() {
		parts = append(parts, KeyUntil+":"+q.Until.Format(dateLayout))
	}
	if q.Merges != "" {
		parts = append(parts, KeyMerges+":"+q.Merges)
	}
	if q.Text != "" {
		parts = append(parts, q.Text)
	}
	return strings.Join(parts, " ")
}

// Token renders one qualifier the way String does.
func Token(key, value string) string {
	return key + ":" + quote(value)
}

// Terms are the words and quoted phrases of the free text, each of which a matching message must contain.
func (q Query) Terms() []string { return tokenize(q.Text) }

func (q Query) IsZero() bool { return q == Query{} }

// SinceDate and UntilDate are the bounds as YYYY-MM-DD, or "" when unset, for date inputs.
func (q Query) SinceDate() string { return dateOrBlank(q.Since) }
func (q Query) UntilDate() string { return dateOrBlank(q.Until) }

func dateOrBlank(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(dateLayout)
}

// With returns q with the qualifier set to value, or removed when value is blank. An invalid value returns q unchanged
// rather than leaking the token into the free text.
func (q Query) With(key, value string) Query {
	if strings.TrimSpace(value) == "" {
		return q.Without(key)
	}
	q.set(key, value)
	return q
}

func (q Query) Without(key string) Query {
	switch key {
	case KeyAuthor:
		q.Author = ""
	case KeySince:
		q.Since = time.Time{}
	case KeyUntil:
		q.Until = time.Time{}
	case KeyMerges:
		q.Merges = ""
	case KeyText:
		q.Text = ""
	}
	return q
}

func (q Query) Has(key string) bool {
	switch key {
	case KeyAuthor:
		return q.Author != ""
	case KeySince:
		return !q.Since.IsZero()
	case KeyUntil:
		return !q.Until.IsZero()
	case KeyMerges:
		return q.Merges != ""
	case KeyText:
		return q.Text != ""
	}
	return false
}

// Invalid lists the free-text tokens that name a qualifier but carry a value it rejects, a lone author: included. Parse
// searched them as text, so the page says so; other word:value tokens are ordinary text.
func (q Query) Invalid() []string {
	var out []string
	for _, tok := range tokenize(q.Text) {
		key, _, ok := strings.Cut(tok, ":")
		if ok && knownKey(strings.ToLower(key)) {
			out = append(out, tok)
		}
	}
	return out
}

func knownKey(k string) bool {
	return k == KeyAuthor || k == KeySince || k == KeyUntil || k == KeyMerges
}

// set applies one qualifier and reports whether it was valid.
func (q *Query) set(key, val string) bool {
	val = strings.TrimSpace(val)
	if val == "" {
		return false
	}
	switch key {
	case KeyAuthor:
		q.Author = val
	case KeySince, KeyUntil:
		d, err := time.Parse(dateLayout, val)
		if err != nil {
			return false
		}
		if key == KeySince {
			q.Since = d
		} else {
			q.Until = d.AddDate(0, 0, 1).Add(-time.Nanosecond)
		}
	case KeyMerges:
		v := strings.ToLower(val)
		if v != MergesOnly && v != MergesHide {
			return false
		}
		q.Merges = v
	default:
		return false
	}
	return true
}

// quote drops double quotes: the tokenizer has no escape syntax, so a value holding one could never round-trip.
func quote(v string) string {
	v = strings.ReplaceAll(v, `"`, "")
	if strings.ContainsFunc(v, unicode.IsSpace) {
		return `"` + v + `"`
	}
	return v
}

// tokenize splits on whitespace outside double quotes and drops the quotes.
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
