package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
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
func (s *CodeService) PullConflicts(ctx context.Context, owner, repoName, base, head string) (PullConflicts, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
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
	if len(conflicts) > maxResolvableFiles {
		out.Unresolvable = Unresolvable{Cause: "more than 50 files conflict"}
		return out, nil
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
			out.Unresolvable = Unresolvable{Path: p, Cause: cause}
			return out, nil
		}
		out.Files = append(out.Files, f)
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
	mbSize := int64(0)
	if inMB {
		if mbSize, err = blobSize(repo, m.hash); err != nil {
			return f, "", err
		}
	}
	oversize := max(f.HeadSize, f.BaseSize, mbSize) > maxResolvableBytes
	mbText, headText, baseText, binary, err := readTexts(repo, m.hash, inMB, h.hash, b.hash)
	if err != nil {
		return f, "", err
	}
	if binary {
		f.Kind = ConflictBinary
		return f, "", nil
	}
	if oversize {
		return f, "a text file is over 1 MiB", nil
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
// only sniffed, and comes back empty: the caller refuses it by size.
func readTexts(repo *gogit.Repository, mbHash plumbing.Hash, inMB bool, headHash, baseHash plumbing.Hash) (mb, head, base string, binary bool, err error) {
	read := func(h plumbing.Hash, ok bool) (string, bool, error) {
		if !ok {
			return "", false, nil
		}
		blob, err := repo.BlobObject(h)
		if err != nil {
			return "", false, err
		}
		r, err := blob.Reader()
		if err != nil {
			return "", false, err
		}
		defer func() { _ = r.Close() }()
		if blob.Size > maxResolvableBytes {
			// Only the sniff window: the caller refuses a large text file by size, but a large binary is still a choice.
			sniff, err := io.ReadAll(io.LimitReader(r, binarySniffBytes))
			return "", bytes.IndexByte(sniff, 0) >= 0, err
		}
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

// Choice names how one conflicting path is resolved.
type Choice string

const (
	ChoiceHead    Choice = "head"    // the head branch's version, or its deletion
	ChoiceBase    Choice = "base"    // the base branch's version, or its deletion
	ChoiceDelete  Choice = "delete"  // remove the file; only for a modify/delete conflict
	ChoiceContent Choice = "content" // the supplied text; only for a text conflict
)

// ConflictResolution settles one path of PullConflicts.
type ConflictResolution struct {
	Path    string
	Choice  Choice
	Content string
}

// ErrResolutionMismatch means the resolutions don't match the conflicts at the tips they were made against.
var ErrResolutionMismatch = errors.New("the resolutions don't match the conflicting files")

// ErrConflictsUnresolvable means a conflict the browser can't express; its message names the cause.
var ErrConflictsUnresolvable = errors.New("these conflicts can't be resolved in the browser")

// ResolvePullConflicts merges base into head as one commit on head: the files only head changed carry over, and each
// conflicting path takes its resolution. It is refused with ErrRefMoved when either tip is no longer the one the
// resolutions were made against, and with ErrResolutionMismatch unless every conflicting path, and only those, is
// resolved by a choice its kind allows. A refusal moves no ref.
func (s *CodeService) ResolvePullConflicts(ctx context.Context, owner, repoName, base, head string, baseTip, headTip plumbing.Hash, author GitAuthor, message string, resolutions []ConflictResolution, check RefCheck) (RefUpdate, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return RefUpdate{}, err
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return RefUpdate{}, err
	}
	if baseCommit.Hash != baseTip {
		return RefUpdate{}, ErrRefMoved
	}
	headCommit, err := resolveHead(repo, head, headTip)
	if err != nil {
		return RefUpdate{}, err
	}
	conflicts, err := pullConflictsAt(repo, baseCommit, headCommit)
	if err != nil {
		return RefUpdate{}, err
	}
	if conflicts.Unresolvable.Cause != "" {
		return RefUpdate{}, fmt.Errorf("%w: %s", ErrConflictsUnresolvable, conflicts.Unresolvable.Cause)
	}
	if len(conflicts.Files) == 0 {
		return RefUpdate{}, ErrBranchUpToDate
	}
	mb, err := findMergeBase(repo, baseCommit, headCommit)
	if err != nil {
		return RefUpdate{}, err
	}
	sides, err := flattenSides(mb, baseCommit, headCommit)
	if err != nil {
		return RefUpdate{}, err
	}

	merged := maps.Clone(sides.base)
	inConflict := map[string]bool{}
	for _, f := range conflicts.Files {
		inConflict[f.Path] = true
	}
	for p := range changedPaths(sides.mb, sides.head) {
		if inConflict[p] {
			continue
		}
		if mf, ok := sides.head[p]; ok {
			merged[p] = mf
		} else {
			delete(merged, p)
		}
	}
	if err := applyResolutions(repo, merged, sides, conflicts.Files, resolutions); err != nil {
		return RefUpdate{}, err
	}
	treeHash, err := buildTree(repo, merged)
	if err != nil {
		return RefUpdate{}, err
	}

	if message == "" {
		message = DefaultUpdateBranchMessage(base, head)
	}
	commit := &object.Commit{
		Author:       author.signature(time.Now()),
		Message:      message,
		TreeHash:     treeHash,
		ParentHashes: []plumbing.Hash{headCommit.Hash, baseCommit.Hash},
	}
	newHash, err := s.commits.store(ctx, repo.Storer, commit)
	if err != nil {
		return RefUpdate{}, err
	}
	if check != nil {
		if err := check(repo, headCommit.Hash, newHash); err != nil {
			return RefUpdate{}, err
		}
	}
	if err := gitref.Move(repo.Storer, plumbing.NewBranchReferenceName(head), headCommit.Hash, newHash); err != nil {
		return RefUpdate{}, err
	}
	return RefUpdate{Branch: head, Old: headCommit.Hash, New: newHash}, nil
}

// applyResolutions writes each resolution into merged, refusing a set that isn't exactly the conflicting files.
func applyResolutions(repo *gogit.Repository, merged map[string]mergeFile, sides conflictSides, files []ConflictFile, resolutions []ConflictResolution) error {
	byPath := make(map[string]ConflictResolution, len(resolutions))
	for _, r := range resolutions {
		if _, dup := byPath[r.Path]; dup {
			return fmt.Errorf("%w: %s is resolved twice", ErrResolutionMismatch, r.Path)
		}
		byPath[r.Path] = r
	}
	if len(byPath) != len(files) {
		return fmt.Errorf("%w: %d files conflict, %d resolved", ErrResolutionMismatch, len(files), len(byPath))
	}
	for _, f := range files {
		r, ok := byPath[f.Path]
		if !ok {
			return fmt.Errorf("%w: %s is not resolved", ErrResolutionMismatch, f.Path)
		}
		switch r.Choice {
		case ChoiceHead, ChoiceBase:
			side := sides.head
			if r.Choice == ChoiceBase {
				side = sides.base
			}
			if mf, ok := side[f.Path]; ok {
				merged[f.Path] = mf
			} else {
				delete(merged, f.Path)
			}
		case ChoiceDelete:
			if f.Kind != ConflictModifyDelete {
				return fmt.Errorf("%w: %s can't be deleted", ErrResolutionMismatch, f.Path)
			}
			delete(merged, f.Path)
		case ChoiceContent:
			if f.Kind != ConflictText || len(r.Content) > maxResolvableBytes {
				return fmt.Errorf("%w: %s can't take edited content", ErrResolutionMismatch, f.Path)
			}
			hash, err := writeBlob(repo, []byte(r.Content))
			if err != nil {
				return err
			}
			merged[f.Path] = mergeFile{hash: hash, mode: f.HeadMode}
		default:
			return fmt.Errorf("%w: unknown choice %q for %s", ErrResolutionMismatch, r.Choice, f.Path)
		}
	}
	return nil
}
