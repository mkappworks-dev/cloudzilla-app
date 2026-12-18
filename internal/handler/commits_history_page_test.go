package handler_test

// Integration tests: the commit history's filters and merge markers. All tests require TEST_DATABASE_DSN and skip
// otherwise.

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type historyRepo struct {
	seededRepo
	h                   http.Handler
	root, side, merge   plumbing.Hash
	lockfile, rheaFirst plumbing.Hash
}

// seedHistoryRepo writes main: a root by Rhea, Daisy's "add lockfile", a side branch merged in by Daisy, then 31 commits
// by Rhea, so author:rhea fills more than one page.
func seedHistoryRepo(t *testing.T, private bool) historyRepo {
	t.Helper()
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	r := historyRepo{seededRepo: seedOwnedRepo(t, db, private)}
	git, err := gogit.PlainInit(filepath.Join(reposRoot, r.owner.name, r.name+".git"), true)
	if err != nil {
		t.Fatalf("init bare repo: %v", err)
	}
	when := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	commit := func(who, email, msg string, parents ...plumbing.Hash) plumbing.Hash {
		when = when.Add(time.Hour)
		return testutil.WriteCommitBy(t, git.Storer, object.Signature{Name: who, Email: email, When: when}, msg, parents...)
	}
	r.root = commit("Rhea", "rhea@example.test", "initial import")
	r.lockfile = commit("Daisy K.", "daisy@example.test", "add lockfile", r.root)
	r.side = commit("Daisy K.", "daisy@example.test", "side work", r.root)
	r.merge = commit("Daisy K.", "daisy@example.test", "Merge branch 'side'", r.lockfile, r.side)
	tip := r.merge
	for i := range 31 {
		tip = commit("Rhea", "rhea@example.test", fmt.Sprintf("rhea change %02d", i), tip)
		if i == 0 {
			r.rheaFirst = tip
		}
	}
	if err := git.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName("main"), tip)); err != nil {
		t.Fatal(err)
	}
	if err := git.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, plumbing.NewBranchReferenceName("main"))); err != nil {
		t.Fatal(err)
	}
	r.h = newAPIRouterAt(t, db, reposRoot)
	return r
}

func TestCommitsPage_Filters(t *testing.T) {
	r := seedHistoryRepo(t, false)
	base := r.path + "/commits/main"
	tests := []struct {
		query        string
		want, absent []string
	}{
		{"?q=author:daisy", []string{
			">add lockfile<", ">side work<", ">Merge branch &#39;side&#39;<",
			`aria-label="Remove filter author:daisy"`, `href="` + base + `"`, "3 commits", "Clear filters",
			`id="history-author" type="text" name="author" value="daisy"`,
		}, []string{">initial import<", ">rhea change"}},
		{"?q=LOCKFILE", []string{">add lockfile<", "1 commit", `aria-label="Remove filter “LOCKFILE”"`}, []string{">side work<", "1 commits"}},
		{"?q=merges:only", []string{">Merge branch &#39;side&#39;<", `value="only" checked`}, []string{">add lockfile<"}},
		{"?q=merges:hide+author:daisy", []string{">add lockfile<", ">side work<"}, []string{">Merge branch"}},
		{"?q=since:2026-03-01+until:2026-03-01", []string{">initial import<", ">add lockfile<", `name="since" value="2026-03-01"`, `name="until" value="2026-03-01"`}, []string{">rhea change 20<"}},
		{"?q=author:rhea", []string{">rhea change 30<", "30+ commits", `href="` + base + `?page=2&amp;q=author%3Arhea"`}, []string{">rhea change 00<"}},
		{"?q=author:rhea&page=2", []string{">rhea change 00<", ">initial import<", "32 commits", `href="` + base + `?q=author%3Arhea"`}, []string{">rhea change 30<"}},
		{"?q=no+such+commit", []string{"No commits match these filters.", "0 commits"}, []string{"No commits yet"}},
		{"?q=since:march", []string{"since:march", "searched as text", "YYYY-MM-DD"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			rr := getAnonymous(r.h, base+tt.query)
			if rr.Code != http.StatusOK {
				t.Fatalf("status %d", rr.Code)
			}
			body := rr.Body.String()
			for _, w := range tt.want {
				if !strings.Contains(body, w) {
					t.Errorf("page lacks %q", w)
				}
			}
			for _, a := range tt.absent {
				if strings.Contains(body, a) {
					t.Errorf("page has %q", a)
				}
			}
		})
	}
}

// Each popover is a GET form that sends the other filters as q plus its own fields; the page answers with the
// canonical address.
func TestCommitsPage_FormsRedirectToOneQuery(t *testing.T) {
	r := seedHistoryRepo(t, false)
	base := r.path + "/commits/main"
	tests := []struct{ form, want string }{
		{"q=lockfile&author=Daisy+K.", `author:"Daisy K." lockfile`},
		{"q=author%3Adaisy&since=2026-03-01&until=", "author:daisy since:2026-03-01"},
		{"q=author%3Adaisy&since=&until=", "author:daisy"},
		{"q=author%3Adaisy+merges%3Ahide&merges=only", "author:daisy merges:only"},
		{"q=lockfile&merges=", "lockfile"},
		{"q=&author=", ""},
	}
	for _, tt := range tests {
		t.Run(tt.form, func(t *testing.T) {
			rr := getAnonymous(r.h, base+"?"+tt.form+"&page=3")
			want := base
			if tt.want != "" {
				want += "?" + url.Values{"q": {tt.want}}.Encode()
			}
			if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != want {
				t.Errorf("got %d %q, want 303 to %q", rr.Code, rr.Header().Get("Location"), want)
			}
		})
	}
}

func TestCommitsPage_MergeMarkers(t *testing.T) {
	r := seedHistoryRepo(t, false)
	for _, query := range []string{"?page=2", "?q=author:daisy"} {
		body := getAnonymous(r.h, r.path+"/commits/main"+query).Body.String()
		short := r.side.String()[:7]
		if n := strings.Count(body, `>Merge</span>`); n != 1 {
			t.Errorf("%s: %d Merge badges, want 1", query, n)
		}
		for _, want := range []string{
			`title="Merged ` + short + `">Merge</span>`,
			`merged <a href="` + r.path + `/commit/` + r.side.String() + `" class="font-mono hover:text-foreground hover:underline">` + short + `</a> at`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: page lacks %q", query, want)
			}
		}
		// The merge's second parent is linked once, from the merge's meta line.
		if n := strings.Count(body, r.path+`/commit/`+r.side.String()+`" class="font-mono hover`); n != 1 {
			t.Errorf("%s: second parent linked %d times from meta lines", query, n)
		}
	}
}

func TestCommitsPage_PrivateRepoIs404WithFilters(t *testing.T) {
	r := seedHistoryRepo(t, true)
	for _, query := range []string{"", "?q=author:daisy", "?q=lockfile&author=daisy", "?q=since:march"} {
		rr := getAnonymous(r.h, r.path+"/commits/main"+query)
		if rr.Code != http.StatusNotFound {
			t.Errorf("anonymous GET %s: status %d, want 404", query, rr.Code)
		}
	}
	if code := getVia(r.h, r.path+"/commits/main?q=author:daisy", r.owner.token); !strings.Contains(code, ">add lockfile<") {
		t.Error("owner can't filter their private repository's history")
	}
}
