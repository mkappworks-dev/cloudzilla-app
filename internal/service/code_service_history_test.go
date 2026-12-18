package service

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/commitquery"
	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

// historyFixture is a bare repository o/r.git under root whose main is built by the commit calls.
type historyFixture struct {
	t     *testing.T
	root  string
	repo  *gogit.Repository
	names map[plumbing.Hash]string
}

func newHistoryFixture(t *testing.T) *historyFixture {
	t.Helper()
	root := t.TempDir()
	repo, err := gogit.PlainInit(filepath.Join(root, "o", "r.git"), true)
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	return &historyFixture{t: t, root: root, repo: repo, names: map[plumbing.Hash]string{}}
}

func (f *historyFixture) commit(name, author string, authored, committed time.Time, msg string, parents ...plumbing.Hash) plumbing.Hash {
	f.t.Helper()
	tree := f.write(&object.Tree{})
	authorName, email, _ := cutAuthor(author)
	c := &object.Commit{
		Author:       object.Signature{Name: authorName, Email: email, When: authored},
		Committer:    object.Signature{Name: authorName, Email: email, When: committed},
		Message:      msg,
		TreeHash:     tree,
		ParentHashes: parents,
	}
	h := f.write(c)
	f.names[h] = name
	return h
}

func cutAuthor(s string) (name, email string, ok bool) {
	i := len(s) - 1
	for i >= 0 && s[i] != '<' {
		i--
	}
	if i < 0 {
		return s, "", false
	}
	return s[:i-1], s[i+1 : len(s)-1], true
}

func (f *historyFixture) write(o interface {
	Encode(plumbing.EncodedObject) error
}) plumbing.Hash {
	f.t.Helper()
	obj := f.repo.Storer.NewEncodedObject()
	if err := o.Encode(obj); err != nil {
		f.t.Fatalf("encode: %v", err)
	}
	h, err := f.repo.Storer.SetEncodedObject(obj)
	if err != nil {
		f.t.Fatalf("store: %v", err)
	}
	return h
}

func (f *historyFixture) setMain(tip plumbing.Hash) {
	f.t.Helper()
	if err := f.repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName("main"), tip)); err != nil {
		f.t.Fatalf("set main: %v", err)
	}
	if err := f.repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, plumbing.NewBranchReferenceName("main"))); err != nil {
		f.t.Fatalf("set HEAD: %v", err)
	}
}

func (f *historyFixture) service() *CodeService {
	return NewCodeService(czconfig.GitConfig{ReposRoot: f.root})
}

func (f *historyFixture) namesOf(log *FilteredCommitLog) []string {
	var out []string
	for _, c := range log.Commits {
		out = append(out, f.names[plumbing.NewHash(c.FullHash)])
	}
	return out
}

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

const (
	histDaisy  = "Daisy K. <daisy@example.test>"
	histRhea   = "Rhea <rhea@example.test>"
	histMalith = "Malith <malith@corp.test>"
)

// historyShapes is main with a side branch merged in, commits on both edges of March 2026, and c5 amended: authored in
// February, committed in March.
func historyShapes(t *testing.T) *historyFixture {
	f := newHistoryFixture(t)
	same := func(name, who, when, msg string, parents ...plumbing.Hash) plumbing.Hash {
		return f.commit(name, who, at(when), at(when), msg, parents...)
	}
	c1 := same("c1", histRhea, "2026-02-10T12:00:00Z", "initial import")
	c2 := same("c2", histDaisy, "2026-02-28T23:59:59Z", "add lockfile", c1)
	c3 := same("c3", histMalith, "2026-03-01T00:00:00Z", "fix: bump Lockfile deps\n\nAlso pins the toolchain.", c2)
	s1 := same("s1", histDaisy, "2026-03-10T10:00:00Z", "feat: side work\n\nTouches the LOCKFILE? no.", c3)
	c4 := same("c4", histRhea, "2026-03-12T08:00:00Z", "docs: readme", c3)
	m1 := same("m1", histDaisy, "2026-03-15T09:00:00Z", "Merge branch 'side'", c4, s1)
	c5 := f.commit("c5", histDaisy, at("2026-02-20T15:00:00Z"), at("2026-03-20T15:00:00Z"), "fix: amended lockfile tweak", m1)
	c6 := same("c6", histMalith, "2026-03-31T23:59:59Z", "chore: end of march", c5)
	c7 := same("c7", histDaisy, "2026-04-01T00:00:00Z", "chore: start of april", c6)
	f.setMain(c7)
	return f
}

