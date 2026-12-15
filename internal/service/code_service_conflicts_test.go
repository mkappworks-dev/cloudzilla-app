package service

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// fixtureFile is one path of a fixture commit; a nil map entry means the path is absent.
type fixtureFile struct {
	content string
	mode    filemode.FileMode
}

func reg(content string) *fixtureFile { return &fixtureFile{content, filemode.Regular} }

// commitTree writes a commit holding exactly files on top of parents and returns it.
func commitTree(t *testing.T, repo *gogit.Repository, files map[string]*fixtureFile, parents ...plumbing.Hash) plumbing.Hash {
	t.Helper()
	flat := map[string]mergeFile{}
	for p, f := range files {
		if f != nil {
			flat[p] = mergeFile{hash: putBlob(t, repo.Storer, f.content), mode: f.mode}
		}
	}
	tree, err := buildTree(repo, flat)
	if err != nil {
		t.Fatalf("buildTree: %v", err)
	}
	sig := object.Signature{Name: "T", Email: "t@example.com", When: time.Unix(1_700_000_000+int64(len(parents)), 0).UTC()}
	return putObject(t, repo.Storer, &object.Commit{Author: sig, Committer: sig, Message: "c", TreeHash: tree, ParentHashes: parents})
}

// conflictFixture is a bare repo "alice/cf" with main and feature diverging over every kind of conflict.
func conflictFixture(t *testing.T) (svc *CodeService, repo *gogit.Repository, mergeBase, mainTip, featureTip plumbing.Hash) {
	t.Helper()
	svc, _, _, bareDir := mergeabilityTestRepo(t, "alice", "cf")
	repo, err := gogit.PlainOpen(bareDir)
	if err != nil {
		t.Fatal(err)
	}
	exec := &fixtureFile{"#!/bin/sh\n", filemode.Executable}
	mergeBase = commitTree(t, repo, map[string]*fixtureFile{
		"scopes.go": reg("a\nb\nc\n"), "gone.md": reg("x\n"), "img.png": reg("\x00A"), "run.sh": reg("#!/bin/sh\n"),
		"same.txt": reg("a\n"), "auto.txt": reg("1\n2\n3\n4\n5\n"), "keep.txt": reg("k\n"),
	})
	featureTip = commitTree(t, repo, map[string]*fixtureFile{
		"scopes.go": reg("a\nH\nc\n"), "gone.md": reg("x edited\n"), "img.png": reg("\x00H"), "run.sh": exec,
		"same.txt": reg("S\n"), "auto.txt": reg("ONE\n2\n3\n4\n5\n"), "keep.txt": reg("k\n"),
	}, mergeBase)
	mainTip = commitTree(t, repo, map[string]*fixtureFile{
		"scopes.go": reg("a\nO\nc\n"), "gone.md": nil, "img.png": reg("\x00B"), "run.sh": reg("#!/bin/sh\necho hi\n"),
		"same.txt": reg("S\n"), "auto.txt": reg("1\n2\n3\n4\nFIVE\n"), "keep.txt": reg("k\n"),
	}, mergeBase)
	setRef(t, repo.Storer, "refs/heads/main", mainTip)
	setRef(t, repo.Storer, "refs/heads/feature", featureTip)
	return svc, repo, mergeBase, mainTip, featureTip
}

func TestPullConflicts_ClassifiesEveryKind(t *testing.T) {
	t.Parallel()
	svc, _, _, mainTip, featureTip := conflictFixture(t)

	got, err := svc.PullConflicts(context.Background(), "alice", "cf", "main", "feature")
	if err != nil {
		t.Fatalf("PullConflicts: %v", err)
	}
	if got.BaseTip != mainTip || got.HeadTip != featureTip {
		t.Errorf("tips = %s %s, want %s %s", got.BaseTip, got.HeadTip, mainTip, featureTip)
	}
	if got.Unresolvable.Cause != "" {
		t.Errorf("Unresolvable = %+v, want none", got.Unresolvable)
	}

	m, err := svc.Mergeability(context.Background(), "alice", "cf", "main", "feature")
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	kinds := map[string]ConflictFile{}
	for _, f := range got.Files {
		paths = append(paths, f.Path)
		kinds[f.Path] = f
	}
	if !slices.Equal(paths, m.ConflictPaths) {
		t.Errorf("paths = %v, Mergeability.ConflictPaths = %v", paths, m.ConflictPaths)
	}

	want := map[string]ConflictKind{
		"scopes.go": ConflictText, "auto.txt": ConflictText, "same.txt": ConflictText, "img.png": ConflictBinary,
		"gone.md": ConflictModifyDelete, "run.sh": ConflictMode,
	}
	for p, k := range want {
		if kinds[p].Kind != k {
			t.Errorf("%s kind = %q, want %q", p, kinds[p].Kind, k)
		}
	}
	if f := kinds["scopes.go"]; f.MergedAutomatically || countConflicts(f.Chunks) != 1 {
		t.Errorf("scopes.go: auto=%v conflicts=%d, want one real conflict", f.MergedAutomatically, countConflicts(f.Chunks))
	}
	if f := kinds["auto.txt"]; !f.MergedAutomatically {
		t.Errorf("auto.txt edits don't overlap, want MergedAutomatically")
	}
	if f := kinds["same.txt"]; !f.MergedAutomatically {
		t.Errorf("same.txt has identical edits, want MergedAutomatically")
	}
	if f := kinds["gone.md"]; f.DeletedOn != "base" {
		t.Errorf("gone.md DeletedOn = %q, want base", f.DeletedOn)
	}
}

func countConflicts(chunks []Merge3Chunk) int {
	n := 0
	for _, c := range chunks {
		if c.Conflict {
			n++
		}
	}
	return n
}

