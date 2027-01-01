package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/mkappworks-dev/cloudzilla-app/internal/highlight"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type blobCounter struct {
	storage.Storer
	blobs int
}

func (s *blobCounter) EncodedObject(k plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	if k == plumbing.BlobObject {
		s.blobs++
	}
	return s.Storer.EncodedObject(k, h)
}

func randomVersion(r *rand.Rand, was map[string]*fixtureFile) map[string]*fixtureFile {
	now := map[string]*fixtureFile{}
	for path, f := range was {
		c := *f
		switch r.IntN(8) {
		case 0:
			continue
		case 1:
			path = "moved-" + path
		case 2:
			c.mode = filemode.Executable
		case 3:
			c.content = "\x00" + c.content
		case 4:
			c.content = strings.TrimSuffix(c.content, "\n")
		case 5, 6:
			lines := strings.SplitAfter(c.content, "\n")
			for range 1 + r.IntN(3) {
				lines[r.IntN(len(lines))] = fmt.Sprintf("edit %d\n", r.IntN(5))
			}
			c.content = strings.Join(lines, "")
		}
		now[path] = &c
	}
	for range r.IntN(3) {
		now[fmt.Sprintf("new-%d", r.IntN(100))] = reg(randomText(r))
	}
	return now
}

func randomText(r *rand.Rand) string {
	var b strings.Builder
	for range r.IntN(40) {
		fmt.Fprintf(&b, "line %d\n", r.IntN(30))
	}
	return b.String()
}

func TestShowChanges_IsGoGitsPatch(t *testing.T) {
	code, git := newDiskRepo(t)
	r := rand.New(rand.NewPCG(1, 2))
	for round := range 40 {
		was := map[string]*fixtureFile{}
		for i := range 8 {
			was[fmt.Sprintf("f%d", i)] = reg(randomText(r))
		}
		old := commitTree(t, git, was)
		now := commitTree(t, git, randomVersion(r, was), old)
		changes, err := commitChanges(t.Context(), git.Storer, loadCommit(t, git.Storer, old), loadCommit(t, git.Storer, now))
		if err != nil {
			t.Fatal(err)
		}
		patch, err := changes.Patch()
		if err != nil {
			t.Fatal(err)
		}
		want := &PRDiffResult{Files: []FileDiff{}}
		for i, fp := range patch.FilePatches() {
			f := listChange(changes[i])
			f.IsBinary, f.Hunks, f.NewLines = fp.IsBinary(), buildHunks(fp.Chunks()), newLineCount(fp.Chunks())
			f.Added, f.Deleted = countChunkLines(fp.Chunks())
			want.Files = append(want.Files, f)
			want.TotalAdded, want.TotalDeleted = want.TotalAdded+f.Added, want.TotalDeleted+f.Deleted
		}
		ctx, free := HoldDiffSlot(t.Context())
		shown, err := showChanges(ctx, git.Storer, changes)
		if err != nil || !reflect.DeepEqual(shown, want) {
			t.Fatalf("round %d: showed %+v, %v, want %+v", round, shown, err, want)
		}
		counted, err := countChanges(ctx, git.Storer, changes)
		free()
		for i := range want.Files {
			want.Files[i].Hunks, want.Files[i].NewLines = nil, 0
		}
		if err != nil || !reflect.DeepEqual(counted, want) {
			t.Fatalf("round %d: counted %+v, %v, want %+v", round, counted, err, want)
		}

		var got, whole bytes.Buffer
		if err := patch.Encode(&whole); err != nil {
			t.Fatal(err)
		}
		if err := code.WriteCommitPatch(t.Context(), FullViewOf("o", "r"), now.String(), PatchFormatDiff, &got); err != nil {
			t.Fatal(err)
		}
		if got.String() != whole.String() {
			t.Fatalf("round %d: patch\n%s\nwant\n%s", round, got.String(), whole.String())
		}
	}
}