// The expectations are git log -i --all-match --author --grep (one per word) --since --until on the same history, except that since and until
// compare the author date where git compares the committer date: only c5 differs, and it is listed under the author
// date's answer.
func TestFilterCommits_MatchesGitLog(t *testing.T) {
	f := historyShapes(t)
	tests := []struct {
		q    string
		want []string
	}{
		{"author:daisy", []string{"c7", "c5", "m1", "s1", "c2"}},
		{"author:DAISY@EXAMPLE", []string{"c7", "c5", "m1", "s1", "c2"}},
		{"author:corp.test", []string{"c6", "c3"}},
		{"lockfile", []string{"c5", "s1", "c3", "c2"}},
		{"pins the toolchain", []string{"c3"}},
		{"toolchain PINS", []string{"c3"}},
		{`"pins the toolchain"`, []string{"c3"}},
		{`"toolchain pins"`, nil},
		{"lockfile fix", []string{"c5", "c3"}},
		{"since:2026-03-01 until:2026-03-31", []string{"c6", "m1", "c4", "s1", "c3"}},
		{"since:2026-03-01 until:2026-03-01", []string{"c3"}},
		{"until:2026-02-28", []string{"c5", "c2", "c1"}},
		{"since:2026-04-01", []string{"c7"}},
		{"merges:only", []string{"m1"}},
		{"merges:hide", []string{"c7", "c6", "c5", "c4", "s1", "c3", "c2", "c1"}},
		{"author:daisy since:2026-02-15 lockfile", []string{"c5", "s1", "c2"}},
		{"nothing matches this", nil},
	}
	for _, tt := range tests {
		t.Run(tt.q, func(t *testing.T) {
			log, err := f.service().FilterCommits(context.Background(), "o", "r", "main", commitquery.Parse(tt.q), 1, 30)
			if err != nil {
				t.Fatal(err)
			}
			if got := f.namesOf(log); !slices.Equal(got, tt.want) {
				t.Errorf("FilterCommits(%q) = %v, want %v", tt.q, got, tt.want)
			}
			if log.Truncated || log.HasMore || log.NextPage != 0 || log.Ref != "main" {
				t.Errorf("FilterCommits(%q) Truncated=%v HasMore=%v NextPage=%d Ref=%q", tt.q, log.Truncated, log.HasMore, log.NextPage, log.Ref)
			}
		})
	}
}

func TestFilterCommits_MergeParents(t *testing.T) {
	f := historyShapes(t)
	log, err := f.service().FilterCommits(context.Background(), "o", "r", "main", commitquery.Parse("merges:only"), 1, 30)
	if err != nil || len(log.Commits) != 1 {
		t.Fatalf("FilterCommits = %+v, %v", log, err)
	}
	m := log.Commits[0]
	if !m.IsMerge() || len(m.Parents) != 2 || f.names[plumbing.NewHash(m.Parents[1])] != "s1" {
		t.Errorf("merge summary Parents = %v, IsMerge = %v", m.Parents, m.IsMerge())
	}
	all, err := f.service().GetCommits(context.Background(), "o", "r", "main", 1, 30)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range all.Commits {
		name := f.names[plumbing.NewHash(c.FullHash)]
		if c.IsMerge() != (name == "m1") {
			t.Errorf("%s IsMerge = %v", name, c.IsMerge())
		}
		if name == "c1" && len(c.Parents) != 0 {
			t.Errorf("root commit Parents = %v", c.Parents)
		}
	}
}

