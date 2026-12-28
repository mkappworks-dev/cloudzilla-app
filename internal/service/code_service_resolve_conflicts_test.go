package service

import (
	"context"
	"errors"
	"io"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
)

var resolver = GitAuthor{Name: "Riley", Email: "riley@example.com"}

func fixtureResolutions() []ConflictResolution {
	return []ConflictResolution{
		{Path: "scopes.go", Choice: ChoiceContent, Content: "a\nH and O\nc\n"},
		{Path: "auto.txt", Choice: ChoiceContent, Content: "ONE\n2\n3\n4\nFIVE\n"},
		{Path: "same.txt", Choice: ChoiceContent, Content: "S\n"},
		{Path: "img.png", Choice: ChoiceHead},
		{Path: "gone.md", Choice: ChoiceDelete},
		{Path: "run.sh", Choice: ChoiceBase},
	}
}

func readBlobAt(t *testing.T, repo *gogit.Repository, commit plumbing.Hash, path string) (string, filemode.FileMode, bool) {
	t.Helper()
	c, err := repo.CommitObject(commit)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := c.Tree()
	if err != nil {
		t.Fatal(err)
	}
	e, err := tree.FindEntry(path)
	if err != nil {
		return "", 0, false
	}
	blob, err := repo.BlobObject(e.Hash)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := blob.Reader()
	defer func() { _ = r.Close() }()
	data, _ := io.ReadAll(r)
	return string(data), e.Mode, true
}

func TestResolvePullConflicts_WritesMergeCommitOnHead(t *testing.T) {
	t.Parallel()
	svc, repo, _, mainTip, featureTip := conflictFixture(t)

	upd, err := svc.ResolvePullConflicts(context.Background(), FullViewOf("alice", "cf"), "main", "feature", mainTip, featureTip, resolver, "", fixtureResolutions(), nil)
	if err != nil {
		t.Fatalf("ResolvePullConflicts: %v", err)
	}
	if upd.Branch != "feature" || upd.Old != featureTip {
		t.Errorf("RefUpdate = %+v", upd)
	}
	commit, err := repo.CommitObject(upd.New)
	if err != nil {
		t.Fatal(err)
	}
	if len(commit.ParentHashes) != 2 || commit.ParentHashes[0] != featureTip || commit.ParentHashes[1] != mainTip {
		t.Errorf("parents = %v, want [head base]", commit.ParentHashes)
	}
	if commit.Author.Name != "Riley" || commit.Message != "Merge branch 'main' into 'feature'" {
		t.Errorf("author %q message %q", commit.Author.Name, commit.Message)
	}
	ref, _ := repo.Reference("refs/heads/feature", true)
	if ref.Hash() != upd.New {
		t.Errorf("feature points at %s, want %s", ref.Hash(), upd.New)
	}

	for path, want := range map[string]string{"scopes.go": "a\nH and O\nc\n", "img.png": "\x00H", "run.sh": "#!/bin/sh\necho hi\n", "keep.txt": "k\n"} {
		if got, _, ok := readBlobAt(t, repo, upd.New, path); !ok || got != want {
			t.Errorf("%s = %q (present %v), want %q", path, got, ok, want)
		}
	}
	if _, _, ok := readBlobAt(t, repo, upd.New, "gone.md"); ok {
		t.Errorf("gone.md should be deleted")
	}

	m, err := svc.Mergeability(context.Background(), FullViewOf("alice", "cf"), "main", "feature")
	if err != nil {
		t.Fatal(err)
	}
	if m.HasConflicts || m.Behind != 0 {
		t.Errorf("after resolving: %+v, want no conflicts and not behind", m)
	}
}