func treeChanges(t *testing.T, st storage.Storer, old, now map[string]string) object.Changes {
	t.Helper()
	changes, err := commitChanges(t.Context(), st, loadCommit(t, st, commitAt(t, st, 1, old)), loadCommit(t, st, commitAt(t, st, 2, now)))
	if err != nil {
		t.Fatal(err)
	}
	return changes
}

func TestDiffBudget_StopsReadingAtALimit(t *testing.T) {
	old, now := map[string]string{}, map[string]string{}
	for i := range 10 {
		old[fmt.Sprintf("f%d", i)] = "a\nb\nc\nd\ne\nf\n"
		now[fmt.Sprintf("f%d", i)] = "a\nb\nc\nd\ne\nF\n"
	}
	for name, limit := range map[string]func(*diffBudget){
		"files":  func(b *diffBudget) { b.files = 3 },
		"lines":  func(b *diffBudget) { b.lines = 3*5 + 2 }, // 3 lines of context, 2 changed
		"bytes":  func(b *diffBudget) { b.bytes = 3*5 + 1 },
		"source": func(b *diffBudget) { b.source = 3*2*12 + 12 },
	} {
		t.Run(name, func(t *testing.T) {
			st := &blobCounter{Storer: memory.NewStorage()}
			changes := treeChanges(t, st, old, now)
			ctx, free := HoldDiffSlot(t.Context())
			defer free()
			st.blobs = 0
			b := newDiffBudget(ctx, st)
			limit(b)
			_, err := b.readChanges(changes, (*diffBudget).show)
			if !errors.Is(err, ErrDiffTooLarge) || st.blobs > 8 {
				t.Errorf("err = %v after %d files read, want ErrDiffTooLarge at the 4th change", err, st.blobs)
			}

			b = newDiffBudget(ctx, st)
			limit(b)
			d, err := b.count(changes)
			if name == "source" {
				if !errors.Is(err, ErrDiffTooLarge) {
					t.Errorf("counting: %v, want ErrDiffTooLarge", err)
				}
			} else if err != nil || d.TotalAdded != 10 || d.TotalDeleted != 10 {
				t.Errorf("counting = %+v, %v, want every line", d, err)
			}
		})
	}
}

func TestDiffBudget_ALargeFileIsListedWithoutItsLines(t *testing.T) {
	st := &blobCounter{Storer: memory.NewStorage()}
	changes := treeChanges(t, st,
		map[string]string{"large": strings.Repeat("a\n", 50), "small": "a\n"},
		map[string]string{"large": strings.Repeat("a\n", 51), "small": "b\n"})
	ctx, free := HoldDiffSlot(t.Context())
	defer free()
	for name, limit := range map[string]func(*diffBudget){
		"size": func(b *diffBudget) { b.fileBytes = 80 },
		"time": func(b *diffBudget) { b.fileTime = time.Nanosecond },
	} {
		b := newDiffBudget(ctx, st)
		limit(b)
		d, err := b.readChanges(changes, (*diffBudget).show)
		if err != nil {
			t.Fatal(err)
		}
		if f := d.Files[0]; !f.TooLarge || !f.IsBinary || f.Hunks != nil || f.Added != 0 || f.DisplayPath() != "large" {
			t.Errorf("%s: large file = %+v", name, f)
		}
		if f := d.Files[1]; name == "size" && (f.TooLarge || f.Added != 1 || f.Deleted != 1) {
			t.Errorf("%s: small file = %+v", name, f)
		}
	}
}