func TestPullConflicts_WritesNothing(t *testing.T) {
	t.Parallel()
	svc, _, _, _, _ := conflictFixture(t)
	before := countFiles(t, svc.cfg.ReposRoot)
	if _, err := svc.PullConflicts(context.Background(), "alice", "cf", "main", "feature"); err != nil {
		t.Fatal(err)
	}
	if after := countFiles(t, svc.cfg.ReposRoot); after != before {
		t.Errorf("object store grew from %d to %d files", before, after)
	}
}

func TestPullConflicts_Unresolvable(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		mb, head, bs map[string]*fixtureFile
		wantPath     string
		wantCause    string
	}{
		{"file against a directory",
			map[string]*fixtureFile{"a.txt": reg("1\n")},
			map[string]*fixtureFile{"a.txt": reg("1\n"), "lib": reg("file\n")},
			map[string]*fixtureFile{"a.txt": reg("1\n"), "lib/x": reg("x\n")},
			"lib", "a file against a directory"},
		{"symlink",
			map[string]*fixtureFile{"l": reg("t1")},
			map[string]*fixtureFile{"l": {"t2", filemode.Symlink}},
			map[string]*fixtureFile{"l": {"t3", filemode.Symlink}},
			"l", "a symlink or submodule"},
		{"over 1 MiB",
			map[string]*fixtureFile{"big.txt": reg("a\n")},
			map[string]*fixtureFile{"big.txt": reg(strings.Repeat("h\n", 600_000))},
			map[string]*fixtureFile{"big.txt": reg("b\n")},
			"big.txt", "over 1 MiB"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc, _, _, bareDir := mergeabilityTestRepo(t, "alice", "u")
			repo, err := gogit.PlainOpen(bareDir)
			if err != nil {
				t.Fatal(err)
			}
			mb := commitTree(t, repo, tt.mb)
			setRef(t, repo.Storer, "refs/heads/main", commitTree(t, repo, tt.bs, mb))
			setRef(t, repo.Storer, "refs/heads/feature", commitTree(t, repo, tt.head, mb))
			got, err := svc.PullConflicts(context.Background(), "alice", "u", "main", "feature")
			if err != nil {
				t.Fatal(err)
			}
			if got.Unresolvable.Path != tt.wantPath || !strings.Contains(got.Unresolvable.Cause, tt.wantCause) {
				t.Errorf("Unresolvable = %+v, want %q at %q", got.Unresolvable, tt.wantCause, tt.wantPath)
			}
		})
	}
}

func TestPullConflicts_MoreThan50FilesIsUnresolvable(t *testing.T) {
	t.Parallel()
	svc, _, _, bareDir := mergeabilityTestRepo(t, "alice", "many")
	repo, err := gogit.PlainOpen(bareDir)
	if err != nil {
		t.Fatal(err)
	}
	mb, head, base := map[string]*fixtureFile{}, map[string]*fixtureFile{}, map[string]*fixtureFile{}
	for i := range 51 {
		p := "f" + string(rune('a'+i/26)) + string(rune('a'+i%26)) + ".txt"
		mb[p], head[p], base[p] = reg("0\n"), reg("h\n"), reg("b\n")
	}
	m := commitTree(t, repo, mb)
	setRef(t, repo.Storer, "refs/heads/main", commitTree(t, repo, base, m))
	setRef(t, repo.Storer, "refs/heads/feature", commitTree(t, repo, head, m))
	got, err := svc.PullConflicts(context.Background(), "alice", "many", "main", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Unresolvable.Cause, "more than 50") {
		t.Errorf("Unresolvable = %+v, want the 50-file cause", got.Unresolvable)
	}
}

func TestPullConflicts_LargeBinaryIsAChoiceNotUnresolvable(t *testing.T) {
	t.Parallel()
	svc, _, _, bareDir := mergeabilityTestRepo(t, "alice", "bin")
	repo, err := gogit.PlainOpen(bareDir)
	if err != nil {
		t.Fatal(err)
	}
	big := func(b byte) string { return "\x00" + strings.Repeat(string([]byte{b}), 2<<20) }
	mb := commitTree(t, repo, map[string]*fixtureFile{"big.bin": reg(big('a'))})
	setRef(t, repo.Storer, "refs/heads/main", commitTree(t, repo, map[string]*fixtureFile{"big.bin": reg(big('b'))}, mb))
	setRef(t, repo.Storer, "refs/heads/feature", commitTree(t, repo, map[string]*fixtureFile{"big.bin": reg(big('h'))}, mb))
	got, err := svc.PullConflicts(context.Background(), "alice", "bin", "main", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if got.Unresolvable.Cause != "" || len(got.Files) != 1 || got.Files[0].Kind != ConflictBinary {
		t.Errorf("got %+v, want one binary file", got)
	}
}

func TestPullConflicts_OversizedMergeBaseIsUnresolvable(t *testing.T) {
	t.Parallel()
	svc, _, _, bareDir := mergeabilityTestRepo(t, "alice", "mbbig")
	repo, err := gogit.PlainOpen(bareDir)
	if err != nil {
		t.Fatal(err)
	}
	mb := commitTree(t, repo, map[string]*fixtureFile{"t.txt": reg(strings.Repeat("a\n", 600_000))})
	setRef(t, repo.Storer, "refs/heads/main", commitTree(t, repo, map[string]*fixtureFile{"t.txt": reg("b\n")}, mb))
	setRef(t, repo.Storer, "refs/heads/feature", commitTree(t, repo, map[string]*fixtureFile{"t.txt": reg("h\n")}, mb))
	got, err := svc.PullConflicts(context.Background(), "alice", "mbbig", "main", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Unresolvable.Cause, "over 1 MiB") {
		t.Errorf("Unresolvable = %+v, want the size cause", got.Unresolvable)
	}
}
