package service

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
)

type countingStorer struct {
	storage.Storer
	trees int
}

func (s *countingStorer) EncodedObject(k plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	if k == plumbing.TreeObject {
		s.trees++
	}
	return s.Storer.EncodedObject(k, h)
}

// manyFolders returns a tree of 10 folders in each of 10 folders and so on.
func manyFolders(t *testing.T, st storage.Storer, mode filemode.FileMode) plumbing.Hash {
	h := putObject(t, st, &object.Tree{Entries: []object.TreeEntry{{Name: "f.go", Mode: mode, Hash: putBlob(t, st, "x\n")}}})
	for range 8 {
		tree := &object.Tree{}
		for i := range 10 {
			tree.Entries = append(tree.Entries, object.TreeEntry{Name: string(rune('a' + i)), Mode: filemode.Dir, Hash: h})
		}
		h = putObject(t, st, tree)
	}
	return h
}

func commitOfTree(t *testing.T, st storage.Storer, tree plumbing.Hash, parents ...plumbing.Hash) plumbing.Hash {
	return putObject(t, st, &object.Commit{Message: "c", TreeHash: tree, ParentHashes: parents})
}

func newDiskRepo(t *testing.T) (*CodeService, *gogit.Repository) {
	t.Helper()
	root := t.TempDir()
	git, err := gogit.PlainInit(root+"/o/r.git", true)
	if err != nil {
		t.Fatal(err)
	}
	return &CodeService{cfg: config.GitConfig{ReposRoot: root}}, git
}

func loadCommit(t *testing.T, st storage.Storer, h plumbing.Hash) *object.Commit {
	t.Helper()
	c, err := object.GetCommit(st, h)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAFolderAtTwoPathsCountsAtBoth(t *testing.T) {
	code, git := newDiskRepo(t)
	st, v, ctx := git.Storer, FullViewOf("o", "r"), t.Context()
	base := commitAt(t, st, 1, map[string]string{"README": "hi\n"})
	shared := map[string]string{"README": "hi\n", "a/x.go": "x\n", "a/y.go": "y\n", "b/x.go": "x\n", "b/y.go": "y\n"}
	side := commitAt(t, st, 2, shared, base)
	main := commitAt(t, st, 3, map[string]string{"README": "hi\n", "main.go": "m\n"}, base)
	setRef(t, st, "refs/heads/main", main)
	setRef(t, st, "refs/heads/side", side)
	want := slices.Sorted(maps.Keys(shared))

	files, truncated, err := code.ListAllFiles(ctx, v, "side")
	if slices.Sort(files); err != nil || truncated || !slices.Equal(files, want) {
		t.Errorf("listed %v, %v, %v", files, truncated, err)
	}

	var out bytes.Buffer
	if err := code.ArchiveZip(ctx, v, "side", &out); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var packed []string
	for _, f := range zr.File {
		packed = append(packed, strings.TrimPrefix(f.Name, "r-side/"))
	}
	if slices.Sort(packed); !slices.Equal(packed, want) {
		t.Errorf("archived %v", packed)
	}

	tree, ok, err := mergeTreesNoConflict(ctx, git, loadCommit(t, st, base), loadCommit(t, st, main), loadCommit(t, st, side))
	if err != nil || !ok {
		t.Fatalf("merge: %v, %v", ok, err)
	}
	shared["main.go"] = "m\n"
	if want := treeOf(t, st, shared); tree != want {
		t.Errorf("merged tree %s, want %s", tree, want)
	}

	diff, err := code.GetPullDiff(ctx, v, "main", "side")
	if err != nil || len(diff.Files) != 4 {
		t.Errorf("diff = %+v, %v", diff, err)
	}

	brought, err := filesBrought(ctx, git, loadCommit(t, st, side))
	if err != nil || !slices.Contains(brought, putBlob(t, st, "x\n")) || !slices.Contains(brought, putBlob(t, st, "y\n")) {
		t.Errorf("brought %v, %v", brought, err)
	}
}

func TestTreeTooLarge(t *testing.T) {
	code, git := newDiskRepo(t)
	st, v := git.Storer, FullViewOf("o", "r")
	base := commitAt(t, st, 1, map[string]string{"README": "hi\n"})
	large := commitOfTree(t, st, manyFolders(t, st, filemode.Regular), base)
	setRef(t, st, "refs/heads/main", base)
	setRef(t, st, "refs/heads/large", large)
	other := commitOfTree(t, st, manyFolders(t, st, filemode.Executable), base)
	setRef(t, st, "refs/heads/other", other)
	b, l, o := loadCommit(t, st, base), loadCommit(t, st, large), loadCommit(t, st, other)

	var out bytes.Buffer
	for name, call := range map[string]func(ctx context.Context) error{
		"archive": func(ctx context.Context) error { return code.ArchiveZip(ctx, v, "large", &out) },
		"languages": func(ctx context.Context) error {
			return code.WalkTree(ctx, v, l, func(string, int64) error { return nil })
		},
		"merge": func(ctx context.Context) error {
			_, _, err := mergeTreesNoConflict(ctx, git, b, o, l)
			return err
		},
		"conflicts": func(ctx context.Context) error { _, err := code.PullConflicts(ctx, v, "other", "large"); return err },
		"mergeability": func(ctx context.Context) error {
			if _, err := code.Mergeability(ctx, v, "other", "large"); !errors.Is(err, ErrTreeTooLarge) {
				return fmt.Errorf("the first time: %w", err)
			}
			_, err := code.Mergeability(ctx, v, "other", "large")
			return err
		},
		"diff": func(ctx context.Context) error { _, err := code.GetPullDiff(ctx, v, "main", "large"); return err },
		"compare": func(ctx context.Context) error {
			_, err := code.Compare(ctx, v, FullViewOf("", ""), "main", "large")
			return err
		},
		"API commit": func(ctx context.Context) error { _, err := code.APICommitDetail(ctx, v, large.String()); return err },
		"fingerprint": func(ctx context.Context) error {
			_, err := diffFingerprint(ctx, git, b, l)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := call(t.Context()); !errors.Is(err, ErrTreeTooLarge) {
				t.Errorf("err = %v, want ErrTreeTooLarge", err)
			}
		})
	}
	if out.Len() != 0 {
		t.Errorf("wrote %d bytes of an archive that can't be complete", out.Len())
	}

	if err := code.WriteCommitPatch(t.Context(), v, large.String(), PatchFormatMail, io.Discard); !errors.Is(err, ErrPatchTooLarge) {
		t.Errorf("patch: %v, want ErrPatchTooLarge", err)
	}
	if d, err := code.GetVerifiedCommit(t.Context(), v, large.String()); err != nil || !d.DiffTooLarge || len(d.Files) != 0 {
		t.Errorf("commit = %+v, %v", d, err)
	}
	if _, truncated, err := treeChangedPaths(t.Context(), git, b, l); err != nil || !truncated {
		t.Errorf("changed paths: truncated = %v, %v", truncated, err)
	}
	if brought, err := filesBrought(t.Context(), git, l); err != nil || !slices.Contains(brought, putBlob(t, st, "x\n")) {
		t.Errorf("brought %v, %v", brought, err)
	}
}