func TestAPI_SaysWhenAFileWasNotCounted(t *testing.T) {
	code, git := newDiskRepo(t)
	st, v := git.Storer, FullViewOf("o", "r")
	lines := strings.Repeat("\n", maxDiffFileLines/2+1)
	base := commitAt(t, st, 1, map[string]string{"bin": "\x00", "long": "a" + lines})
	files := map[string]string{"bin": "\x00\x00", "long": "b" + lines}
	for i := range apiCompareFileLimit {
		files[fmt.Sprintf("a%03d", i)] = "a\n"
	}
	side := commitAt(t, st, 2, files, base)
	setRef(t, st, "refs/heads/main", base)
	setRef(t, st, "refs/heads/side", side)

	cmp, err := code.APICompare(t.Context(), v, FullViewOf("", ""), "main", "side")
	if err != nil || !cmp.TooLarge || cmp.Additions != apiCompareFileLimit || len(cmp.Files) != apiCompareFileLimit {
		t.Errorf("compare = %+v, %v", cmp, err)
	}
	commit, err := code.APICommitDetail(t.Context(), v, side.String())
	if err != nil || !commit.TooLarge {
		t.Fatalf("commit = %+v, %v", commit, err)
	}
	for _, f := range commit.Files {
		if f.TooLarge != (f.Filename == "long") || f.Binary != (f.Filename == "bin") {
			t.Errorf("file = %+v", f)
		}
	}
	if commit, err = code.APICommitDetail(t.Context(), v, base.String()); err != nil || commit.TooLarge {
		t.Errorf("a commit with every file counted = %+v, %v", commit, err)
	}
}

func TestDiffBudget_EndsAtItsDeadline(t *testing.T) {
	st := &blobCounter{Storer: memory.NewStorage()}
	changes := treeChanges(t, st, map[string]string{"a": "a\n", "b": "a\n"}, map[string]string{"a": "b\n", "b": "b\n"})
	ctx, free := HoldDiffSlot(t.Context())
	defer free()
	for name, call := range map[string]func(*diffBudget) error{
		"show":  func(b *diffBudget) error { _, err := b.readChanges(changes, (*diffBudget).show); return err },
		"count": func(b *diffBudget) error { _, err := b.count(changes); return err },
		"compare": func(b *diffBudget) error {
			_, _, err := b.compare("a\n", "b\n")
			return err
		},
	} {
		b := newDiffBudget(ctx, st)
		b.deadline = time.Now()
		st.blobs = 0
		if err := call(b); !errors.Is(err, ErrDiffTooLarge) || st.blobs != 0 {
			t.Errorf("%s: %v after %d files read, want ErrDiffTooLarge", name, err, st.blobs)
		}
	}
}

func TestDiffSince_FilesChangedOnBothSidesEndAtTheDeadline(t *testing.T) {
	_, git := newDiskRepo(t)
	st := &blobCounter{Storer: git.Storer}
	repo, err := gogit.Open(st, nil)
	if err != nil {
		t.Fatal(err)
	}
	trees := sinceTrees{repo: repo}
	for text, tree := range map[string]**object.Tree{"was\n": &trees.reviewedBase, "reviewed\n": &trees.reviewed, "base\n": &trees.base, "head\n": &trees.head} {
		if *tree, err = object.GetTree(st, treeOf(t, st, map[string]string{"a": text})); err != nil {
			t.Fatal(err)
		}
	}
	ctx, free := HoldDiffSlot(t.Context())
	defer free()
	changed, whole := []ReviewChange{{Path: "a", ReviewedAs: "a"}}, map[string]FileDiff{"a": {OldPath: "a", NewPath: "a"}}
	b := newDiffBudget(ctx, st)
	if d, err := trees.diff(b, changed, whole); err != nil || d.Files[0].Since.Base != BaseMixed {
		t.Fatalf("in time = %+v, %v, want a file changed on both sides", d, err)
	}
	b.deadline, st.blobs = time.Now(), 0
	if _, err := trees.diff(b, changed, whole); !errors.Is(err, ErrDiffTooLarge) || st.blobs != 0 {
		t.Errorf("late: %v after %d files read, want ErrDiffTooLarge", err, st.blobs)
	}
}

