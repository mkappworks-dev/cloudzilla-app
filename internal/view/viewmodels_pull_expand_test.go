package view

import (
	"net/url"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func ctxLine(oldNum, newNum int) service.DiffLine {
	return service.DiffLine{Type: "ctx", OldNum: oldNum, NewNum: newNum}
}

// twoHunkFile inserts new line 11 and replaces old line 40 with new line 41 in a 51-line file.
func twoHunkFile() service.FileDiff {
	return service.FileDiff{
		OldPath: "app.go", NewPath: "app.go", NewLines: 51,
		OldBlob: plumbing.NewHash(strings.Repeat("a", 40)), NewBlob: plumbing.NewHash(strings.Repeat("b", 40)),
		Hunks: []service.DiffHunk{
			{Header: "@@ -8,6 +8,7 @@", Lines: []service.DiffLine{
				ctxLine(8, 8), ctxLine(9, 9), ctxLine(10, 10), {Type: "add", NewNum: 11}, ctxLine(11, 12), ctxLine(12, 13), ctxLine(13, 14),
			}},
			{Header: "@@ -37,7 +38,7 @@", Lines: []service.DiffLine{
				ctxLine(37, 38), ctxLine(38, 39), ctxLine(39, 40), {Type: "del", OldNum: 40}, {Type: "add", NewNum: 41}, ctxLine(41, 42), ctxLine(42, 43), ctxLine(43, 44),
			}},
		},
	}
}

func TestHunkGaps(t *testing.T) {
	f := twoHunkFile()
	for name, tc := range map[string]struct{ got, want DiffGap }{
		"above the first hunk":   {HunkGapAbove(f, 0), DiffGap{From: 1, To: 7, Delta: 0}},
		"between the hunks":      {HunkGapAbove(f, 1), DiffGap{From: 15, To: 37, Delta: 1}},
		"after the last hunk":    {GapAfterHunks(f), DiffGap{From: 45, To: 51, Delta: 1}},
		"first hunk at line one": {HunkGapAbove(service.FileDiff{NewLines: 5, NewBlob: f.NewBlob, Hunks: []service.DiffHunk{{Lines: []service.DiffLine{{Type: "add", NewNum: 1}, ctxLine(1, 2)}}}}, 0), DiffGap{From: 1}},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: got %+v, want %+v", name, tc.got, tc.want)
		}
	}

	f.NewLines = 44
	if g := GapAfterHunks(f); g.Len() != 0 {
		t.Errorf("last hunk at the end of the file: gap %+v, want empty", g)
	}
	for name, mod := range map[string]func(*service.FileDiff){
		"new file":    func(f *service.FileDiff) { f.IsNew = true },
		"binary":      func(f *service.FileDiff) { f.IsBinary = true },
		"commit diff": func(f *service.FileDiff) { f.NewLines = 0 },
	} {
		f := twoHunkFile()
		mod(&f)
		if g := HunkGapAbove(f, 1); g.Len() != 0 {
			t.Errorf("%s: gap %+v, want none", name, g)
		}
	}
}

func TestDiffGapSplit(t *testing.T) {
	g := DiffGap{From: 15, To: 50, Delta: 1}
	for _, tc := range []struct {
		dir         string
		shown, rest DiffGap
	}{
		{"up", DiffGap{31, 50, 1}, DiffGap{15, 30, 1}},
		{"down", DiffGap{15, 34, 1}, DiffGap{35, 50, 1}},
	} {
		shown, rest := g.Split(tc.dir)
		if shown != tc.shown || rest != tc.rest {
			t.Errorf("%s: got %+v / %+v, want %+v / %+v", tc.dir, shown, rest, tc.shown, tc.rest)
		}
	}
	if shown, rest := g.Split("all"); shown != g || rest.Len() != 0 {
		t.Errorf("Show all on a gap over one step expands it whole: got %+v / %+v", shown, rest)
	}
	small := DiffGap{From: 1, To: DiffExpandStep, Delta: 0}
	if shown, rest := small.Split("up"); shown != small || rest.Len() != 0 {
		t.Errorf("a gap of one step expands whole: got %+v / %+v", shown, rest)
	}
}

func TestDiffExpanderURL(t *testing.T) {
	e := DiffExpander{Endpoint: PullDiffExpandEndpoint("acme", "widgets", 7), Layout: "split", Path: "a b/c#d.go", Blob: "abc", Header: "@@ -1 +1 @@", Gap: DiffGap{3, 9, -2}}
	u, err := url.Parse(e.URL("down"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Path != "/fragments/acme/widgets/pulls/7/expand" {
		t.Errorf("path = %q", u.Path)
	}
	q := u.Query()
	for k, want := range map[string]string{"layout": "split", "path": "a b/c#d.go", "blob": "abc", "header": "@@ -1 +1 @@", "from": "3", "to": "9", "delta": "-2", "dir": "down"} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
}