func TestResolvePullConflicts_CarriesOverNonConflictingHeadChanges(t *testing.T) {
	t.Parallel()
	svc, repo, mergeBase, _, _ := conflictFixture(t)
	head := commitTree(t, repo, map[string]*fixtureFile{
		"scopes.go": reg("a\nH\nc\n"), "gone.md": reg("x edited\n"), "img.png": reg("\x00H"), "run.sh": {"#!/bin/sh\n", filemode.Executable},
		"same.txt": reg("S\n"), "auto.txt": reg("ONE\n2\n3\n4\n5\n"), "keep.txt": reg("k\n"), "only-head.txt": reg("new\n"),
	}, mergeBase)
	setRef(t, repo.Storer, "refs/heads/feature", head)
	mainTip, _ := repo.ResolveRevision("main")

	upd, err := svc.ResolvePullConflicts(context.Background(), FullViewOf("alice", "cf"), "main", "feature", *mainTip, head, resolver, "Merge it", fixtureResolutions(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _, ok := readBlobAt(t, repo, upd.New, "only-head.txt"); !ok || got != "new\n" {
		t.Errorf("only-head.txt = %q (present %v)", got, ok)
	}
	c, _ := repo.CommitObject(upd.New)
	if c.Message != "Merge it" {
		t.Errorf("message = %q", c.Message)
	}
}

func TestResolvePullConflicts_Refusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("moved head", func(t *testing.T) {
		t.Parallel()
		svc, repo, _, mainTip, featureTip := conflictFixture(t)
		moved := commitTree(t, repo, map[string]*fixtureFile{"x": reg("1\n")}, featureTip)
		setRef(t, repo.Storer, "refs/heads/feature", moved)
		_, err := svc.ResolvePullConflicts(ctx, FullViewOf("alice", "cf"), "main", "feature", mainTip, featureTip, resolver, "", fixtureResolutions(), nil)
		assertRefusedAndUnmoved(t, repo, err, ErrRefMoved, "refs/heads/feature", moved)
	})
	t.Run("moved base", func(t *testing.T) {
		t.Parallel()
		svc, repo, _, mainTip, featureTip := conflictFixture(t)
		setRef(t, repo.Storer, "refs/heads/main", commitTree(t, repo, map[string]*fixtureFile{"x": reg("1\n")}, mainTip))
		_, err := svc.ResolvePullConflicts(ctx, FullViewOf("alice", "cf"), "main", "feature", mainTip, featureTip, resolver, "", fixtureResolutions(), nil)
		assertRefusedAndUnmoved(t, repo, err, ErrRefMoved, "refs/heads/feature", featureTip)
	})
	t.Run("missing path", func(t *testing.T) {
		t.Parallel()
		svc, repo, _, mainTip, featureTip := conflictFixture(t)
		_, err := svc.ResolvePullConflicts(ctx, FullViewOf("alice", "cf"), "main", "feature", mainTip, featureTip, resolver, "", fixtureResolutions()[1:], nil)
		assertRefusedAndUnmoved(t, repo, err, ErrResolutionMismatch, "refs/heads/feature", featureTip)
	})
	t.Run("extra path", func(t *testing.T) {
		t.Parallel()
		svc, repo, _, mainTip, featureTip := conflictFixture(t)
		res := append(fixtureResolutions(), ConflictResolution{Path: "keep.txt", Choice: ChoiceBase})
		_, err := svc.ResolvePullConflicts(ctx, FullViewOf("alice", "cf"), "main", "feature", mainTip, featureTip, resolver, "", res, nil)
		assertRefusedAndUnmoved(t, repo, err, ErrResolutionMismatch, "refs/heads/feature", featureTip)
	})
	t.Run("content on a binary file", func(t *testing.T) {
		t.Parallel()
		svc, repo, _, mainTip, featureTip := conflictFixture(t)
		res := fixtureResolutions()
		res[3] = ConflictResolution{Path: "img.png", Choice: ChoiceContent, Content: "x"}
		_, err := svc.ResolvePullConflicts(ctx, FullViewOf("alice", "cf"), "main", "feature", mainTip, featureTip, resolver, "", res, nil)
		assertRefusedAndUnmoved(t, repo, err, ErrResolutionMismatch, "refs/heads/feature", featureTip)
	})
	t.Run("content over 1 MiB", func(t *testing.T) {
		t.Parallel()
		svc, repo, _, mainTip, featureTip := conflictFixture(t)
		res := fixtureResolutions()
		res[0].Content = string(make([]byte, 1<<20+1))
		_, err := svc.ResolvePullConflicts(ctx, FullViewOf("alice", "cf"), "main", "feature", mainTip, featureTip, resolver, "", res, nil)
		assertRefusedAndUnmoved(t, repo, err, ErrResolutionMismatch, "refs/heads/feature", featureTip)
	})
	t.Run("check refuses", func(t *testing.T) {
		t.Parallel()
		svc, repo, _, mainTip, featureTip := conflictFixture(t)
		boom := errors.New("protected")
		check := func(*gogit.Repository, plumbing.Hash, plumbing.Hash) error { return boom }
		_, err := svc.ResolvePullConflicts(ctx, FullViewOf("alice", "cf"), "main", "feature", mainTip, featureTip, resolver, "", fixtureResolutions(), check)
		assertRefusedAndUnmoved(t, repo, err, boom, "refs/heads/feature", featureTip)
	})
}

func assertRefusedAndUnmoved(t *testing.T, repo *gogit.Repository, err, want error, ref string, at plumbing.Hash) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("err = %v, want %v", err, want)
	}
	got, rerr := repo.Reference(plumbing.ReferenceName(ref), true)
	if rerr != nil || got.Hash() != at {
		t.Errorf("%s = %v, want it unmoved at %s", ref, got, at)
	}
}