func TestDiffBudget_WaitingForASlotTakesNoTimeFromIt(t *testing.T) {
	for range cap(diffSlots) {
		diffSlots <- struct{}{}
	}
	ctx, free := HoldDiffSlot(t.Context())
	defer free()
	b := newDiffBudget(ctx, memory.NewStorage())
	was := b.deadline
	const wait = 20 * time.Millisecond
	time.AfterFunc(wait, func() { <-diffSlots })
	if err := b.takeSlot(); err != nil || b.deadline.Sub(was) < wait {
		t.Errorf("deadline moved by %v, %v", b.deadline.Sub(was), err)
	}
	for range cap(diffSlots) - 1 {
		<-diffSlots
	}
}

func TestBuildHunks_DoesNotKeepTheWholeFile(t *testing.T) {
	old := strings.Repeat("same\n", 20) + "old\n" + strings.Repeat("same\n", 20)
	now := strings.Replace(old, "old", "new", 1)
	for _, h := range buildHunks(lineChunks(old, now, time.Second)) {
		for _, l := range h.Lines {
			at := uintptr(unsafe.Pointer(unsafe.StringData(l.Content)))
			for _, src := range []string{old, now} {
				if start := uintptr(unsafe.Pointer(unsafe.StringData(src))); at >= start && at < start+uintptr(len(src)) {
					t.Errorf("line %+v is a part of the file's text", l)
				}
			}
		}
	}
}

func TestLargeDiff(t *testing.T) {
	code, git := newDiskRepo(t)
	st, v, ctx := git.Storer, FullViewOf("o", "r"), t.Context()
	base := commitAt(t, st, 1, map[string]string{"README": "hi\n"})
	side := commitAt(t, st, 2, map[string]string{"README": "hi\n", "a": "a\n", "long": strings.Repeat("\n", maxDiffLines)}, base)
	setRef(t, st, "refs/heads/main", base)
	setRef(t, st, "refs/heads/side", side)

	if _, err := code.GetPullDiff(ctx, v, "main", "side"); !errors.Is(err, ErrDiffTooLarge) {
		t.Errorf("pull diff: %v, want ErrDiffTooLarge", err)
	}
	if c, err := code.GetVerifiedCommit(ctx, v, side.String()); err != nil || !c.DiffTooLarge || len(c.Files) != 0 {
		t.Errorf("commit = %+v, %v", c, err)
	}
	if c, err := code.Compare(ctx, v, FullViewOf("", ""), "main", "side"); err != nil || !c.DiffTooLarge || c.TotalCommits != 1 || c.Mergeability.HasConflicts {
		t.Errorf("compare = %+v, %v", c, err)
	}
	empty := &PRDiffResult{}
	if _, err := code.RangeDiff(ctx, v, "main", base.String(), side.String(), empty); err != nil {
		t.Errorf("range without files: %v", err)
	}
	files, err := code.PullFiles(ctx, v, "main", "side")
	if err != nil || len(files) != 2 {
		t.Fatalf("files = %+v, %v", files, err)
	}
	if _, err := code.RangeDiff(ctx, v, "main", base.String(), side.String(), &PRDiffResult{Files: files}); !errors.Is(err, ErrDiffTooLarge) {
		t.Errorf("range: %v, want ErrDiffTooLarge", err)
	}
	reviewed := model.ReviewedCommit{SHA: base.String(), BaseSHA: base.String()}
	changed, known, err := code.ChangedSince(ctx, v, reviewed, "main", side.String(), PathsOf(files))
	if err != nil || !known || len(changed) != 2 {
		t.Fatalf("changed since = %+v, %v, %v", changed, known, err)
	}
	if _, err := code.DiffSince(ctx, v, reviewed, "main", side.String(), files, changed); !errors.Is(err, ErrDiffTooLarge) {
		t.Errorf("diff since: %v, want ErrDiffTooLarge", err)
	}

	if c, err := code.APICommitDetail(ctx, v, side.String()); err != nil || c.Additions != maxDiffLines+1 || len(c.Files) != 2 {
		t.Errorf("API commit = %+v, %v", c, err)
	}
	if c, err := code.APICompare(ctx, v, FullViewOf("", ""), "main", "side"); err != nil || c.Additions != maxDiffLines+1 || len(c.Files) != 2 {
		t.Errorf("API compare = %+v, %v", c, err)
	}
	var out bytes.Buffer
	if err := code.WriteCommitPatch(ctx, v, side.String(), PatchFormatDiff, &out); err != nil || strings.Count(out.String(), "\n+\n") == 0 {
		t.Errorf("patch: %d bytes, %v", out.Len(), err)
	}
}