func TestListAllFiles_FoldersWithoutFilesEndTheList(t *testing.T) {
	code, git := newDiskRepo(t)
	setRef(t, git.Storer, "refs/heads/main", commitOfTree(t, git.Storer, manyFolders(t, git.Storer, filemode.Symlink)))
	files, truncated, err := code.ListAllFiles(t.Context(), FullViewOf("o", "r"), "main")
	if err != nil || !truncated || len(files) != 0 {
		t.Errorf("listed %d, truncated = %v, %v", len(files), truncated, err)
	}
}

func TestWalkBudget(t *testing.T) {
	st := &countingStorer{Storer: memory.NewStorage()}
	tree := manyFolders(t, st, filemode.Regular)
	count := func(b *walkBudget) (n int, err error) {
		err = b.walk(tree, func(string, object.TreeEntry) error { n++; return nil })
		return n, err
	}

	b := newWalkBudget(t.Context(), st)
	b.entries = 5000
	if n, err := count(b); n != 5000 || !errors.Is(err, ErrTreeTooLarge) {
		t.Errorf("went through %d entries, %v", n, err)
	}
	if st.trees != 9 {
		t.Errorf("read %d folders, want each of the 9 once", st.trees)
	}

	b = newWalkBudget(t.Context(), st)
	b.pathBytes = 1000
	if n, err := count(b); n == 0 || n > 1000 || !errors.Is(err, ErrTreeTooLarge) {
		t.Errorf("went through %d entries, %v", n, err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	n := 0
	err := newWalkBudget(ctx, st).walk(tree, func(string, object.TreeEntry) error {
		if n++; n == 7 {
			cancel()
		}
		return nil
	})
	if n != 7 || !errors.Is(err, context.Canceled) {
		t.Errorf("went through %d entries after the request ended, %v", n, err)
	}

	n = 0
	if err := newWalkBudget(t.Context(), st).walk(tree, func(string, object.TreeEntry) error { n++; return storer.ErrStop }); n != 1 || err != nil {
		t.Errorf("stopped after %d entries, %v", n, err)
	}
}

func TestMerge_AFolderThatIsMissingIsAnError(t *testing.T) {
	_, git := newDiskRepo(t)
	st := git.Storer
	base := commitAt(t, st, 1, map[string]string{"a": "a"})
	broken := commitOfTree(t, st, putObject(t, st, &object.Tree{Entries: []object.TreeEntry{
		{Name: "d", Mode: filemode.Dir, Hash: plumbing.NewHash("1234567890123456789012345678901234567890")},
		{Name: "z", Mode: filemode.Regular, Hash: putBlob(t, st, "z")},
	}}), base)
	b := loadCommit(t, st, base)
	other := loadCommit(t, st, commitAt(t, st, 2, map[string]string{"a": "a", "d/x": "x"}, base))
	if _, _, err := mergeTreesNoConflict(t.Context(), git, b, other, loadCommit(t, st, broken)); !errors.Is(err, plumbing.ErrObjectNotFound) {
		t.Errorf("err = %v, want ErrObjectNotFound", err)
	}
}

// A merge reads only what both sides changed, so its result is compared with one made from every file.
func TestMerge_IsTheMergeOfAllFiles(t *testing.T) {
	_, git := newDiskRepo(t)
	conflicted, clean := 0, 0
	for seed := range uint64(400) {
		rnd := rand.New(rand.NewPCG(seed, 5))
		change := func(from map[string]mergeFile, n int) map[string]mergeFile {
			files := maps.Clone(from)
			for range n {
				names := []string{"a", "b", "lib"}
				path := names[rnd.IntN(3)]
				for range rnd.IntN(4) {
					path += "/" + names[rnd.IntN(3)]
				}
				maps.DeleteFunc(files, func(p string, _ mergeFile) bool {
					return p == path || strings.HasPrefix(p, path+"/") || strings.HasPrefix(path, p+"/")
				})
				if rnd.IntN(4) > 0 {
					files[path] = mergeFile{putBlob(t, git.Storer, fmt.Sprint(rnd.IntN(9))), filemode.Regular}
				}
			}
			return files
		}
		commit := func(files map[string]mergeFile) *object.Commit {
			tree, err := buildTree(git, files)
			if err != nil {
				t.Fatal(err)
			}
			return loadCommit(t, git.Storer, commitOfTree(t, git.Storer, tree))
		}
		mb := change(map[string]mergeFile{}, 12)
		base, head := change(mb, 1+rnd.IntN(3)), change(mb, 1+rnd.IntN(3))

		onHead, onBase := changedPaths(mb, head), changedPaths(mb, base)
		var want []string
		merged := maps.Clone(base)
		for p := range onHead {
			if onBase[p] {
				want = append(want, p)
			}
			if f, ok := head[p]; ok {
				merged[p] = f
			} else {
				delete(merged, p)
			}
		}
		if slices.Sort(want); len(want) == 0 {
			want = pathsUnderFile(merged)
		}
		files, conflicts, err := mergeFilesDetailed(t.Context(), git, commit(mb), commit(base), commit(head))
		if err != nil || !slices.Equal(conflicts, want) {
			t.Fatalf("seed %d: conflicts %v, %v, want %v", seed, conflicts, err, want)
		}
		if len(want) > 0 {
			conflicted++
			continue
		}
		clean++
		got, err := buildTree(git, files)
		if err != nil {
			t.Fatal(err)
		}
		if whole := commit(merged).TreeHash; got != whole {
			t.Fatalf("seed %d: merged tree %s, want %s", seed, got, whole)
		}
	}
	if conflicted < 50 || clean < 50 {
		t.Errorf("%d conflicts and %d clean merges say too little", conflicted, clean)
	}
}

func TestMergeSlots(t *testing.T) {
	code, git := newDiskRepo(t)
	st, v := git.Storer, FullViewOf("o", "r")
	mb := commitAt(t, st, 1, map[string]string{"a": t.Name()})
	base := loadCommit(t, st, mb)
	main := loadCommit(t, st, commitAt(t, st, 2, map[string]string{"a": t.Name(), "m": "m"}, mb))
	side := loadCommit(t, st, commitAt(t, st, 3, map[string]string{"a": t.Name(), "s": "s"}, mb))
	setRef(t, st, "refs/heads/main", main.Hash)
	setRef(t, st, "refs/heads/side", side.Hash)
	compare := func(ctx context.Context) error {
		_, err := code.Compare(ctx, v, FullViewOf("", ""), "main", "side")
		return err
	}
	mergeability := func(ctx context.Context) error { _, err := code.Mergeability(ctx, v, "main", "side"); return err }
	whileFull := func(call func(context.Context) error) error {
		for range cap(mergeSlots) {
			mergeSlots <- struct{}{}
		}
		defer func() {
			for range cap(mergeSlots) {
				<-mergeSlots
			}
		}()
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		return call(ctx)
	}
	for name, call := range map[string]func(context.Context) error{
		"compare":      compare,
		"mergeability": mergeability,
		"conflicts":    func(ctx context.Context) error { _, err := code.PullConflicts(ctx, v, "main", "side"); return err },
		"merge": func(ctx context.Context) error {
			_, _, err := mergeTreesNoConflict(ctx, git, base, main, side)
			return err
		},
		"restack": func(ctx context.Context) error { _, err := mergeTrees(ctx, git, base, main, side); return err },
	} {
		if err := whileFull(call); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: err = %v, want it to wait for a slot", name, err)
		}
		if name == "compare" || name == "mergeability" {
			continue
		}
		if err := call(t.Context()); err != nil {
			t.Errorf("%s with a free slot: %v", name, err)
		}
	}
	if err := compare(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := whileFull(mergeability); err != nil {
		t.Errorf("mergeability after an equal compare: %v, want the cached answer", err)
	}
	if n := len(mergeSlots); n != 0 {
		t.Errorf("%d slots still taken", n)
	}
}

func TestMerge_ReadsOnlyFoldersBothSidesChanged(t *testing.T) {
	_, git := newDiskRepo(t)
	st := git.Storer
	large := manyFolders(t, st, filemode.Regular)
	commit := func(names ...string) *object.Commit {
		tree := &object.Tree{Entries: []object.TreeEntry{{Name: "large", Mode: filemode.Dir, Hash: large}}}
		for _, n := range names {
			tree.Entries = append(tree.Entries, object.TreeEntry{Name: n, Mode: filemode.Regular, Hash: putBlob(t, st, n)})
		}
		return loadCommit(t, st, commitOfTree(t, st, putObject(t, st, tree)))
	}
	got, ok, err := mergeTreesNoConflict(t.Context(), git, commit(), commit("m"), commit("n"))
	if want := commit("m", "n").TreeHash; err != nil || !ok || got != want {
		t.Errorf("merged %s, %v, %v, want %s", got, ok, err, want)
	}
}

func TestBuildTree(t *testing.T) {
	_, git := newDiskRepo(t)
	for seed := range uint64(30) {
		rnd := rand.New(rand.NewPCG(seed, 2))
		content := map[string]string{}
		files := map[string]mergeFile{}
		for range rnd.IntN(40) {
			// "docs", "docs.md" and "docs-x" sort differently as folders and as files.
			path := []string{"docs", "docs.md", "docs-x", "a"}[rnd.IntN(4)] + fmt.Sprintf("/f%d", rnd.IntN(4))
			if rnd.IntN(2) == 0 {
				path = fmt.Sprintf("docs.%d", rnd.IntN(5))
			}
			content[path] = fmt.Sprint(rnd.IntN(5))
			files[path] = mergeFile{hash: putBlob(t, git.Storer, content[path]), mode: filemode.Regular}
		}
		got, err := buildTree(git, files)
		if want := treeOf(t, git.Storer, content); err != nil || got != want {
			t.Fatalf("seed %d: %s, %v, want %s", seed, got, err, want)
		}
	}
}

func TestPathsUnderFile(t *testing.T) {
	files := map[string]mergeFile{}
	for _, p := range []string{"lib", "lib/x/y", "lib-2/a", "a/b", "a/b/c", "a/b/d", "z"} {
		files[p] = mergeFile{}
	}
	if got := pathsUnderFile(files); !slices.Equal(got, []string{"a/b", "lib"}) {
		t.Errorf("got %v", got)
	}
}

func TestDiffTrees_Renames(t *testing.T) {
	st := memory.NewStorage()
	body := func(i int) string { return strings.Repeat(fmt.Sprintf("line of file %d\n", i), 20) }
	diff := func(n int) (renamed, others int) {
		old, now := map[string]string{"kept": "k"}, map[string]string{"kept": "k", "moved/exact": body(-1)}
		old["exact"] = body(-1)
		for i := range n {
			old[fmt.Sprintf("old/f%d", i)] = body(i)
			now[fmt.Sprintf("new/f%d", i)] = body(i) + "one more line\n"
		}
		a, err := object.GetTree(st, treeOf(t, st, old))
		if err != nil {
			t.Fatal(err)
		}
		b, err := object.GetTree(st, treeOf(t, st, now))
		if err != nil {
			t.Fatal(err)
		}
		changes, err := diffTrees(t.Context(), st, a, b, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range changes {
			if c.From.Name != "" && c.To.Name != "" {
				renamed++
			} else {
				others++
			}
		}
		return renamed, others
	}
	if renamed, others := diff(5); renamed != 6 || others != 0 {
		t.Errorf("few files: %d renamed, %d others", renamed, others)
	}
	if renamed, others := diff(501); renamed != 1 || others != 2*501 {
		t.Errorf("many files: %d renamed, %d others; want the exact move only", renamed, others)
	}
}

func TestCheckDiffSize_CountsCopiesOfAFile(t *testing.T) {
	st := memory.NewStorage()
	big := putBlob(t, st, strings.Repeat("x", 60<<20))
	tree := &object.Tree{}
	for i := range 6 {
		tree.Entries = append(tree.Entries, object.TreeEntry{Name: fmt.Sprintf("f%d", i), Mode: filemode.Regular, Hash: big})
	}
	now, err := object.GetTree(st, putObject(t, st, tree))
	if err != nil {
		t.Fatal(err)
	}
	if err := checkDiffSize(t.Context(), st, nil, now); !errors.Is(err, ErrTreeTooLarge) {
		t.Errorf("6 copies: %v", err)
	}
	now.Entries = now.Entries[:5]
	now, err = object.GetTree(st, putObject(t, st, &object.Tree{Entries: now.Entries}))
	if err != nil {
		t.Fatal(err)
	}
	if err := checkDiffSize(t.Context(), st, nil, now); err != nil {
		t.Errorf("5 copies: %v", err)
	}
}

func TestLFSPushCheck_ReadsAFolderOnce(t *testing.T) {
	st := &countingStorer{Storer: memory.NewStorage()}
	tip := commitOfTree(t, st, manyFolders(t, st, filemode.Regular))
	c := newLFSPushCheck(nil, &model.Repository{}, st, 0)
	if err := c.check(t.Context(), tip); err != nil {
		t.Fatal(err)
	}
	if c.visits != 9 {
		t.Errorf("%d visits, want each of the 9 folders once", c.visits)
	}

	c = newLFSPushCheck(nil, &model.Repository{}, st, 0)
	c.maxVisits = 5
	if err := c.check(t.Context(), tip); !errors.Is(err, ErrTooMuchToCheck) {
		t.Errorf("past the limit: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := newLFSPushCheck(nil, &model.Repository{}, st, 0).check(ctx, tip); !errors.Is(err, context.Canceled) {
		t.Errorf("after the request ended: %v", err)
	}
}

func TestLFSPushCheck_APointerIsFoundOnceWhereItFirstAppears(t *testing.T) {
	st := memory.NewStorage()
	pointer := pushLFSPointer(pushLFSOID)
	first := commitAt(t, st, 1, map[string]string{"a/p.bin": pointer, "b/p.bin": pointer})
	second := commitAt(t, st, 2, map[string]string{"a/p.bin": pointer, "b/p.bin": pointer, "c/p.bin": pointer}, first)
	c := newLFSPushCheck(nil, &model.Repository{}, st, 0)
	found := 0
	for _, h := range []plumbing.Hash{first, second} {
		got, err := c.pointersOf(t.Context(), loadCommit(t, st, h))
		if err != nil {
			t.Fatal(err)
		}
		found += len(got)
	}
	if found != 1 {
		t.Errorf("found the pointer %d times", found)
	}
}

func TestPushScan_LeavesTheRestToAHistoryScan(t *testing.T) {
	st := memory.NewStorage()
	git, err := gogit.Init(st, nil)
	if err != nil {
		t.Fatal(err)
	}
	tip := commitOfTree(t, st, manyFolders(t, st, filemode.Regular))
	queued, scans := 0, 0
	svc := NewPushScanService(nil, config.SecretScanningConfig{}, "").
		WithHistoryScans(func(context.Context, int64) error { queued++; return nil }).
		WithScanner(func(*secretscan.Ruleset, string, []byte, int) ([]secretscan.Finding, error) { scans++; return nil, nil })
	svc.maxRemembered = 20
	push := svc.ForCommit(&model.Repository{}, git, 1, tip)
	push.budgeted = false
	push.scanRest(t.Context(), push.commits)
	if scans != 20 || queued != 1 {
		t.Errorf("scanned %d files and queued %d history scans, want 20 and 1", scans, queued)
	}
}