// lineHistory is n commits on main, a day apart and ending at end, each authored by authorOf(i) with message msgOf(i).
func lineHistory(t *testing.T, n int, end time.Time, authorOf func(int) string, msgOf func(int) string) *historyFixture {
	f := newHistoryFixture(t)
	var parent []plumbing.Hash
	var tip plumbing.Hash
	for i := range n {
		when := end.AddDate(0, 0, i-n+1)
		tip = f.commit(fmt.Sprint(i), authorOf(i), when, when, msgOf(i), parent...)
		parent = []plumbing.Hash{tip}
	}
	f.setMain(tip)
	return f
}

func always(s string) func(int) string { return func(int) string { return s } }

func TestFilterCommits_StopsAtTheCap(t *testing.T) {
	f := lineHistory(t, 300, at("2026-06-01T12:00:00Z"), always(histRhea), func(i int) string { return fmt.Sprintf("commit %d", i) })
	repo, tip := f.repo, f.tipCommit()
	res, err := filterLog(context.Background(), repo, tip, commitquery.Parse("matches nothing"), 1, 30, historyScan{commits: 100, budget: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if !res.truncated || res.scanned != 100 || len(res.commits) != 0 {
		t.Errorf("scan = truncated %v, scanned %d, %d commits; want true, 100, 0", res.truncated, res.scanned, len(res.commits))
	}
	// A history exactly the cap's length ends on its own, so nothing was left unsearched.
	f = lineHistory(t, 100, at("2026-06-01T12:00:00Z"), always(histRhea), always("commit"))
	res, err = filterLog(context.Background(), f.repo, f.tipCommit(), commitquery.Parse("matches nothing"), 1, 30, historyScan{commits: 100, budget: time.Minute})
	if err != nil || res.truncated || res.scanned != 100 {
		t.Errorf("exact-cap scan = truncated %v, scanned %d, err %v; want false, 100, nil", res.truncated, res.scanned, err)
	}
}

func TestFilterCommits_StopsAtTheBudget(t *testing.T) {
	f := lineHistory(t, 50, at("2026-06-01T12:00:00Z"), always(histRhea), always("commit"))
	res, err := filterLog(context.Background(), f.repo, f.tipCommit(), commitquery.Parse("nothing"), 1, 30, historyScan{commits: 10_000, budget: time.Nanosecond})
	if err != nil || !res.truncated || res.scanned >= 50 {
		t.Errorf("scan = truncated %v, scanned %d, err %v; want a truncated partial scan", res.truncated, res.scanned, err)
	}
}

func TestFilterCommits_RecentWindowStopsEarly(t *testing.T) {
	f := lineHistory(t, 2000, at("2026-06-30T12:00:00Z"), always(histRhea), always("commit"))
	log, err := f.service().FilterCommits(context.Background(), "o", "r", "main", commitquery.Parse("since:2026-06-01"), 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(log.Commits) != 30 || log.Truncated {
		t.Errorf("got %d commits, truncated %v; want 30, false", len(log.Commits), log.Truncated)
	}
	if log.Scanned > 30+rangeWalkSlop {
		t.Errorf("Scanned = %d, want at most %d", log.Scanned, 30+rangeWalkSlop)
	}
}

// A rebased run of commits authored long ago but committed today sits at the tip: their author dates are older than
// since, yet the walk must read past them to the in-window commits below.
func TestFilterCommits_SinceReadsPastRebasedCommits(t *testing.T) {
	f := newHistoryFixture(t)
	base := f.commit("in-window", histRhea, at("2026-06-10T00:00:00Z"), at("2026-06-10T00:00:00Z"), "in window")
	tip := base
	for i := range 2 * rangeWalkSlop {
		committed := at("2026-06-20T00:00:00Z").Add(time.Duration(i) * time.Minute)
		tip = f.commit(fmt.Sprint("rebased", i), histDaisy, at("2025-01-01T00:00:00Z"), committed, "old work", tip)
	}
	f.setMain(tip)
	log, err := f.service().FilterCommits(context.Background(), "o", "r", "main", commitquery.Parse("since:2026-06-01"), 1, 30)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.namesOf(log); !slices.Equal(got, []string{"in-window"}) {
		t.Errorf("FilterCommits = %v, want [in-window]", got)
	}
}

func TestFilterCommits_Paging(t *testing.T) {
	// Every third commit is Daisy's: 100 of 300.
	f := lineHistory(t, 300, at("2026-06-01T12:00:00Z"), func(i int) string {
		if i%3 == 0 {
			return histDaisy
		}
		return histRhea
	}, always("commit"))
	svc := f.service()
	q := commitquery.Parse("author:daisy")
	var seen []string
	for page := 1; ; page++ {
		log, err := svc.FilterCommits(context.Background(), "o", "r", "main", q, page, 30)
		if err != nil {
			t.Fatal(err)
		}
		if log.Truncated {
			t.Fatalf("page %d Truncated", page)
		}
		seen = append(seen, f.namesOf(log)...)
		if log.Page != page || log.PrevPage != page-1 {
			t.Errorf("page %d: Page %d PrevPage %d", page, log.Page, log.PrevPage)
		}
		if !log.HasMore {
			if page != 4 || len(log.Commits) != 10 {
				t.Errorf("last page = %d with %d commits; want 4 with 10", page, len(log.Commits))
			}
			break
		}
		if log.NextPage != page+1 || len(log.Commits) != 30 {
			t.Errorf("page %d: NextPage %d, %d commits", page, log.NextPage, len(log.Commits))
		}
	}
	var want []string
	for i := 297; i >= 0; i -= 3 {
		want = append(want, fmt.Sprint(i))
	}
	if !slices.Equal(seen, want) {
		t.Errorf("pages = %v\nwant %v", seen, want)
	}
}

// With a cap of 100 and every commit a match, page 3 (matches 61-90, plus one to see a next page) fits under the cap;
// page 4 needs 91-120 and is cut at the cap.
func TestFilterCommits_PagingAgainstTheCap(t *testing.T) {
	f := lineHistory(t, 300, at("2026-06-01T12:00:00Z"), always(histDaisy), always("commit"))
	scan := historyScan{commits: 100, budget: time.Minute}
	q := commitquery.Parse("author:daisy")
	res, err := filterLog(context.Background(), f.repo, f.tipCommit(), q, 3, 30, scan)
	if err != nil || res.truncated || !res.hasMore || len(res.commits) != 30 {
		t.Errorf("page 3 = truncated %v, hasMore %v, %d commits, err %v", res.truncated, res.hasMore, len(res.commits), err)
	}
	res, err = filterLog(context.Background(), f.repo, f.tipCommit(), q, 4, 30, scan)
	if err != nil || !res.truncated || res.hasMore || len(res.commits) != 10 {
		t.Errorf("page 4 = truncated %v, hasMore %v, %d commits, err %v", res.truncated, res.hasMore, len(res.commits), err)
	}
}

func TestFilterCommits_UnknownRef(t *testing.T) {
	f := historyShapes(t)
	if _, err := f.service().FilterCommits(context.Background(), "o", "r", "nope", commitquery.Parse("x"), 1, 30); err == nil {
		t.Error("FilterCommits on an unknown ref: nil error")
	}
}

func (f *historyFixture) tipCommit() *object.Commit {
	f.t.Helper()
	ref, err := f.repo.Reference(plumbing.NewBranchReferenceName("main"), true)
	if err != nil {
		f.t.Fatal(err)
	}
	c, err := f.repo.CommitObject(ref.Hash())
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

func TestFilterCommits_AnInvalidQualifierIsOneMoreWord(t *testing.T) {
	f := newHistoryFixture(t)
	c1 := f.commit("c1", histRhea, at("2026-03-01T10:00:00Z"), at("2026-03-01T10:00:00Z"), "bump the lockfile")
	c2 := f.commit("c2", histRhea, at("2026-03-02T10:00:00Z"), at("2026-03-02T10:00:00Z"), "pin since:march in the lockfile", c1)
	c3 := f.commit("c3", histRhea, at("2026-03-03T10:00:00Z"), at("2026-03-03T10:00:00Z"), "note since:march", c2)
	f.setMain(c3)

	log, err := f.service().FilterCommits(context.Background(), "o", "r", "main", commitquery.Parse("since:march lockfile"), 1, 30)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.namesOf(log); !slices.Equal(got, []string{"c2"}) {
		t.Errorf("since:march lockfile = %v, want [c2]", got)
	}
}