func TestWriteCommitPatch_ALargeFileIsRefusedBeforeAnythingIsWritten(t *testing.T) {
	code, git := newDiskRepo(t)
	st := git.Storer
	base := commitAt(t, st, 1, map[string]string{"a": "a\n"})
	side := commitAt(t, st, 2, map[string]string{"a": "b\n", "long": strings.Repeat("\n", maxDiffFileLines+1)}, base)
	var out bytes.Buffer
	err := code.WriteCommitPatch(t.Context(), FullViewOf("o", "r"), side.String(), PatchFormatMail, &out)
	if !errors.Is(err, ErrPatchTooLarge) || out.Len() != 0 {
		t.Errorf("err = %v after %d bytes, want ErrPatchTooLarge and none", err, out.Len())
	}
}

func TestPullFiles_ReadsNoContents(t *testing.T) {
	st := &blobCounter{Storer: memory.NewStorage()}
	mb := commitAt(t, st, 1, map[string]string{"a": "a\n", "b": "b\n"})
	head := commitAt(t, st, 2, map[string]string{"a": "A\n", "b": "B\n"}, mb)
	setRef(t, st, "refs/heads/main", mb)
	setRef(t, st, "refs/heads/side", head)
	repo, err := gogit.Init(st, nil)
	if err != nil {
		t.Fatal(err)
	}
	files, err := pullFilesIn(t.Context(), repo, loadCommit(t, st, mb), loadCommit(t, st, head))
	if err != nil || len(files) != 2 || st.blobs != 0 {
		t.Errorf("listed %+v, %v, after reading %d files", files, err, st.blobs)
	}
}

