package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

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
	// Of the text files together, all three versions counted.
	maxResolvableTotalBytes = 20 << 20
	maxResolvableTotalLines = 500_000
)

// Head is the pull request's head branch and Base the branch it merges into; their blobs are the zero hash where the
// side deleted the path.
type ConflictFile struct {
	Path                string
	Kind                ConflictKind
	MergeBaseBlob       plumbing.Hash
	HeadBlob, BaseBlob  plumbing.Hash
	HeadMode, BaseMode  filemode.FileMode
	HeadSize, BaseSize  int64
	Chunks              []Merge3Chunk
	MergedAutomatically bool
	DeletedOn           string // "head" or "base" for ConflictModifyDelete
}

type Unresolvable struct{ Path, Cause string }

type PullConflicts struct {
	BaseTip, HeadTip plumbing.Hash
	Files            []ConflictFile
	Unresolvable     Unresolvable
}

// The paths classified are the set Mergeability.ConflictPaths counts.
func (s *CodeService) PullConflicts(ctx context.Context, v RefView, base, head string) (PullConflicts, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return PullConflicts{}, err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
	if err != nil {
		return PullConflicts{}, err
	}
	headCommit, _, err := v.resolve(ctx, repo, head)
	if err != nil {
		return PullConflicts{}, err
	}
	return pullConflictsAt(ctx, repo, baseCommit, headCommit)
}

func pullConflictsAt(ctx context.Context, repo *gogit.Repository, baseCommit, headCommit *object.Commit) (PullConflicts, error) {
	out := PullConflicts{BaseTip: baseCommit.Hash, HeadTip: headCommit.Hash}
	mb, err := findMergeBase(stopping(ctx, repo), baseCommit, headCommit)
	if errors.Is(err, ErrNoCommonAncestor) {
		out.Unresolvable = Unresolvable{Cause: "the branches share no history"}
		return out, nil
	}
	if err != nil {
		return out, err
	}
	return conflictsBetween(ctx, repo, mb, baseCommit, headCommit)
}

