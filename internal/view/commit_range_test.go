package view

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestNewCommitRange(t *testing.T) {
	sha := func(c string) string { return strings.Repeat(c, 40) }
	commits := []service.CommitSummary{
		{FullHash: sha("d"), Parents: []string{sha("c")}},
		{FullHash: sha("c"), Parents: []string{sha("b")}},
		{FullHash: sha("b"), Parents: []string{sha("a")}},
	}
	type want struct {
		from, to          string
		gone, old, single bool
	}
	for name, tc := range map[string]struct {
		from, to string
		want     want
	}{
		"nothing asked":          {"", "", want{}},
		"base to latest":         {"", sha("d"), want{}},
		"backwards":              {sha("d"), sha("c"), want{}},
		"empty":                  {sha("c"), sha("c"), want{}},
		"first commit":           {"", sha("b"), want{to: sha("b"), old: true, single: true}},
		"middle commit":          {sha("b"), sha("c"), want{from: sha("b"), to: sha("c"), old: true, single: true}},
		"latest commit":          {sha("c"), sha("d"), want{from: sha("c"), to: sha("d"), single: true}},
		"up to the middle":       {"", sha("c"), want{to: sha("c"), old: true}},
		"everything after first": {sha("b"), "", want{from: sha("b"), to: sha("d")}},
		"short":                  {"bbbbbbb", "ccccccc", want{from: sha("b"), to: sha("c"), old: true, single: true}},
		"too short":              {"", "ccc", want{gone: true}},
		"rewritten":              {"", sha("e"), want{gone: true}},
		"rewritten start":        {sha("e"), sha("d"), want{gone: true}},
	} {
		r := NewCommitRange(commits, tc.from, tc.to)
		if got := (want{r.From, r.To, r.Gone, r.Old(), r.Single()}); got != tc.want {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
	}
	if r := NewCommitRange(nil, "", sha("a")); r.Active() || r.Old() || r.Single() {
		t.Errorf("no commits: %+v", r)
	}
}
