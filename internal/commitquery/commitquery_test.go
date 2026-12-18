package commitquery

import (
	"reflect"
	"testing"
	"time"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func endOf(y int, m time.Month, d int) time.Time {
	return day(y, m, d).AddDate(0, 0, 1).Add(-time.Nanosecond)
}

func TestParse(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		want    Query
		invalid []string
	}{
		{"empty", "", Query{}, nil},
		{"free text", "fix   lockfile", Query{Text: "fix lockfile"}, nil},
		{"author", "author:daisy", Query{Author: "daisy"}, nil},
		{"quoted author", `author:"Daisy K."`, Query{Author: "Daisy K."}, nil},
		{"key is case-insensitive", "AUTHOR:daisy", Query{Author: "daisy"}, nil},
		{"since is the start of the day", "since:2026-03-05", Query{Since: day(2026, 3, 5)}, nil},
		{"until is the end of the day", "until:2026-03-31", Query{Until: endOf(2026, 3, 31)}, nil},
		{"merges only", "merges:only", Query{Merges: MergesOnly}, nil},
		{"merges hide, any case", "merges:HIDE", Query{Merges: MergesHide}, nil},
		{"repeated key keeps the last", "author:a author:b", Query{Author: "b"}, nil},
		{"bad date stays text", "since:march", Query{Text: "since:march"}, []string{"since:march"}},
		{"impossible date stays text", "until:2026-02-30", Query{Text: "until:2026-02-30"}, []string{"until:2026-02-30"}},
		{"bad merges stays text", "merges:maybe", Query{Text: "merges:maybe"}, []string{"merges:maybe"}},
		{"lone author stays text", "author:", Query{Text: "author:"}, []string{"author:"}},
		{"unknown key stays text, unreported", "path:docs", Query{Text: "path:docs"}, nil},
		{"colons in text are text", "std::vector 12:30", Query{Text: "std::vector 12:30"}, nil},
		{"a quoted phrase stays quoted", `"fix the lockfile" bump`, Query{Text: `"fix the lockfile" bump`}, nil},
		{"a bad date is a word beside the others", "since:march lockfile", Query{Text: "since:march lockfile"}, []string{"since:march"}},
		{"a quoted bad date stays one phrase", `since:"next week"`, Query{Text: `"since:next week"`}, []string{"since:next week"}},
		{
			"everything",
			`lockfile merges:hide until:2026-03-31 author:daisy since:2026-03-01 bump`,
			Query{Text: "lockfile bump", Author: "daisy", Since: day(2026, 3, 1), Until: endOf(2026, 3, 31), Merges: MergesHide},
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Parse(tt.raw)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Parse(%q) = %+v, want %+v", tt.raw, got, tt.want)
			}
			if inv := got.Invalid(); !reflect.DeepEqual(inv, tt.invalid) {
				t.Errorf("Parse(%q).Invalid() = %q, want %q", tt.raw, inv, tt.invalid)
			}
		})
	}
}

func TestStringCanonicalOrder(t *testing.T) {
	q := Parse(`lockfile merges:only until:2026-03-31 since:2026-03-01 author:"Daisy K."`)
	want := `author:"Daisy K." since:2026-03-01 until:2026-03-31 merges:only lockfile`
	if got := q.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestRoundTrip(t *testing.T) {
	for _, raw := range []string{
		"",
		"lockfile",
		"author:daisy",
		`author:"Daisy K."`,
		"since:2026-03-01",
		"until:2026-03-31",
		"merges:only",
		"merges:hide",
		`author:"Daisy K." since:2026-03-05 until:2026-03-05 merges:hide fix the lockfile`,
		"since:march merges:maybe",
		`"fix the lockfile" bump`,
		`since:"next week" lockfile`,
	} {
		q := Parse(raw)
		if again := Parse(q.String()); !reflect.DeepEqual(again, q) {
			t.Errorf("Parse(%q).String() = %q parses to %+v, want %+v", raw, q.String(), again, q)
		}
	}
}

func TestWithoutAndHas(t *testing.T) {
	q := Parse("author:daisy since:2026-03-01 until:2026-03-31 merges:hide lockfile")
	for _, key := range []string{KeyAuthor, KeySince, KeyUntil, KeyMerges, KeyText} {
		if !q.Has(key) {
			t.Errorf("Has(%q) = false, want true", key)
		}
		w := q.Without(key)
		if w.Has(key) {
			t.Errorf("Without(%q).Has(%q) = true", key, key)
		}
		for _, other := range []string{KeyAuthor, KeySince, KeyUntil, KeyMerges, KeyText} {
			if other != key && !w.Has(other) {
				t.Errorf("Without(%q) dropped %q", key, other)
			}
		}
	}
	if (Query{}).IsZero() != true || q.IsZero() {
		t.Errorf("IsZero wrong: empty %v, full %v", (Query{}).IsZero(), q.IsZero())
	}
}

func TestWith(t *testing.T) {
	q := Parse("author:daisy lockfile")
	if got, want := q.With(KeySince, "2026-03-01").String(), "author:daisy since:2026-03-01 lockfile"; got != want {
		t.Errorf("With since = %q, want %q", got, want)
	}
	if got, want := q.With(KeyAuthor, "Rhea Q").String(), `author:"Rhea Q" lockfile`; got != want {
		t.Errorf("With author = %q, want %q", got, want)
	}
	if got, want := q.With(KeyAuthor, "").String(), "lockfile"; got != want {
		t.Errorf("With empty author = %q, want %q", got, want)
	}
	if got, want := q.With(KeySince, "march").String(), q.String(); got != want {
		t.Errorf("With bad date = %q, want it ignored: %q", got, want)
	}
}

func TestTerms(t *testing.T) {
	for raw, want := range map[string][]string{
		"fix   Lockfile":                  {"fix", "Lockfile"},
		`"fix the lockfile" bump`:         {"fix the lockfile", "bump"},
		"author:daisy since:march deps":   {"since:march", "deps"},
		`since:"next week" merges:hide x`: {"since:next week", "x"},
	} {
		if got := Parse(raw).Terms(); !reflect.DeepEqual(got, want) {
			t.Errorf("Parse(%q).Terms() = %q, want %q", raw, got, want)
		}
	}
	if got := Parse("").Terms(); len(got) != 0 {
		t.Errorf("Parse(\"\").Terms() = %q, want none", got)
	}
}
