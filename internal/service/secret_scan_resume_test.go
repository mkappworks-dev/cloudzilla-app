package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func testKey(n int) string {
	const digits = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	key := []byte("AKIAJQZX5WV7NAAAAAAA")
	for i := len(key) - 1; n > 0; i-- {
		key[i] = digits[n%len(digits)]
		n /= len(digits)
	}
	return string(key)
}

// commitAt takes paths with directories, unlike commitFiles.
func commitAt(t *testing.T, st storage.Storer, when int64, files map[string]string, parents ...plumbing.Hash) plumbing.Hash {
	t.Helper()
	sig := object.Signature{Name: "T", Email: "t@example.com", When: time.Unix(when, 0).UTC()}
	return putObject(t, st, &object.Commit{Author: sig, Committer: sig, Message: "c", TreeHash: treeOf(t, st, files), ParentHashes: parents})
}

func treeOf(t *testing.T, st storage.Storer, files map[string]string) plumbing.Hash {
	t.Helper()
	tree := &object.Tree{}
	dirs := map[string]map[string]string{}
	for path, content := range files {
		dir, rest := filepath.Split(path)
		if dir == "" {
			tree.Entries = append(tree.Entries, object.TreeEntry{Name: rest, Mode: filemode.Regular, Hash: putBlob(t, st, content)})
			continue
		}
		dir = filepath.Clean(dir)
		if dirs[dir] == nil {
			dirs[dir] = map[string]string{}
		}
		dirs[dir][rest] = content
	}
	for dir, inner := range dirs {
		tree.Entries = append(tree.Entries, object.TreeEntry{Name: dir, Mode: filemode.Dir, Hash: treeOf(t, st, inner)})
	}
	sortEntries(tree.Entries)
	return putObject(t, st, tree)
}

func sortEntries(entries []object.TreeEntry) {
	for i := range entries {
		for j := i; j > 0 && treeOrder(entries[j]) < treeOrder(entries[j-1]); j-- {
			entries[j], entries[j-1] = entries[j-1], entries[j]
		}
	}
}

// scanInRuns scans until the end of the history, storing the progress in between as the database would.
func (f *scanFixture) scanInRuns(t *testing.T, st storage.Storer, most int, between func(run int)) (runs int, last *historyWalk) {
	t.Helper()
	var p model.SecretScanProgress
	for runs = 1; ; runs++ {
		w, err := f.svc.scanHistory(context.Background(), f.repo, st, p, nil)
		if err != nil {
			t.Fatal(err)
		}
		if w.next == nil {
			return runs, w
		}
		if runs >= most {
			t.Fatalf("still at %+v after %d runs", w.next, runs)
		}
		stored, err := json.Marshal(w.progress())
		if err != nil {
			t.Fatal(err)
		}
		p = model.SecretScanProgress{}
		if err := json.Unmarshal(stored, &p); err != nil {
			t.Fatal(err)
		}
		if between != nil {
			between(runs)
		}
	}
}

