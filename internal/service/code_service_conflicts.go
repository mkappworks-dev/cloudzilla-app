package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

type ConflictKind string

const (
	ConflictText         ConflictKind = "text"
	ConflictBinary       ConflictKind = "binary"
	ConflictModifyDelete ConflictKind = "modify-delete"
	ConflictMode         ConflictKind = "mode"
)

const (
	maxResolvableBytes = 1 << 20
	maxResolvableFiles = 50
)

// ConflictFile is one path both branches changed, as the resolver offers it. Head is the pull request's head branch and
// Base the branch it merges into; their blobs are the zero hash where the side deleted the path.
type ConflictFile struct {
	Path                string
	Kind                ConflictKind
	MergeBaseBlob       plumbing.Hash
	HeadBlob, BaseBlob  plumbing.Hash
	HeadMode, BaseMode  filemode.FileMode
	HeadSize, BaseSize  int64
	Chunks              []Merge3Chunk // text only
	MergedAutomatically bool          // no overlapping hunk, or both sides made the same change
	DeletedOn           string        // "head" or "base" for ConflictModifyDelete
}

// Unresolvable names the first conflict the browser can't express, empty when there is none.
type Unresolvable struct{ Path, Cause string }

// PullConflicts is the conflict set of merging base into head, at the tips it was read from.
type PullConflicts struct {
	BaseTip, HeadTip plumbing.Hash
	Files            []ConflictFile
	Unresolvable     Unresolvable
}

// PullConflicts classifies each path both branches changed, the set Mergeability.ConflictPaths counts. It writes
// nothing.
func (s *CodeService) PullConflicts(_ context.Context, owner, repoName, base, head string) (PullConflicts, error) {
	repo, err := s.openRepo(owner, repoName)
	if err != nil {
		return PullConflicts{}, err
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return PullConflicts{}, err
	}
	headCommit, _, err := resolveRef(repo, head)
	if err != nil {
		return PullConflicts{}, err
	}
	return pullConflictsAt(repo, baseCommit, headCommit)
}

func pullConflictsAt(repo *gogit.Repository, baseCommit, headCommit *object.Commit) (PullConflicts, error) {
	out := PullConflicts{BaseTip: baseCommit.Hash, HeadTip: headCommit.Hash}
	mb, err := findMergeBase(repo, baseCommit, headCommit)
	if errors.Is(err, ErrNoCommonAncestor) {
		out.Unresolvable = Unresolvable{Cause: "the branches share no history"}
		return out, nil
	}
	if err != nil {
		return out, err
	}
	_, conflicts, err := mergeFilesDetailed(mb, baseCommit, headCommit)
	if err != nil {
		return out, err
	}
	sides, err := flattenSides(mb, baseCommit, headCommit)
	if err != nil {
		return out, err
	}
	for _, p := range conflicts {
		f, cause, err := classifyConflict(repo, p, sides)
		if err != nil {
			return out, err
		}
		if cause != "" {
			if out.Unresolvable.Cause == "" {
				out.Unresolvable = Unresolvable{Path: p, Cause: cause}
			}
			continue
		}
		out.Files = append(out.Files, f)
	}
	if out.Unresolvable.Cause == "" && len(conflicts) > maxResolvableFiles {
		out.Unresolvable = Unresolvable{Cause: "more than 50 files conflict"}
	}
	return out, nil
}

type conflictSides struct{ mb, head, base map[string]mergeFile }

func flattenSides(mb, baseCommit, headCommit *object.Commit) (conflictSides, error) {
	var s conflictSides
	for _, x := range []struct {
		c   *object.Commit
		dst *map[string]mergeFile
	}{{mb, &s.mb}, {headCommit, &s.head}, {baseCommit, &s.base}} {
		tree, err := x.c.Tree()
		if err != nil {
			return s, err
		}
		if *x.dst, err = flattenTree(tree); err != nil {
			return s, err
		}
	}
	return s, nil
}