// conflictsBetween is pullConflictsAt with the merge base given: a replayed commit's is its own parent.
func conflictsBetween(ctx context.Context, repo *gogit.Repository, mb, baseCommit, headCommit *object.Commit) (PullConflicts, error) {
	out := PullConflicts{BaseTip: baseCommit.Hash, HeadTip: headCommit.Hash}
	conflicts, sides, err := conflictingFiles(ctx, repo, mb, baseCommit, headCommit)
	if err != nil {
		return out, err
	}
	if len(conflicts) > maxResolvableFiles {
		out.Unresolvable = Unresolvable{Cause: "more than 50 files conflict"}
		return out, nil
	}
	ctx, free := HoldDiffSlot(ctx)
	defer free()
	b := &conflictBudget{ctx: ctx, bytes: maxResolvableTotalBytes, lines: maxResolvableTotalLines}
	for _, p := range conflicts {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		f, cause, err := b.classify(repo, p, sides)
		if errors.Is(err, errConflictsTooLarge) {
			out.Files, out.Unresolvable = nil, Unresolvable{Cause: "the conflicting files are too large together"}
			return out, nil
		}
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

// conflictingFiles returns the paths that conflict and, when there are few enough to resolve, what each side has there.
// Comparing their contents can take long, so that is left to the caller, without the merge slot.
func conflictingFiles(ctx context.Context, repo *gogit.Repository, mb, baseCommit, headCommit *object.Commit) ([]string, conflictSides, error) {
	free, err := mergeSlot(ctx, 0)
	if err != nil {
		return nil, conflictSides{}, err
	}
	defer free()
	_, conflicts, err := mergeFilesDetailed(ctx, repo, mb, baseCommit, headCommit)
	if err != nil || len(conflicts) > maxResolvableFiles {
		return conflicts, conflictSides{}, err
	}
	all, err := mergeSides(ctx, repo, mb, baseCommit, headCommit)
	if err != nil {
		return nil, conflictSides{}, err
	}
	at := func(files map[string]mergeFile) map[string]mergeFile {
		few := map[string]mergeFile{}
		for _, p := range conflicts {
			if f, ok := files[p]; ok {
				few[p] = f
			}
		}
		return few
	}
	return conflicts, conflictSides{mb: at(all.mb), head: at(all.head), base: at(all.base)}, nil
}

type conflictSides struct{ mb, head, base map[string]mergeFile }

var errConflictsTooLarge = errors.New("the conflicting files are too large together")

// conflictBudget is shared by the conflicting files of one merge.
type conflictBudget struct {
	ctx          context.Context
	bytes, lines int
	read         int64
}

func (b *conflictBudget) spend(texts ...string) error {
	for _, t := range texts {
		b.bytes -= len(t)
		b.lines -= strings.Count(t, "\n")
	}
	if b.bytes < 0 || b.lines < 0 {
		return errConflictsTooLarge
	}
	if maxResolvableTotalLines-b.lines > smallDiffLines {
		return takeDiffSlot(b.ctx)
	}
	return nil
}

// classify returns the file, or a non-empty cause when the browser can't resolve it.
func (b *conflictBudget) classify(repo *gogit.Repository, p string, s conflictSides) (ConflictFile, string, error) {
	m, inMB := s.mb[p]
	h, inHead := s.head[p]
	bs, inBase := s.base[p]
	for _, x := range []struct {
		f  mergeFile
		ok bool
	}{{m, inMB}, {h, inHead}, {bs, inBase}} {
		if x.ok && (x.f.mode == filemode.Symlink || x.f.mode == filemode.Submodule) {
			return ConflictFile{}, "a symlink or submodule conflicts", nil
		}
	}
	changed := func(side mergeFile, in bool) bool { return in != inMB || in && side != m }
	if !changed(h, inHead) || !changed(bs, inBase) {
		return ConflictFile{}, "a file against a directory conflicts", nil
	}

	f := ConflictFile{Path: p, MergeBaseBlob: m.hash, HeadBlob: h.hash, BaseBlob: bs.hash, HeadMode: h.mode, BaseMode: bs.mode}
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
	if f.BaseSize, err = blobSize(repo, bs.hash); err != nil {
		return f, "", err
	}
	switch {
	case h == bs:
		f.Kind, f.MergedAutomatically = ConflictText, true
		return f, "", nil
	case h.mode != bs.mode:
		f.Kind = ConflictMode
		return f, "", nil
	}
	mbSize := int64(0)
	if inMB {
		if mbSize, err = blobSize(repo, m.hash); err != nil {
			return f, "", err
		}
	}
	largest := max(f.HeadSize, f.BaseSize, mbSize)
	if largest > maxDiffFileBytes {
		// Not read to find out, but one side can be chosen whole all the same.
		f.Kind = ConflictBinary
		return f, "", nil
	}
	if b.read += f.HeadSize + f.BaseSize + mbSize; b.read > smallDiffBytes {
		if err := takeDiffSlot(b.ctx); err != nil {
			return f, "", err
		}
	}
	mbText, headText, baseText, binary, err := readTexts(repo, m.hash, inMB, h.hash, bs.hash)
	if err != nil {
		return f, "", err
	}
	if binary {
		f.Kind = ConflictBinary
		return f, "", nil
	}
	if largest > maxResolvableBytes {
		return f, "a text file is over 1 MiB", nil
	}
	if err := b.spend(mbText, headText, baseText); err != nil {
		return f, "", err
	}
	f.Kind = ConflictText
	f.Chunks = Merge3(mbText, headText, baseText)
	f.MergedAutomatically = !slices.ContainsFunc(f.Chunks, func(c Merge3Chunk) bool { return c.Conflict })
	return f, "", nil
}

func blobSize(repo *gogit.Repository, h plumbing.Hash) (int64, error) {
	return objectSize(repo.Storer, h)
}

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

type Choice string

const (
	ChoiceHead    Choice = "head"
	ChoiceBase    Choice = "base"
	ChoiceDelete  Choice = "delete"
	ChoiceContent Choice = "content"
)

type ConflictResolution struct {
	Path    string
	Choice  Choice
	Content string
}

var ErrResolutionMismatch = errors.New("the resolutions don't match the conflicting files")

var ErrConflictsUnresolvable = errors.New("these conflicts can't be resolved in the browser")

// ResolvePullConflicts merges base into head as one commit on head. It is refused with ErrRefMoved when either tip is
// no longer the one the resolutions were made against. A refusal moves no ref.
func (s *CodeService) ResolvePullConflicts(ctx context.Context, v RefView, base, head string, baseTip, headTip plumbing.Hash, author GitAuthor, message string, resolutions []ConflictResolution, check RefCheck) (RefUpdate, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return RefUpdate{}, err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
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
	return s.resolveHeadConflicts(ctx, v, repo, base, head, baseCommit, headCommit, author, message, resolutions, check)
}

// resolvableConflicts answers ErrBranchUpToDate when nothing conflicts.
func resolvableConflicts(ctx context.Context, repo *gogit.Repository, baseCommit, headCommit *object.Commit) (PullConflicts, error) {
	conflicts, err := pullConflictsAt(ctx, repo, baseCommit, headCommit)
	if err != nil {
		return PullConflicts{}, err
	}
	if conflicts.Unresolvable.Cause != "" {
		return PullConflicts{}, fmt.Errorf("%w: %s", ErrConflictsUnresolvable, conflicts.Unresolvable.Cause)
	}
	if len(conflicts.Files) == 0 {
		return PullConflicts{}, ErrBranchUpToDate
	}
	return conflicts, nil
}

func (s *CodeService) resolveHeadConflicts(ctx context.Context, v RefView, repo *gogit.Repository, base, head string, baseCommit, headCommit *object.Commit, author GitAuthor, message string, resolutions []ConflictResolution, check RefCheck) (RefUpdate, error) {
	conflicts, err := resolvableConflicts(ctx, repo, baseCommit, headCommit)
	if err != nil {
		return RefUpdate{}, err
	}
	mb, err := findMergeBase(repo, baseCommit, headCommit)
	if err != nil {
		return RefUpdate{}, err
	}
	treeHash, err := resolvedTree(ctx, repo, mb, baseCommit, headCommit, conflicts.Files, resolutions)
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
	if err := s.moveHead(ctx, v, repo, head, headCommit.Hash, newHash); err != nil {
		return RefUpdate{}, err
	}
	return RefUpdate{Branch: head, Old: headCommit.Hash, New: newHash}, nil
}

// pathClashError is a merge that would hold a file and a folder of the same name.
type pathClashError struct{ paths []string }

func (e *pathClashError) Error() string {
	return fmt.Sprintf("%s: a file against a directory conflicts (%s)", ErrConflictsUnresolvable, e.paths[0])
}

func (e *pathClashError) Unwrap() error { return ErrConflictsUnresolvable }

// resolvedTree is the merge of base and head with each of files settled by its resolution.
func resolvedTree(ctx context.Context, repo *gogit.Repository, mb, baseCommit, headCommit *object.Commit, files []ConflictFile, resolutions []ConflictResolution) (plumbing.Hash, error) {
	free, err := mergeSlot(ctx, 0)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	defer free()
	sides, err := mergeSides(ctx, repo, mb, baseCommit, headCommit)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	merged := maps.Clone(sides.base)
	inConflict := map[string]bool{}
	for _, f := range files {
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
	if err := applyResolutions(repo, merged, sides, files, resolutions); err != nil {
		return plumbing.ZeroHash, err
	}
	// mergeFilesDetailed looks for these only once no path conflicts.
	if clash := pathsUnderFile(merged); len(clash) > 0 {
		return plumbing.ZeroHash, &pathClashError{clash}
	}
	return buildTree(repo, merged)
}

// matchResolutions returns the resolutions by path, one for each of files.
func matchResolutions(files []ConflictFile, resolutions []ConflictResolution) (map[string]ConflictResolution, error) {
	byPath := make(map[string]ConflictResolution, len(resolutions))
	for _, r := range resolutions {
		if _, dup := byPath[r.Path]; dup {
			return nil, fmt.Errorf("%w: %s is resolved twice", ErrResolutionMismatch, r.Path)
		}
		byPath[r.Path] = r
	}
	if len(byPath) != len(files) {
		return nil, fmt.Errorf("%w: %d files conflict, %d resolved", ErrResolutionMismatch, len(files), len(byPath))
	}
	for _, f := range files {
		if _, ok := byPath[f.Path]; !ok {
			return nil, fmt.Errorf("%w: %s is not resolved", ErrResolutionMismatch, f.Path)
		}
	}
	return byPath, nil
}

func applyResolutions(repo *gogit.Repository, merged map[string]mergeFile, sides conflictSides, files []ConflictFile, resolutions []ConflictResolution) error {
	byPath, err := matchResolutions(files, resolutions)
	if err != nil {
		return err
	}
	for _, f := range files {
		r := byPath[f.Path]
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