func (f *scanFixture) hasAlert(t *testing.T, value string) bool {
	t.Helper()
	var found bool
	if err := f.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM secret_scan_alerts WHERE repo_id = $1 AND secret_hash = $2)`,
		f.repo.ID, secretscan.Hash(f.repo.ID, value)).Scan(&found); err != nil {
		t.Fatal(err)
	}
	return found
}

func TestHistoryScan_GoesOnWhereItStopped(t *testing.T) {
	for name, limits := range map[string]config.SecretScanningConfig{
		"files": {BackfillTimeout: time.Minute, BackfillMaxBlobs: 2},
		"time":  {BackfillTimeout: time.Nanosecond, BackfillMaxBlobs: 1000},
	} {
		t.Run(name, func(t *testing.T) {
			f := newScanFixture(t, limits)
			st := memory.NewStorage()
			first := map[string]string{}
			for i := range 12 {
				first[fmt.Sprintf("d%d/f%d", i/4, i)] = testKey(i + 1)
			}
			tip := commitAt(t, st, 1, first)
			for i := range 12 {
				tip = commitAt(t, st, int64(i+2), map[string]string{"a": testKey(100 + i), "deep/er/b": testKey(200 + i)}, tip)
			}
			setRef(t, st, "refs/heads/main", tip)

			runs, w := f.scanInRuns(t, st, 40, nil)
			if runs < 18 || w.incomplete {
				t.Errorf("runs = %d, incomplete = %v", runs, w.incomplete)
			}
			if _, total, _ := f.alerts.List(context.Background(), FullView(f.repo), "", "", 1); total != 36 {
				t.Errorf("%d alerts, want 36", total)
			}
			if again, err := f.svc.scanHistory(context.Background(), f.repo, st, model.SecretScanProgress{}, nil); err != nil || len(again.opened) != 0 {
				t.Errorf("a second scan opened %d alerts, err = %v", len(again.opened), err)
			}
		})
	}
}

// Whatever happens to the refs between runs, a secret that they held at the start and still hold at the end is found.
func TestHistoryScan_RefsThatMoveBetweenRuns(t *testing.T) {
	testutil.Parallel(t)
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			rnd := rand.New(rand.NewPCG(seed, 1))
			f := newScanFixture(t, config.SecretScanningConfig{BackfillTimeout: time.Minute, BackfillMaxBlobs: 1 + rnd.IntN(6)})
			if seed%2 == 1 {
				rs, err := secretscan.NewRuleset(nil, nil, []secretscan.PathMode{{Glob: "**/off/**", Mode: secretscan.Off}})
				if err != nil {
					t.Fatal(err)
				}
				f.svc.WithRules(fixedRules{rs})
			}
			st := memory.NewStorage()
			var commits []plumbing.Hash
			parents := map[plumbing.Hash][]plumbing.Hash{}
			trees := map[plumbing.Hash]map[string]string{}
			grow := func() plumbing.Hash {
				files := map[string]string{}
				var from []plumbing.Hash
				for range rnd.IntN(3) {
					if len(commits) > 0 {
						p := commits[len(commits)-1-rnd.IntN(min(len(commits), 6))]
						from = append(from, p)
						for path, content := range trees[p] {
							files[path] = content
						}
					}
				}
				for range 1 + rnd.IntN(3) {
					path := fmt.Sprintf("d%d/f%d", rnd.IntN(3), rnd.IntN(4))
					if rnd.IntN(3) == 0 {
						path = fmt.Sprintf("d%d/e%d/f%d", rnd.IntN(3), rnd.IntN(2), rnd.IntN(3))
					}
					files[path] = testKey(1 + rnd.IntN(60))
				}
				c := commitAt(t, st, int64(rnd.IntN(50)), files, from...)
				commits, parents[c], trees[c] = append(commits, c), from, files
				return c
			}
			for range 40 {
				grow()
			}
			branch := func() string { return fmt.Sprintf("refs/heads/b%d", rnd.IntN(5)) }
			for range 6 {
				setRef(t, st, branch(), commits[rnd.IntN(len(commits))])
			}
			held := func() map[plumbing.Hash]bool {
				out := map[plumbing.Hash]bool{}
				var add func(plumbing.Hash)
				add = func(h plumbing.Hash) {
					if !out[h] {
						out[h] = true
						for _, p := range parents[h] {
							add(p)
						}
					}
				}
				refs, _ := st.IterReferences()
				_ = refs.ForEach(func(r *plumbing.Reference) error { add(r.Hash()); return nil })
				return out
			}
			always := held()
			f.scanInRuns(t, st, 1000, func(int) {
				if name := branch(); rnd.IntN(3) == 0 {
					_ = st.RemoveReference(plumbing.ReferenceName(name))
				} else if rnd.IntN(2) == 0 {
					setRef(t, st, name, commits[rnd.IntN(len(commits))])
				} else {
					setRef(t, st, name, grow())
				}
				now := held()
				for h := range always {
					if !now[h] {
						delete(always, h)
					}
				}
			})
			for h := range always {
				for path, value := range trees[h] {
					if !f.hasAlert(t, value) {
						t.Errorf("no alert for %s at %s of %s", value, path, h)
					}
				}
			}
		})
	}
}

func TestHistoryScan_MergeOnlyContentAndMissingParents(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	st := memory.NewStorage()
	left := commitAt(t, st, 2, map[string]string{"a": "x", "l": "l"}, plumbing.NewHash("1234567890123456789012345678901234567890"))
	right := commitAt(t, st, 3, map[string]string{"a": "y", "r": testKey(1)})
	merge := commitAt(t, st, 1, map[string]string{"a": testKey(2), "l": "l", "r": testKey(1)}, left, right)
	setRef(t, st, "refs/heads/main", merge)
	w, err := f.svc.scanHistory(context.Background(), f.repo, st, model.SecretScanProgress{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if w.incomplete || !f.hasAlert(t, testKey(1)) || !f.hasAlert(t, testKey(2)) {
		t.Errorf("incomplete = %v, or a secret is missing", w.incomplete)
	}
}

func TestHistoryScan_WhatCannotBeReadMakesItIncomplete(t *testing.T) {
	testutil.Parallel(t)
	commit := func(t *testing.T, st storage.Storer, tree plumbing.Hash) plumbing.Hash {
		sig := object.Signature{Name: "T", Email: "t@example.com", When: time.Unix(1, 0).UTC()}
		return putObject(t, st, &object.Commit{Author: sig, Committer: sig, Message: "c", TreeHash: tree})
	}
	tagOf := func(t *testing.T, st storage.Storer, target plumbing.Hash, kind plumbing.ObjectType) plumbing.Hash {
		return putObject(t, st, &object.Tag{Name: "v", Message: "v", Target: target, TargetType: kind})
	}
	missing := plumbing.NewHash("1234567890123456789012345678901234567890")
	for name, tc := range map[string]struct {
		tip        func(t *testing.T, st storage.Storer) plumbing.Hash
		incomplete bool
	}{
		"blob": {func(t *testing.T, st storage.Storer) plumbing.Hash {
			return commit(t, st, putObject(t, st, &object.Tree{Entries: []object.TreeEntry{{Name: "a", Mode: filemode.Regular, Hash: missing}}}))
		}, true},
		"tree": {func(t *testing.T, st storage.Storer) plumbing.Hash { return commit(t, st, missing) }, true},
		"tip":  {func(*testing.T, storage.Storer) plumbing.Hash { return missing }, true},
		"tag target": {func(t *testing.T, st storage.Storer) plumbing.Hash {
			return tagOf(t, st, missing, plumbing.CommitObject)
		}, true},
		"tags nested too deep": {func(t *testing.T, st storage.Storer) plumbing.Hash {
			h := tagOf(t, st, commit(t, st, emptyTree), plumbing.CommitObject)
			for range maxTagDepth {
				h = tagOf(t, st, h, plumbing.TagObject)
			}
			return h
		}, true},
		"empty tree": {func(t *testing.T, st storage.Storer) plumbing.Hash { return commit(t, st, emptyTree) }, false},
		"tag of a blob": {func(t *testing.T, st storage.Storer) plumbing.Hash {
			return tagOf(t, st, putBlob(t, st, "x"), plumbing.BlobObject)
		}, false},
		"large blob": {func(t *testing.T, st storage.Storer) plumbing.Hash {
			return commitAt(t, st, 1, map[string]string{"a": strings.Repeat("x", defaultScanCfg.MaxBlobBytes+1)})
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newScanFixture(t, defaultScanCfg)
			st := onDisk(t, f)
			setRef(t, st, "refs/heads/a", tc.tip(t, st))
			nested := tagOf(t, st, tagOf(t, st, commitAt(t, st, 2, map[string]string{"k": testKey(1)}), plumbing.CommitObject), plumbing.TagObject)
			setRef(t, st, "refs/tags/b", nested)
			f.svc.runClaim(context.Background(), f.claim(t))
			if s := f.state(t); s.State != "done" || s.Incomplete != tc.incomplete || !f.hasAlert(t, testKey(1)) {
				t.Errorf("state = %+v, want incomplete %v and the readable key found", s, tc.incomplete)
			}
		})
	}
}

func TestHistoryScan_GivesUpOnACommitWithTooManyDirectories(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	rs, err := secretscan.NewRuleset(nil, nil, []secretscan.PathMode{{Glob: "**/test/**", Mode: secretscan.Off}})
	if err != nil {
		t.Fatal(err)
	}
	f.svc.WithRules(fixedRules{rs})
	st := memory.NewStorage()
	bomb := treeBomb(t, st)
	setRef(t, st, "refs/heads/bomb", bomb)
	setRef(t, st, "refs/heads/main", commitAt(t, st, 5, map[string]string{"a": testKey(1)}))
	c, err := object.GetCommit(st, bomb)
	if err != nil {
		t.Fatal(err)
	}
	from := model.SecretScanProgress{Next: &model.SecretScanPosition{Time: c.Committer.When.Unix(), Commit: bomb.String(), Entries: []int{3}, Visits: maxCommitVisits - 100}}
	w, err := f.svc.scanHistory(context.Background(), f.repo, st, from, nil)
	if err != nil || w.next != nil || !w.incomplete || !f.hasAlert(t, testKey(1)) {
		t.Errorf("err = %v, next = %+v, incomplete = %v, alert = %v", err, w.next, w.incomplete, f.hasAlert(t, testKey(1)))
	}
}

func onDisk(t *testing.T, f *scanFixture) storage.Storer {
	t.Helper()
	root := t.TempDir()
	f.svc.git.ReposRoot = root
	git, err := gogit.PlainInit(filepath.Join(root, f.repo.OwnerName, f.repo.Name+".git"), true)
	if err != nil {
		t.Fatal(err)
	}
	return git.Storer
}

func (f *scanFixture) claim(t *testing.T) store.SecretScanClaim {
	t.Helper()
	c, ok, err := f.stores.SecretScan.Claim(context.Background(), time.Minute)
	if err != nil || !ok {
		t.Fatalf("claim: ok = %v, err = %v", ok, err)
	}
	return c
}

func (f *scanFixture) state(t *testing.T) model.SecretHistoryScan {
	t.Helper()
	s, err := f.svc.HistoryScan(context.Background(), f.repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type resolverFunc func() (TokenOutcome, error)

func (r resolverFunc) ResolveToken(context.Context, *model.Repository, string) (TokenOutcome, error) {
	return r()
}

const lookalikeToken = "TOKEN=czp_" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef\n"

func TestHistoryScan_AShutdownKeepsThePlaceAndTheNotice(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	st := onDisk(t, f)
	first := commitAt(t, st, 1, map[string]string{"a": testKey(1)})
	second := commitAt(t, st, 2, map[string]string{"b": lookalikeToken}, first)
	setRef(t, st, "refs/heads/main", commitAt(t, st, 3, map[string]string{"c": testKey(2)}, second))
	ctx, stop := context.WithCancel(context.Background())
	f.svc.WithTokenResolver(resolverFunc(func() (TokenOutcome, error) { stop(); return TokenUnknown, ctx.Err() }))
	f.svc.runClaim(ctx, f.claim(t))

	if s := f.state(t); s.State != "running" || len(f.notes.counts) != 1 {
		t.Fatalf("after the shutdown: %+v, notices = %v", s, f.notes.counts)
	}
	f.svc.WithTokenResolver(tokenOutcomes{TokenUnknown})
	c := f.claim(t)
	if c.Progress.Next == nil || c.Progress.Next.Commit != second.String() || c.Progress.Next.Failures != 0 {
		t.Fatalf("goes on at %+v, want commit %s", c.Progress.Next, second)
	}
	f.svc.runClaim(context.Background(), c)
	if s := f.state(t); s.State != "done" || s.Incomplete || !f.hasAlert(t, testKey(2)) {
		t.Errorf("at the end: %+v", s)
	}
}

func TestHistoryScan_ACrashKeepsWhatWasSaved(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	st := onDisk(t, f)
	first := commitAt(t, st, 1, map[string]string{"a": testKey(1)})
	second := commitAt(t, st, 2, map[string]string{"b": testKey(2)}, first)
	setRef(t, st, "refs/heads/main", second)
	f.svc.saveEvery = 0
	c := f.claim(t)
	saves := 0
	_, _ = f.svc.scanRepo(context.Background(), f.repo, c.Progress, func(p model.SecretScanProgress) error {
		if saves++; p.Next != nil && p.Next.Commit == second.String() {
			return errors.Join(errors.New("crash"), f.stores.SecretScan.Save(context.Background(), c, p, time.Minute))
		}
		return f.stores.SecretScan.Save(context.Background(), c, p, time.Minute)
	})
	if _, ok, _ := f.stores.SecretScan.Claim(context.Background(), time.Minute); ok {
		t.Fatal("claimed before the lease ran out")
	}
	testutil.Exec(t, f.db, `UPDATE repo_secret_scans SET lease_until = NOW() - INTERVAL '1 second'`)
	if c := f.claim(t); c.Progress.Next == nil || c.Progress.Next.Commit != second.String() {
		t.Errorf("goes on at %+v after %d saves, want commit %s", c.Progress.Next, saves, second)
	}
}

func TestHistoryScan_StopsAtWhatItMayRemember(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	f.svc.maxRemembered = 5
	st := memory.NewStorage()
	first := map[string]string{}
	for i := range 12 {
		first[fmt.Sprintf("d%d/f%d", i/4, i)] = testKey(i + 1)
	}
	tip := commitAt(t, st, 2, map[string]string{"d0/f0": testKey(50), "b": testKey(51)}, commitAt(t, st, 1, first))
	setRef(t, st, "refs/heads/main", tip)

	var p model.SecretScanProgress
	runs := 0
	for ; runs == 0 || p.Next != nil; runs++ {
		w, err := f.svc.scanHistory(context.Background(), f.repo, st, p, nil)
		if err != nil || runs > 20 {
			t.Fatalf("run %d: %v", runs, err)
		}
		// The commit and the folders on the way to its first entry are read before a run may stop.
		if n := len(w.trees) + len(w.diffs) + len(w.blobs); n > 5+2 {
			t.Errorf("run %d remembered %d", runs, n)
		}
		p = w.progress()
	}
	if _, total, _ := f.alerts.List(context.Background(), FullView(f.repo), "", "", 1); total != 14 || p.Incomplete || runs < 3 {
		t.Errorf("%d alerts after %d runs, want 14; incomplete = %v", total, runs, p.Incomplete)
	}
}

func TestHistoryScan_LeavesOutFoldersPastWhatMayBeOpen(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	st := memory.NewStorage()
	setRef(t, st, "refs/heads/main", commitAt(t, st, 1, map[string]string{"a/far": testKey(1), "near": testKey(2)}))
	f.svc.maxOpenBytes = 50
	w, err := f.svc.scanHistory(context.Background(), f.repo, st, model.SecretScanProgress{}, nil)
	if err != nil || !w.incomplete || w.openBytes != 0 || f.hasAlert(t, testKey(1)) || !f.hasAlert(t, testKey(2)) {
		t.Errorf("err = %v, incomplete = %v, still open = %d", err, w.incomplete, w.openBytes)
	}
}

func (f *scanFixture) runThatMayDie(t *testing.T) {
	t.Helper()
	testutil.Exec(t, f.db, `UPDATE repo_secret_scans SET lease_until = NULL`)
	c := f.claim(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.svc.runClaim(context.Background(), c)
	}()
	<-done
}

// dyingResolver ends the scan as a stopped process would: nothing after it runs, so nothing is recorded.
type dyingResolver struct{ left int }

func (r *dyingResolver) ResolveToken(context.Context, *model.Repository, string) (TokenOutcome, error) {
	if r.left > 0 {
		r.left--
		runtime.Goexit()
	}
	return TokenUnknown, nil
}

func TestHistoryScan_SkipsWhatKeepsStoppingTheServer(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	st := onDisk(t, f)
	first := commitAt(t, st, 1, map[string]string{"a": testKey(1), "b": "b"})
	second := commitAt(t, st, 2, map[string]string{"c": testKey(2), "d/e": lookalikeToken, "d/f": testKey(3)}, first)
	setRef(t, st, "refs/heads/main", commitAt(t, st, 3, map[string]string{"g": testKey(4)}, second))
	r := &dyingResolver{left: 1000}
	f.svc.WithTokenResolver(r)
	runs := 0
	for ; f.state(t).State != "done"; runs++ {
		if runs > maxScanFailures+2 {
			t.Fatalf("still %+v after %d runs", f.state(t), runs)
		}
		f.runThatMayDie(t)
	}
	if !f.state(t).Incomplete {
		t.Error("the scan left something out and says it is complete")
	}
	for n := 1; n <= 4; n++ {
		if !f.hasAlert(t, testKey(n)) {
			t.Errorf("key %d is missing: more than the one file was skipped", n)
		}
	}
}

func TestHistoryScan_AFewCrashesLeaveNothingOut(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	st := onDisk(t, f)
	first := commitAt(t, st, 1, map[string]string{"a": lookalikeToken, "b": testKey(1)})
	setRef(t, st, "refs/heads/main", commitAt(t, st, 2, map[string]string{"c": lookalikeToken + "x"}, first))
	f.svc.WithTokenResolver(&dyingResolver{left: maxScanFailures - 1})
	for range maxScanFailures {
		f.runThatMayDie(t)
	}
	if s := f.state(t); s.State != "done" || s.Incomplete || !f.hasAlert(t, testKey(1)) {
		t.Errorf("at the end: %+v", s)
	}
}

func TestHistoryScan_RestartsNeverCountAsCrashes(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	st := onDisk(t, f)
	setRef(t, st, "refs/heads/main", commitAt(t, st, 1, map[string]string{"a": lookalikeToken, "b": testKey(1)}))
	for range 2 * maxScanFailures {
		ctx, stop := context.WithCancel(context.Background())
		f.svc.WithTokenResolver(resolverFunc(func() (TokenOutcome, error) { stop(); return TokenUnknown, ctx.Err() }))
		f.svc.runClaim(ctx, f.claim(t))
	}
	c := f.claim(t)
	if at := c.Progress.Next; at == nil || at.Crashes != 0 || at.ListCrashes != 0 || at.Failures != 0 {
		t.Fatalf("goes on at %+v", at)
	}
	f.svc.WithTokenResolver(tokenOutcomes{TokenUnknown})
	f.svc.runClaim(context.Background(), c)
	if s := f.state(t); s.State != "done" || s.Incomplete || !f.hasAlert(t, testKey(1)) {
		t.Errorf("at the end: %+v", s)
	}
}

func TestHistoryScan_GivesUpWhenListingKeepsStoppingTheServer(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	st := onDisk(t, f)
	setRef(t, st, "refs/heads/main", commitAt(t, st, 1, map[string]string{"a": testKey(1)}))
	for range maxScanFailures {
		testutil.Exec(t, f.db, `UPDATE repo_secret_scans SET lease_until = NULL`)
		c := f.claim(t)
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = f.svc.scanRepo(context.Background(), f.repo, c.Progress, func(p model.SecretScanProgress) error {
				_ = f.stores.SecretScan.Save(context.Background(), c, p, time.Minute)
				runtime.Goexit()
				return nil
			})
		}()
		<-done
	}
	f.runThatMayDie(t)
	if s := f.state(t); s.State != "done" || !s.Incomplete {
		t.Errorf("at the end: %+v", s)
	}
}

func TestHistoryScan_SkipsWhatKeepsFailing(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	st := onDisk(t, f)
	first := commitAt(t, st, 1, map[string]string{"a": lookalikeToken, "b": testKey(1)})
	setRef(t, st, "refs/heads/main", commitAt(t, st, 2, map[string]string{"c": testKey(2)}, first))
	f.svc.WithTokenResolver(resolverFunc(func() (TokenOutcome, error) { return TokenUnknown, errors.New("always") }))
	for run := 1; run <= maxScanFailures; run++ {
		f.svc.runClaim(context.Background(), f.claim(t))
		if s := f.state(t); s.State != "failed" {
			t.Fatalf("run %d: %+v", run, s)
		}
		if _, ok, _ := f.stores.SecretScan.Claim(context.Background(), time.Minute); ok {
			t.Fatal("a failed scan was claimed before its delay")
		}
		testutil.Exec(t, f.db, `UPDATE repo_secret_scans SET lease_until = NULL`)
	}
	f.svc.runClaim(context.Background(), f.claim(t))
	if s := f.state(t); s.State != "done" || !s.Incomplete || !f.hasAlert(t, testKey(1)) || !f.hasAlert(t, testKey(2)) {
		t.Errorf("at the end: %+v", s)
	}
}

func TestSecretScanStore_ALostClaimWritesNothing(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	ctx, scans := context.Background(), f.stores.SecretScan
	old := f.claim(t)
	testutil.Exec(t, f.db, `UPDATE repo_secret_scans SET lease_until = NOW() - INTERVAL '1 second'`)
	now := f.claim(t)
	at := model.SecretScanProgress{Next: &model.SecretScanPosition{Commit: "c"}}
	for what, err := range map[string]error{
		"save": scans.Save(ctx, old, at, time.Minute), "pause": scans.Pause(ctx, old, at), "finish": scans.Finish(ctx, old, false),
		"fail": scans.Fail(ctx, old, at, "", 0), "recheck": scans.FinishRecheck(ctx, old, 0), "postpone": scans.PostponeRecheck(ctx, old, 0),
	} {
		if !errors.Is(err, store.ErrSecretScanLost) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if err := scans.Finish(ctx, now, false); err != nil {
		t.Error(err)
	}
}

func TestSecretScanStore_AScanQueuedDuringAnotherStartsAfterIt(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	ctx, scans := context.Background(), f.stores.SecretScan
	at := model.SecretScanProgress{Next: &model.SecretScanPosition{Commit: "c"}, Incomplete: true}
	queue := func() {
		if err := scans.MarkPending(ctx, f.repo.ID); err != nil {
			t.Fatal(err)
		}
	}
	for name, stop := range map[string]func(store.SecretScanClaim) error{
		"paused before": func(c store.SecretScanClaim) error { defer queue(); return scans.Pause(ctx, c, at) },
		"paused after":  func(c store.SecretScanClaim) error { queue(); return scans.Pause(ctx, c, at) },
		"failed before": func(c store.SecretScanClaim) error { defer queue(); return scans.Fail(ctx, c, at, "", time.Hour) },
		"failed after":  func(c store.SecretScanClaim) error { queue(); return scans.Fail(ctx, c, at, "", 0) },
	} {
		if err := stop(f.claim(t)); err != nil {
			t.Fatal(name, err)
		}
		c := f.claim(t)
		if c.Progress.Next == nil || c.Progress.Next.Commit != "c" || !c.Progress.Incomplete {
			t.Errorf("%s: the scan lost its place: %+v", name, c.Progress)
		}
		if err := scans.Finish(ctx, c, true); err != nil {
			t.Fatal(name, err)
		}
		if s := f.state(t); s.State != "pending" {
			t.Errorf("%s: %+v, want the queued scan still to come", name, s)
		}
		c = f.claim(t)
		if c.Progress.Next != nil || c.Progress.Incomplete {
			t.Errorf("%s: the queued scan starts at %+v", name, c.Progress)
		}
		if err := scans.Finish(ctx, c, false); err != nil {
			t.Fatal(name, err)
		}
		if s := f.state(t); s.State != "done" || s.Incomplete {
			t.Errorf("%s: %+v at the end", name, s)
		}
		queue()
	}
}

func TestSecretScanStore_OthersGoBetweenTheRunsOfALargeScan(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	suffix := testutil.UniqueSuffix(t)
	other := testutil.SeedRepo(t, f.db, testutil.SeedUser(t, f.db, suffix), "owner"+suffix, suffix)
	ctx, scans := context.Background(), f.stores.SecretScan
	testutil.Exec(t, f.db, `UPDATE repo_secret_scans SET scanned_at = NOW() - INTERVAL '1 hour' WHERE repo_id = $1`, other)
	large := f.claim(t)
	if large.RepoID != f.repo.ID {
		t.Fatalf("claimed %d first", large.RepoID)
	}
	if err := scans.Pause(ctx, large, model.SecretScanProgress{Next: &model.SecretScanPosition{Commit: "c"}}); err != nil {
		t.Fatal(err)
	}
	if c := f.claim(t); c.RepoID != other {
		t.Error("the large repository went again before the other one")
	}
}

func TestScanAgain(t *testing.T) {
	f := newScanFixture(t, defaultScanCfg)
	ctx, scans := context.Background(), f.stores.SecretScan
	again := func(what string, want bool) {
		t.Helper()
		if got, err := f.svc.ScanAgain(ctx, f.repo.ID); err != nil || got != want {
			t.Errorf("%s: queued = %v, err = %v", what, got, err)
		}
	}
	again("already queued", false)
	c := f.claim(t)
	again("running", false)
	if err := scans.Finish(ctx, c, true); err != nil {
		t.Fatal(err)
	}
	if s := f.state(t); s.State != "done" {
		t.Errorf("a press during the scan queued another: %+v", s)
	}
	again("finished", true)
	again("pressed twice", false)
	if err := scans.Fail(ctx, f.claim(t), model.SecretScanProgress{}, "", time.Hour); err != nil {
		t.Fatal(err)
	}
	again("failed", true)
	f.claim(t)
}

// The child is scanned before its parent here, so what the child left to the parent is still open when both go.
func TestHistoryScan_AnotherBranchDoesNotRelyOnADeletedOne(t *testing.T) {
	f := newScanFixture(t, config.SecretScanningConfig{BackfillTimeout: time.Minute, BackfillMaxBlobs: 2})
	st := memory.NewStorage()
	parent := commitAt(t, st, 3, map[string]string{"d/x": testKey(1), "d/y": "old"})
	setRef(t, st, "refs/heads/gone", commitAt(t, st, 1, map[string]string{"d/x": testKey(1), "d/y": "new"}, parent))
	setRef(t, st, "refs/heads/main", commitAt(t, st, 2, map[string]string{"d/x": testKey(1), "d/y": "new", "z": "z"}))
	runs, _ := f.scanInRuns(t, st, 5, func(int) { _ = st.RemoveReference("refs/heads/gone") })
	if runs < 2 || !f.hasAlert(t, testKey(1)) {
		t.Errorf("runs = %d, alert = %v", runs, f.hasAlert(t, testKey(1)))
	}
}