func TestHighlightDiffs_ReadsNothingOnceItsTimeIsOver(t *testing.T) {
	st := &blobCounter{Storer: memory.NewStorage()}
	repo, err := gogit.Init(st, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, free := HoldDiffSlot(t.Context())
	defer free()
	d, err := showChanges(ctx, st, treeChanges(t, st, map[string]string{"a.go": "package a\n"}, map[string]string{"a.go": "package b\n"}))
	if err != nil {
		t.Fatal(err)
	}
	for limit, want := range map[time.Duration]int{time.Hour: 2, 0: 0} {
		st.blobs = 0
		if highlightWithin(highlight.NewBudget(1000, limit), repo, d.Files); st.blobs != want {
			t.Errorf("with %v left: %d files read, want %d", limit, st.blobs, want)
		}
	}
}

func TestUnmarkedFirst(t *testing.T) {
	t.Parallel()
	hunks := []DiffHunk{{}}
	got := UnmarkedFirst([]FileDiff{{Generated: true, Hunks: hunks}, {}, {DiffOff: true, Hunks: hunks}, {}})
	if !slices.Equal(got, []int{1, 3, 0, 2}) {
		t.Errorf("order %v", got)
	}
}

func TestSubmoduleChange_HasItsPath(t *testing.T) {
	code, git := newDiskRepo(t)
	st, v, ctx := git.Storer, FullViewOf("o", "r"), t.Context()
	pointingAt := func(sha string, parents ...plumbing.Hash) plumbing.Hash {
		return commitOfTree(t, st, putObject(t, st, &object.Tree{Entries: []object.TreeEntry{{Name: "lib", Mode: filemode.Submodule, Hash: plumbing.NewHash(sha)}}}), parents...)
	}
	base := pointingAt(strings.Repeat("1", 40))
	side := pointingAt(strings.Repeat("2", 40), base)
	setRef(t, st, "refs/heads/main", base)
	setRef(t, st, "refs/heads/side", side)
	files, err := code.PullFiles(ctx, v, "main", "side")
	if err != nil || len(files) != 1 || files[0].NewPath != "lib" || files[0].OldPath != "lib" || files[0].IsNew || files[0].IsDelete {
		t.Errorf("files = %+v, %v", files, err)
	}
	diff, err := code.GetPullDiff(ctx, v, "main", "side")
	if err != nil || len(diff.Files) != 1 || diff.Files[0].DisplayPath() != "lib" {
		t.Errorf("diff = %+v, %v", diff, err)
	}
	var out bytes.Buffer
	if err := code.WriteCommitPatch(ctx, v, side.String(), PatchFormatMail, &out); err != nil || !strings.Contains(out.String(), " lib ") {
		t.Errorf("patch = %q, %v", out.String(), err)
	}
}

func TestDiffSlots(t *testing.T) {
	code, git := newDiskRepo(t)
	st, v := git.Storer, FullViewOf("o", "r")
	base := commitAt(t, st, 1, map[string]string{"a": "a\n"})
	small := commitAt(t, st, 2, map[string]string{"a": "b\n"}, base)
	large := commitAt(t, st, 3, map[string]string{"a": strings.Repeat("b\n", smallDiffLines+1)}, base)
	many := &object.Tree{}
	for i := range smallDiffFiles + 1 {
		many.Entries = append(many.Entries, object.TreeEntry{Name: fmt.Sprintf("f%05d", i), Mode: filemode.Regular, Hash: putBlob(t, st, "x")})
	}
	for name, h := range map[string]plumbing.Hash{"main": base, "small": small, "large": large, "many": commitOfTree(t, st, putObject(t, st, many), base)} {
		setRef(t, st, "refs/heads/"+name, h)
	}
	diff := func(ctx context.Context, head string) error {
		_, err := code.GetPullDiff(ctx, v, "main", head)
		return err
	}

	for range cap(diffSlots) {
		diffSlots <- struct{}{}
	}
	if err := diff(t.Context(), "small"); err != nil {
		t.Errorf("small diff: %v, want it not to wait", err)
	}
	soon, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := diff(soon, "large"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("large diff: %v, want it to wait as long as its request lives", err)
	}
	waiting := make(chan error)
	go func() { waiting <- diff(t.Context(), "large") }()
	<-diffSlots
	if err := <-waiting; err != nil {
		t.Errorf("after a slot came free: %v", err)
	}
	<-diffSlots

	ctx, free := HoldDiffSlot(t.Context())
	for _, head := range []string{"many", "large", "large"} {
		if err := diff(ctx, head); err != nil {
			t.Fatal(err)
		}
		if n := len(diffSlots); n != 1 {
			t.Errorf("after %s the request holds %d slots, want 1", head, n)
		}
	}
	free()
	free()
	if n := len(diffSlots); n != 0 {
		t.Errorf("%d slots still taken", n)
	}
	if err := takeDiffSlot(ctx); err == nil {
		t.Error("took a slot nothing would free")
	}
}

func TestPullConflicts_TooLargeTogether(t *testing.T) {
	code, git := newDiskRepo(t)
	st := git.Storer
	version := func(side string) map[string]*fixtureFile {
		files := map[string]*fixtureFile{}
		for i := range 4 {
			files[fmt.Sprintf("f%d", i)] = reg(side + "\n" + strings.Repeat("\n", maxResolvableTotalLines/10))
		}
		return files
	}
	mb := commitTree(t, git, version("m"))
	setRef(t, st, "refs/heads/main", commitTree(t, git, version("b"), mb))
	setRef(t, st, "refs/heads/side", commitTree(t, git, version("h"), mb))
	got, err := code.PullConflicts(t.Context(), FullViewOf("o", "r"), "main", "side")
	if err != nil || got.Unresolvable.Cause != "the conflicting files are too large together" || got.Files != nil {
		t.Errorf("got %+v, %v", got.Unresolvable, err)
	}
	if n := len(diffSlots); n != 0 {
		t.Errorf("%d slots still taken", n)
	}
}
