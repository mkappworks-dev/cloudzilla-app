package listquery

import (
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want Query
	}{
		{"empty", "", Query{}},
		{"free text", "fix  crash", Query{Text: "fix crash"}},
		{"is", "is:open", Query{State: "open"}},
		{"is case-insensitive", "IS:Merged", Query{State: "merged"}},
		{"later is wins", "is:open is:closed", Query{State: "closed"}},
		{"bad is stays text", "is:bogus", Query{Text: "is:bogus"}},
		{"author", "author:priya", Query{Author: "priya"}},
		{"author me", "author:@me", Query{Author: "@me"}},
		{"assignee", "assignee:@me", Query{Assignee: "@me"}},
		{"milestone", "milestone:v0.3", Query{Milestone: "v0.3"}},
		{"repeated labels sorted and deduped", "label:ui label:Bug label:BUG", Query{Labels: []string{"Bug", "ui"}}},
		{"quoted label", `label:"good first issue"`, Query{Labels: []string{"good first issue"}}},
		{"quoted free text", `"fix crash" now`, Query{Text: "fix crash now"}},
		{"no", "no:milestone no:label no:label", Query{No: []string{"label", "milestone"}}},
		{"bad no stays text", "no:author", Query{Text: "no:author"}},
		{"sort", "sort:updated", Query{Sort: "updated"}},
		{"default sort is dropped", "sort:newest", Query{}},
		{"review", "review:Changes_Requested", Query{Review: "changes_requested"}},
		{"reviewer", "reviewer:@me", Query{Reviewer: "@me"}},
		{"mentions", "mentions:@me", Query{Mentions: "@me"}},
		{"repo", "repo:acme/api", Query{Repo: "acme/api"}},
		{"bad review stays text", "review:maybe", Query{Text: "review:maybe"}},
		{"bad sort stays text", "sort:random", Query{Text: "sort:random"}},
		{"unknown key stays text", "foo:bar", Query{Text: "foo:bar"}},
		{"empty value stays text", "label:", Query{Text: "label:"}},
		{
			"everything",
			"crash is:open author:priya label:ui label:bug milestone:v1 sort:comments no:assignee",
			Query{
				Text: "crash", State: "open", Author: "priya", Labels: []string{"bug", "ui"},
				Milestone: "v1", Sort: "comments", No: []string{"assignee"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Parse(tt.raw); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Parse(%q) = %+v, want %+v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestStringCanonicalOrder(t *testing.T) {
	q := Parse("crash sort:updated label:ui author:priya is:open label:bug")
	want := "is:open author:priya label:bug label:ui sort:updated crash"
	if got := q.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestStringQuotesSpaces(t *testing.T) {
	q := Query{Labels: []string{"good first issue"}}
	if got, want := q.String(), `label:"good first issue"`; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestRoundTrip(t *testing.T) {
	for _, raw := range []string{
		"",
		"fix crash",
		"is:closed author:@me label:ui label:bug milestone:v0.3 no:assignee review:approved sort:oldest login",
		`label:"good first issue" label:"help wanted" milestone:"Q4 2026"`,
		"foo:bar is:bogus",
	} {
		q := Parse(raw)
		if got := Parse(q.String()); !reflect.DeepEqual(got, q) {
			t.Errorf("round trip of %q: got %+v, want %+v", raw, got, q)
		}
	}
}

func TestWith(t *testing.T) {
	q := Parse("is:open label:bug")
	if got, want := q.With(KeyLabel, "ui").String(), "is:open label:bug label:ui"; got != want {
		t.Errorf("add label = %q, want %q", got, want)
	}
	if got, want := q.With(KeyIs, "closed").String(), "is:closed label:bug"; got != want {
		t.Errorf("replace is = %q, want %q", got, want)
	}
	if got, want := q.With(KeyLabel, "BUG").String(), "is:open label:bug"; got != want {
		t.Errorf("duplicate label = %q, want %q", got, want)
	}
	if q.String() != "is:open label:bug" {
		t.Errorf("With mutated the receiver: %q", q.String())
	}
}

func TestWithout(t *testing.T) {
	q := Parse("is:open label:bug label:ui author:priya crash")
	tests := []struct {
		key, value, want string
	}{
		{KeyLabel, "bug", "is:open author:priya label:ui crash"},
		{KeyLabel, "UI", "is:open author:priya label:bug crash"},
		{KeyAuthor, "", "is:open label:bug label:ui crash"},
		{KeyIs, "", "author:priya label:bug label:ui crash"},
		{KeyText, "", "is:open author:priya label:bug label:ui"},
	}
	for _, tt := range tests {
		if got := q.Without(tt.key, tt.value).String(); got != tt.want {
			t.Errorf("Without(%q, %q) = %q, want %q", tt.key, tt.value, got, tt.want)
		}
	}
	if q.String() != "is:open author:priya label:bug label:ui crash" {
		t.Errorf("Without mutated the receiver: %q", q.String())
	}
}

func TestHas(t *testing.T) {
	q := Parse("is:open label:bug no:milestone")
	for _, tt := range []struct {
		key, value string
		want       bool
	}{
		{KeyLabel, "BUG", true},
		{KeyLabel, "ui", false},
		{KeyIs, "open", true},
		{KeyIs, "closed", false},
		{KeyNo, "milestone", true},
		{KeyAuthor, "priya", false},
	} {
		if got := q.Has(tt.key, tt.value); got != tt.want {
			t.Errorf("Has(%q, %q) = %v, want %v", tt.key, tt.value, got, tt.want)
		}
	}
}

func TestHasFilters(t *testing.T) {
	for raw, want := range map[string]bool{
		"":                    false,
		"is:open sort:oldest": false,
		"crash":               true,
		"author:priya":        true,
		"label:bug":           true,
		"milestone:v1":        true,
		"assignee:@me":        true,
		"no:label":            true,
	} {
		if got := Parse(raw).HasFilters(); got != want {
			t.Errorf("HasFilters(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestFromValuesLegacyAliases(t *testing.T) {
	v := url.Values{
		"state":     {"closed"},
		"label":     {"bug"},
		"milestone": {"12"},
		"sort":      {"recently-updated"},
		"q":         {"crash"},
	}
	got := FromValues(v)
	want := Query{Text: "crash", State: "closed", Labels: []string{"bug"}, MilestoneID: 12, Sort: "updated"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FromValues = %+v, want %+v", got, want)
	}
}

func TestFromValuesQWins(t *testing.T) {
	v := url.Values{"q": {"is:open sort:oldest milestone:v1"}, "state": {"closed"}, "sort": {"newest"}, "milestone": {"3"}}
	got := FromValues(v)
	want := Query{State: "open", Sort: "oldest", Milestone: "v1"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FromValues = %+v, want %+v", got, want)
	}
}

func TestFromValuesIgnoresBadLegacyValues(t *testing.T) {
	v := url.Values{"state": {"nonsense"}, "milestone": {"abc"}, "sort": {"random"}}
	if got := FromValues(v); !reflect.DeepEqual(got, Query{}) {
		t.Errorf("FromValues = %+v, want zero", got)
	}
}

func TestWithInvalidReturnsReceiver(t *testing.T) {
	q := Parse("is:open label:bug")
	for _, tt := range []struct{ key, value string }{
		{KeyIs, "bogus"}, {KeyNo, "author"}, {KeyLabel, ""}, {KeyText, "foo"}, {"nope", "x"},
	} {
		if got := q.With(tt.key, tt.value); !reflect.DeepEqual(got, q) {
			t.Errorf("With(%q, %q) = %+v, want unchanged", tt.key, tt.value, got)
		}
	}
}

func TestWithStripsQuotes(t *testing.T) {
	got := Parse("crash").With(KeyLabel, `5" display`)
	want := Query{Text: "crash", Labels: []string{"5 display"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("With = %+v, want %+v", got, want)
	}
}

func TestFromValuesQLabelsWinOverLegacy(t *testing.T) {
	got := FromValues(url.Values{"q": {"label:ui"}, "label": {"bug"}})
	if want := (Query{Labels: []string{"ui"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("FromValues = %+v, want %+v", got, want)
	}
}

func TestToken(t *testing.T) {
	if got, want := Token(KeyLabel, "good first issue"), `label:"good first issue"`; got != want {
		t.Errorf("Token = %q, want %q", got, want)
	}
	if got := Parse(Token(KeyLabel, "good first issue")); !got.Has(KeyLabel, "good first issue") {
		t.Errorf("Token does not parse back: %+v", got)
	}
}

func TestUnrecognized(t *testing.T) {
	q := Parse("is:open sort:comments-desc review:maybe crash std::vector 12:30 https://x.test/a note:")
	got := q.Unrecognized()
	if len(got) != 2 {
		t.Fatalf("want 2 notices, got %q", got)
	}
	if !strings.Contains(got[0], "sort: takes newest, oldest, updated, comments") {
		t.Errorf("sort hint missing: %q", got[0])
	}
	if !strings.Contains(got[1], "review:maybe") {
		t.Errorf("review token missing: %q", got[1])
	}
	if n := Parse("is:open label:bug fix").Unrecognized(); n != nil {
		t.Errorf("valid query has notices: %q", n)
	}
}

func TestUnknownKeys(t *testing.T) {
	q := Parse("is:open bogus:value Lable:bug std::vector 12:30 https://x.test/a note: snake_case:x crash")
	want := []string{"bogus:value", "Lable:bug"}
	if got := q.UnknownKeys(); !slices.Equal(got, want) {
		t.Errorf("UnknownKeys() = %q, want %q", got, want)
	}
	if got := Parse("is:open label:bug sort:comments-desc fix").UnknownKeys(); got != nil {
		t.Errorf("known keys reported: %q", got)
	}
}

func TestAccountQualifiersRoundTrip(t *testing.T) {
	q := Parse("repo:acme/api reviewer:@me mentions:@me is:closed crash")
	want := "is:closed reviewer:@me mentions:@me repo:acme/api crash"
	if got := q.String(); got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
	if !reflect.DeepEqual(Parse(q.String()), q) {
		t.Errorf("String does not round-trip: %+v", q)
	}
	if !q.Has(KeyRepo, "ACME/api") || !q.Has(KeyReviewer, "@me") || !q.Has(KeyMentions, "@me") {
		t.Errorf("Has misses a qualifier in %+v", q)
	}
	got := q.Without(KeyRepo, "").Without(KeyReviewer, "").Without(KeyMentions, "")
	if got.Repo != "" || got.Reviewer != "" || got.Mentions != "" || !got.HasFilters() {
		t.Errorf("Without left %+v", got)
	}
	if !(Query{Repo: "a/b"}).HasFilters() {
		t.Error("repo must count as a filter")
	}
}

func TestReadinessAndInboxQualifiers(t *testing.T) {
	q := Parse("reason:mention ci:failing is:ready review:approved crash")
	want := "is:ready review:approved ci:failing reason:mention crash"
	if got := q.String(); got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
	if !reflect.DeepEqual(Parse(q.String()), q) {
		t.Errorf("String does not round-trip: %+v", q)
	}
	if !q.Has(KeyIs, "ready") || !q.Has(KeyCI, "FAILING") || !q.Has(KeyReason, "mention") {
		t.Errorf("Has misses a qualifier in %+v", q)
	}
	if got := Parse("is:unread"); got.State != "unread" || Parse("is:read").State != "read" {
		t.Errorf("is:unread and is:read must parse, got %+v", got)
	}
	if got := Parse("is:merged").OnlyStates("open", "closed"); got.State != "" || Parse("is:open").OnlyStates("open").State != "open" {
		t.Errorf("OnlyStates keeps an allowed state and clears the rest")
	}
	if got := Parse("is:saved"); got.State != "saved" {
		t.Errorf("is:saved parsed as %+v", got)
	}
	for _, bad := range []string{"ci:green", "reason:spam"} {
		if got := Parse(bad); got.Text != bad || got.HasFilters() != true {
			t.Errorf("%s should stay free text, got %+v", bad, got)
		}
	}
	got := q.Without(KeyCI, "").Without(KeyReason, "")
	if got.CI != "" || got.Reason != "" {
		t.Errorf("Without left %+v", got)
	}
	if !(Query{CI: "passing"}).HasFilters() || !(Query{Reason: "mention"}).HasFilters() {
		t.Error("ci and reason must count as filters")
	}
	if u := Parse("ci:green").Unrecognized(); len(u) != 1 || !strings.Contains(u[0], "passing") {
		t.Errorf("Unrecognized = %v", u)
	}
	if got := Parse("ci:none"); got.CI != "none" || got.String() != "ci:none" {
		t.Errorf("ci:none = %+v", got)
	}
}

func TestCloseQualifier(t *testing.T) {
	q := Parse("crash label:bug close:Not_Planned is:closed")
	if q.Close != "not_planned" {
		t.Fatalf("close parsed as %+v", q)
	}
	if got, want := q.String(), "is:closed close:not_planned label:bug crash"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	if !reflect.DeepEqual(Parse(q.String()), q) {
		t.Errorf("String does not round-trip: %+v", q)
	}
	if !q.Has(KeyClose, "not_planned") || q.Has(KeyClose, "completed") {
		t.Errorf("Has(close) wrong for %+v", q)
	}
	if got := q.Without(KeyClose, ""); got.Close != "" || got.String() != "is:closed label:bug crash" {
		t.Errorf("Without(close) = %q", got.String())
	}
	if got := Parse("is:closed").With(KeyClose, "completed").String(); got != "is:closed close:completed" {
		t.Errorf("With(close) = %q", got)
	}
	if !(Query{Close: "completed"}).HasFilters() {
		t.Error("close must count as a filter")
	}
	if got := Parse("close:x"); got.Text != "close:x" || got.Close != "" {
		t.Errorf("close:x should stay text, got %+v", got)
	}
	if u := Parse("close:x").Unrecognized(); len(u) != 1 || !strings.Contains(u[0], "not_planned") {
		t.Errorf("Unrecognized = %v", u)
	}
	if u := Parse("close:x").UnknownKeys(); u != nil {
		t.Errorf("close is a known key, got %v", u)
	}
}

func TestCategoryQualifierAndAnsweredState(t *testing.T) {
	q := Parse(`tracing sort:comments CATEGORY:"Show and tell" is:answered author:daisy`)
	if q.Category != "Show and tell" || q.State != "answered" || q.Text != "tracing" {
		t.Fatalf("parsed %+v", q)
	}
	if got, want := q.String(), `is:answered category:"Show and tell" author:daisy sort:comments tracing`; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	if !reflect.DeepEqual(Parse(q.String()), q) {
		t.Errorf("String does not round-trip: %+v", q)
	}
	if !q.Has(KeyCategory, "show AND tell") || q.Has(KeyCategory, "ideas") {
		t.Errorf("Has(category) wrong for %+v", q)
	}
	if got := q.Without(KeyCategory, ""); got.Category != "" || got.Text != "tracing" {
		t.Errorf("Without(category) = %+v", got)
	}
	if got := Parse("is:open").With(KeyCategory, "Ideas").String(); got != "is:open category:Ideas" {
		t.Errorf("With(category) = %q", got)
	}
	if !(Query{Category: "Ideas"}).HasFilters() {
		t.Error("category must count as a filter")
	}
	if u := Parse("category:x").UnknownKeys(); u != nil {
		t.Errorf("category is a known key, got %v", u)
	}
	if got := FromValues(map[string][]string{"state": {"answered"}}); got.State != "answered" {
		t.Errorf("legacy state=answered = %+v", got)
	}
}