// classifyConflict returns the file, or a non-empty cause when the browser can't resolve it.
func classifyConflict(repo *gogit.Repository, p string, s conflictSides) (ConflictFile, string, error) {
	m, inMB := s.mb[p]
	h, inHead := s.head[p]
	b, inBase := s.base[p]
	for _, x := range []struct {
		f  mergeFile
		ok bool
	}{{m, inMB}, {h, inHead}, {b, inBase}} {
		if x.ok && (x.f.mode == filemode.Symlink || x.f.mode == filemode.Submodule) {
			return ConflictFile{}, "a symlink or submodule conflicts", nil
		}
	}
	changed := func(side mergeFile, in bool) bool { return in != inMB || in && side != m }
	if !changed(h, inHead) || !changed(b, inBase) {
		return ConflictFile{}, "a file against a directory conflicts", nil
	}

	f := ConflictFile{Path: p, MergeBaseBlob: m.hash, HeadBlob: h.hash, BaseBlob: b.hash, HeadMode: h.mode, BaseMode: b.mode}
	switch {
	case !inHead && !inBase:
		f.Kind, f.MergedAutomatically = ConflictModifyDelete, true
		return f, "", nil
	case !inHead || !inBase:
		f.Kind, f.DeletedOn = ConflictModifyDelete, "head"
		if !inBase {
			f.DeletedOn = "base"
		}
		return f, "", nil
	}
	var err error
	if f.HeadSize, err = blobSize(repo, h.hash); err != nil {
		return f, "", err
	}
	if f.BaseSize, err = blobSize(repo, b.hash); err != nil {
		return f, "", err
	}
	switch {
	case h == b:
		f.Kind, f.MergedAutomatically = ConflictText, true
		return f, "", nil
	case h.mode != b.mode:
		f.Kind = ConflictMode
		return f, "", nil
	}
	mbText, headText, baseText, binary, err := readTexts(repo, m.hash, inMB, h.hash, b.hash)
	if err != nil {
		return f, "", err
	}
	if binary {
		f.Kind = ConflictBinary
		return f, "", nil
	}
	if f.HeadSize > maxResolvableBytes || f.BaseSize > maxResolvableBytes {
		return f, "over 1 MiB", nil
	}
	f.Kind = ConflictText
	f.Chunks = Merge3(mbText, headText, baseText)
	f.MergedAutomatically = !slices.ContainsFunc(f.Chunks, func(c Merge3Chunk) bool { return c.Conflict })
	return f, "", nil
}

func blobSize(repo *gogit.Repository, h plumbing.Hash) (int64, error) {
	blob, err := repo.BlobObject(h)
	if err != nil {
		return 0, err
	}
	return blob.Size, nil
}

// readTexts reads the three blobs, reporting binary when any holds a NUL in its first 8000 bytes. A blob over 1 MiB is
// not read: the caller refuses it by size.
func readTexts(repo *gogit.Repository, mbHash plumbing.Hash, inMB bool, headHash, baseHash plumbing.Hash) (mb, head, base string, binary bool, err error) {
	read := func(h plumbing.Hash, ok bool) (string, bool, error) {
		if !ok {
			return "", false, nil
		}
		blob, err := repo.BlobObject(h)
		if err != nil {
			return "", false, err
		}
		if blob.Size > maxResolvableBytes {
			return "", false, nil
		}
		r, err := blob.Reader()
		if err != nil {
			return "", false, err
		}
		defer func() { _ = r.Close() }()
		data, err := io.ReadAll(r)
		if err != nil {
			return "", false, err
		}
		return string(data), bytes.IndexByte(data[:min(len(data), binarySniffBytes)], 0) >= 0, nil
	}
	var bm, bh, bb bool
	if mb, bm, err = read(mbHash, inMB); err != nil {
		return
	}
	if head, bh, err = read(headHash, true); err != nil {
		return
	}
	if base, bb, err = read(baseHash, true); err != nil {
		return
	}
	return mb, head, base, bm || bh || bb, nil
}
