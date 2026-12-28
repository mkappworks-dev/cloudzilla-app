package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	gogitdiff "github.com/go-git/go-git/v5/plumbing/format/diff"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrNoCommonAncestor = errors.New("no common ancestor")

type PRDiffResult struct {
	Files        []FileDiff
	TotalAdded   int
	TotalDeleted int
}

type DiffStats struct {
	Files   []DiffPaths
	Added   int
	Deleted int
}

// mergeFile is a non-directory tree entry. A submodule's hash names a commit in
// the submodule's repo, not an object in this one.
type mergeFile struct {
	hash plumbing.Hash
	mode filemode.FileMode
}

func checkFastForward(repo *gogit.Repository, baseCommit, headCommit *object.Commit) bool {
	ok, err := isAncestor(repo, baseCommit, headCommit)
	return err == nil && ok
}

// pullPatch diffs head against its merge base with base, so commits that landed
// on base after head branched off don't show as reverted by the PR. Unrelated
// histories have no merge base and diff the tips.
func pullPatch(repo *gogit.Repository, base, head *object.Commit) (*object.Patch, error) {
	from, err := pullBaseCommit(repo, base, head)
	if err != nil {
		return nil, err
	}
	return from.Patch(head)
}

// pullBaseCommit is the commit a pull request's diff and left-side line numbers start from.
func pullBaseCommit(repo *gogit.Repository, base, head *object.Commit) (*object.Commit, error) {
	mb, err := findMergeBase(repo, base, head)
	if errors.Is(err, ErrNoCommonAncestor) {
		return base, nil
	}
	return mb, err
}

func (s *CodeService) GetPullDiff(ctx context.Context, v RefView, base, head string) (*PRDiffResult, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
	if err != nil {
		return nil, err
	}
	headCommit, _, err := v.resolve(ctx, repo, head)
	if err != nil {
		return nil, err
	}

	return diffCommits(repo, baseCommit, headCommit)
}

// PullSides are the commits that GetPullDiff compares.
func (s *CodeService) PullSides(ctx context.Context, v RefView, base, head string) (from, to string, err error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return "", "", err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
	if err != nil {
		return "", "", err
	}
	headCommit, _, err := v.resolve(ctx, repo, head)
	if err != nil {
		return "", "", err
	}
	fromCommit, err := pullBaseCommit(repo, baseCommit, headCommit)
	if err != nil {
		return "", "", err
	}
	return fromCommit.Hash.String(), headCommit.Hash.String(), nil
}

func diffCommits(repo *gogit.Repository, baseCommit, headCommit *object.Commit) (*PRDiffResult, error) {
	from, err := pullBaseCommit(repo, baseCommit, headCommit)
	if err != nil {
		return nil, err
	}
	patch, err := from.Patch(headCommit)
	if err != nil {
		return nil, err
	}
	oldCommit, newCommit := from.Hash.String(), headCommit.Hash.String()

	var files []FileDiff
	totalAdded, totalDeleted := 0, 0

	for _, fp := range patch.FilePatches() {
		from, to := fp.Files()
		var oldPath, newPath string
		if from != nil {
			oldPath = from.Path()
		}
		if to != nil {
			newPath = to.Path()
		}
		isNew := from == nil
		isDelete := to == nil
		if isDelete && newPath == "" {
			newPath = oldPath
		}
		if isNew && oldPath == "" {
			oldPath = newPath
		}

		fd := FileDiff{
			OldPath:   oldPath,
			NewPath:   newPath,
			IsBinary:  fp.IsBinary(),
			IsNew:     isNew,
			IsDelete:  isDelete,
			OldCommit: oldCommit,
			NewCommit: newCommit,
		}
		if from != nil {
			fd.OldBlob = from.Hash()
		}
		if to != nil {
			fd.NewBlob = to.Hash()
		}
		if !fp.IsBinary() {
			fd.Hunks = buildHunks(fp.Chunks())
			fd.NewLines = newLineCount(fp.Chunks())
			for _, h := range fd.Hunks {
				for _, l := range h.Lines {
					switch l.Type {
					case "add":
						fd.Added++
					case "del":
						fd.Deleted++
					}
				}
			}
		}
		totalAdded += fd.Added
		totalDeleted += fd.Deleted
		files = append(files, fd)
	}

	return &PRDiffResult{
		Files:        files,
		TotalAdded:   totalAdded,
		TotalDeleted: totalDeleted,
	}, nil
}

func (s *CodeService) PullDiffStats(ctx context.Context, v RefView, base, head string) (DiffStats, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return DiffStats{}, err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
	if err != nil {
		return DiffStats{}, err
	}
	headCommit, _, err := v.resolve(ctx, repo, head)
	if err != nil {
		return DiffStats{}, err
	}
	patch, err := pullPatch(repo, baseCommit, headCommit)
	if err != nil {
		return DiffStats{}, err
	}

	// Not patch.Stats(): it drops files with no chunks (binary or empty), which
	// GetPullDiff lists.
	st := DiffStats{Files: []DiffPaths{}}
	for _, fp := range patch.FilePatches() {
		from, to := fp.Files()
		switch {
		case from == nil:
			from = to
		case to == nil:
			to = from
		}
		st.Files = append(st.Files, DiffPaths{Old: from.Path(), New: to.Path()})
		if fp.IsBinary() {
			continue
		}
		for _, chunk := range fp.Chunks() {
			switch chunk.Type() {
			case gogitdiff.Add:
				st.Added += len(chunkLines(chunk))
			case gogitdiff.Delete:
				st.Deleted += len(chunkLines(chunk))
			}
		}
	}
	return st, nil
}

func fileAt(tree *object.Tree, path string) (mergeFile, error) {
	entry, err := tree.FindEntry(path)
	if errors.Is(err, object.ErrEntryNotFound) || errors.Is(err, object.ErrDirectoryNotFound) {
		return mergeFile{}, nil
	}
	if err != nil {
		return mergeFile{}, err
	}
	return mergeFile{hash: entry.Hash, mode: entry.Mode}, nil
}

func resolveHead(repo *gogit.Repository, head string, want plumbing.Hash) (*object.Commit, error) {
	headCommit, _, err := resolveRef(repo, head)
	if err != nil {
		return nil, err
	}
	if headCommit.Hash != want {
		return nil, ErrRefMoved
	}
	return headCommit, nil
}

func (s *CodeService) moveBase(ctx context.Context, v RefView, repo *gogit.Repository, base string, heads []plumbing.Hash, old, new plumbing.Hash) (plumbing.Hash, error) {
	if err := checkWorkflowFileMerge(ctx, repo, old, new); err != nil {
		return plumbing.ZeroHash, err
	}
	err := s.refAccess.land(ctx, v, repo, base, heads, func() error {
		return gitref.Move(repo.Storer, plumbing.NewBranchReferenceName(base), old, new)
	})
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return new, nil
}

// MergeShowsTo returns the invite list that merging heads, branches or refs, into base shows private commits to: 0 for
// everybody, nil when it shows none.
func (s *CodeService) MergeShowsTo(ctx context.Context, repo *model.Repository, base string, heads []string) (*int64, error) {
	if s.refAccess == nil {
		return nil, nil
	}
	v := FullView(repo)
	git, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	tips := make([]plumbing.Hash, len(heads))
	for i, head := range heads {
		c, _, err := v.resolve(ctx, git, head)
		if err != nil {
			return nil, err
		}
		tips[i] = c.Hash
	}
	shown, audience, err := s.refAccess.shownByMerge(ctx, repo, git, base, tips)
	if err != nil || len(shown) == 0 {
		return nil, err
	}
	return &audience, nil
}

// mergeInto merges head, at headHash, into base and returns the commit base now points at.
func (s *CodeService) mergeInto(ctx context.Context, v RefView, base, head string, headHash plumbing.Hash, m mergeSpec) (plumbing.Hash, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if m.head, err = resolveHead(repo, head, headHash); err != nil {
		return plumbing.ZeroHash, err
	}
	h, err := s.buildMerge(ctx, repo, baseCommit, m)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return s.moveBase(ctx, v, repo, base, []plumbing.Hash{m.head.Hash}, baseCommit.Hash, h)
}

// MergePullRequest fast-forwards base to head, at headHash, and returns the commit base now points at.
func (s *CodeService) MergePullRequest(ctx context.Context, v RefView, base, head string, headHash plumbing.Hash) (plumbing.Hash, error) {
	return s.mergeInto(ctx, v, base, head, headHash, mergeSpec{strategy: "ff"})
}

// Not tree.Files(): it skips submodules, which buildTree would then drop.
func flattenTree(tree *object.Tree) (map[string]mergeFile, error) {
	result := make(map[string]mergeFile)
	walker := object.NewTreeWalker(tree, true, nil)
	defer walker.Close()
	for {
		name, entry, err := walker.Next()
		if err == io.EOF {
			return result, nil
		}
		if err != nil {
			return nil, err
		}
		if entry.Mode != filemode.Dir {
			result[name] = mergeFile{hash: entry.Hash, mode: entry.Mode}
		}
	}
}

func buildTree(repo *gogit.Repository, files map[string]mergeFile) (plumbing.Hash, error) {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	subdirs := make(map[string]map[string]mergeFile)
	var entries []object.TreeEntry

	for _, p := range paths {
		mf := files[p]
		slash := strings.Index(p, "/")
		if slash == -1 {
			entries = append(entries, object.TreeEntry{
				Name: p,
				Mode: mf.mode,
				Hash: mf.hash,
			})
		} else {
			dir := p[:slash]
			rest := p[slash+1:]
			if subdirs[dir] == nil {
				subdirs[dir] = make(map[string]mergeFile)
			}
			subdirs[dir][rest] = mf
		}
	}

	subdirNames := make([]string, 0, len(subdirs))
	for d := range subdirs {
		subdirNames = append(subdirNames, d)
	}
	sort.Strings(subdirNames)

	var subtreeEntries []object.TreeEntry
	for _, dir := range subdirNames {
		subHash, err := buildTree(repo, subdirs[dir])
		if err != nil {
			return plumbing.ZeroHash, err
		}
		subtreeEntries = append(subtreeEntries, object.TreeEntry{
			Name: dir,
			Mode: filemode.Dir,
			Hash: subHash,
		})
	}

	return writeTree(repo, append(subtreeEntries, entries...))
}

func changedPaths(from, to map[string]mergeFile) map[string]bool {
	changed := make(map[string]bool)
	for p, mf := range to {
		if old, ok := from[p]; !ok || old != mf {
			changed[p] = true
		}
	}
	for p := range from {
		if _, ok := to[p]; !ok {
			changed[p] = true
		}
	}
	return changed
}

// The bool is true when nothing conflicts.
func mergeFiles(mergeBase, base, head *object.Commit) (map[string]mergeFile, bool, error) {
	merged, conflicts, err := mergeFilesDetailed(mergeBase, base, head)
	return merged, len(conflicts) == 0 && err == nil, err
}

// Conflicting paths come back sorted; the merged files are nil when there are any.
func mergeFilesDetailed(mergeBase, base, head *object.Commit) (map[string]mergeFile, []string, error) {
	mbTree, err := mergeBase.Tree()
	if err != nil {
		return nil, nil, err
	}
	baseTree, err := base.Tree()
	if err != nil {
		return nil, nil, err
	}
	headTree, err := head.Tree()
	if err != nil {
		return nil, nil, err
	}

	mbFiles, err := flattenTree(mbTree)
	if err != nil {
		return nil, nil, err
	}
	baseFiles, err := flattenTree(baseTree)
	if err != nil {
		return nil, nil, err
	}
	headFiles, err := flattenTree(headTree)
	if err != nil {
		return nil, nil, err
	}

	headChanges := changedPaths(mbFiles, headFiles)
	baseChanges := changedPaths(mbFiles, baseFiles)

	var conflicts []string
	for p := range headChanges {
		if baseChanges[p] {
			conflicts = append(conflicts, p)
		}
	}
	if len(conflicts) > 0 {
		slices.Sort(conflicts)
		return nil, conflicts, nil
	}

	merged := make(map[string]mergeFile, len(baseFiles))
	for p, mf := range baseFiles {
		merged[p] = mf
	}
	for p := range headChanges {
		if mf, ok := headFiles[p]; ok {
			merged[p] = mf
		} else {
			delete(merged, p)
		}
	}

	if conflicts := pathsUnderFile(merged); len(conflicts) > 0 {
		return nil, conflicts, nil
	}
	return merged, nil, nil
}

// pathsUnderFile returns the sorted paths in files that have another path below them, as lib when lib/x exists. A tree
// can't hold both: it would need two entries named lib.
func pathsUnderFile(files map[string]mergeFile) []string {
	set := map[string]bool{}
	for p := range files {
		for i := range len(p) {
			if p[i] == '/' {
				if _, ok := files[p[:i]]; ok {
					set[p[:i]] = true
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// The bool is true when nothing conflicts.
func mergeTreesNoConflict(repo *gogit.Repository, mergeBase, base, head *object.Commit) (plumbing.Hash, bool, error) {
	merged, ok, err := mergeFiles(mergeBase, base, head)
	if err != nil || !ok {
		return plumbing.ZeroHash, false, err
	}
	hash, err := buildTree(repo, merged)
	return hash, err == nil, err
}

func DefaultMergeMessage(head, base string) string {
	return "Merge branch '" + head + "' into '" + base + "'"
}

// maxSquashSubjects keeps the default squash message inside the merge message limit.
const maxSquashSubjects = 100

// commits are newest first, as PullCommits returns them.
func DefaultSquashMessage(title string, number int, commits []CommitSummary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (#%d)", title, number)
	oldest := commits[max(0, len(commits)-maxSquashSubjects):]
	for i := len(oldest) - 1; i >= 0; i-- {
		subject, _, _ := strings.Cut(strings.TrimSpace(oldest[i].Message), "\n")
		if i == len(oldest)-1 {
			b.WriteString("\n")
		}
		b.WriteString("\n* " + subject)
	}
	return b.String()
}

// Returns head's tip, with no merge commit, when base fast-forwards. An empty message gets the default one.
func (s *CodeService) ThreeWayMergePullRequest(ctx context.Context, v RefView, base, head string, headHash plumbing.Hash, author GitAuthor, message string) (plumbing.Hash, error) {
	return s.mergeInto(ctx, v, base, head, headHash, mergeSpec{
		strategy: "merge", author: author, message: cmp.Or(strings.TrimSpace(message), DefaultMergeMessage(head, base)),
	})
}

var ErrBranchUpToDate = errors.New("this branch already has everything on the base branch")

func DefaultUpdateBranchMessage(base, head string) string {
	return "Merge branch '" + base + "' into '" + head + "'"
}

// RefCheck judges a branch update once its commits are in repo's store; its error leaves the branch where it was.
type RefCheck func(repo *gogit.Repository, old, new plumbing.Hash) error

func runChecks(repo *gogit.Repository, old, new plumbing.Hash, checks []RefCheck) error {
	for _, check := range checks {
		if err := check(repo, old, new); err != nil {
			return err
		}
	}
	return nil
}

func (s *CodeService) UpdatePullBranch(ctx context.Context, v RefView, base, head string, headHash plumbing.Hash, author GitAuthor, check RefCheck) (RefUpdate, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return RefUpdate{}, err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
	if err != nil {
		return RefUpdate{}, err
	}
	headCommit, err := resolveHead(repo, head, headHash)
	if err != nil {
		return RefUpdate{}, err
	}
	if baseIsAncestor, err := isAncestor(repo, baseCommit, headCommit); err != nil {
		return RefUpdate{}, err
	} else if baseIsAncestor {
		return RefUpdate{}, ErrBranchUpToDate
	}

	var treeHash plumbing.Hash
	if headIsAncestor, err := isAncestor(repo, headCommit, baseCommit); err != nil {
		return RefUpdate{}, err
	} else if headIsAncestor {
		treeHash = baseCommit.TreeHash
	} else {
		mb, err := findMergeBase(repo, baseCommit, headCommit)
		if err != nil {
			return RefUpdate{}, fmt.Errorf("cannot find merge base: %w", err)
		}
		merged, ok, err := mergeTreesNoConflict(repo, mb, headCommit, baseCommit)
		if err != nil {
			return RefUpdate{}, err
		}
		if !ok {
			return RefUpdate{}, errors.New("cannot update: conflicting changes in both branches")
		}
		treeHash = merged
	}

	sig := author.signature(time.Now())
	commit := &object.Commit{
		Author:       sig,
		Message:      DefaultUpdateBranchMessage(base, head),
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

// moveHead moves a pull request's branch to a commit that holds its base's, unless that shows a private base's commits.
func (s *CodeService) moveHead(ctx context.Context, v RefView, repo *gogit.Repository, branch string, old, new plumbing.Hash) error {
	ref := plumbing.NewBranchReferenceName(branch)
	return s.moveRef(ctx, v, repo, ref, new, func() error { return gitref.Move(repo.Storer, ref, old, new) })
}

func (s *CodeService) SquashMergePullRequest(ctx context.Context, v RefView, base, head string, headHash plumbing.Hash, author GitAuthor, message string) (plumbing.Hash, error) {
	return s.mergeInto(ctx, v, base, head, headHash, mergeSpec{
		strategy: "squash", author: author, message: cmp.Or(strings.TrimSpace(message), "Squash merge branch '"+head+"' into '"+base+"'"),
	})
}

type SuggestionEdit struct {
	Path        string
	StartLine   int
	Line        int
	Replacement string
}

func (e SuggestionEdit) firstLine() int {
	if e.StartLine > 0 {
		return e.StartLine
	}
	return e.Line
}

var ErrSuggestionLFS = errors.New("a Git LFS file can't be edited in the browser")

var ErrSuggestionConflict = errors.New("suggestions conflict")

func (s *CodeService) ApplySuggestion(ctx context.Context, v RefView, branch string, edit SuggestionEdit, author GitAuthor, check RefCheck) (RefUpdate, error) {
	return s.ApplySuggestions(ctx, v, branch, []SuggestionEdit{edit}, author, check)
}

// Edits to a file are applied from the bottom up, so a replacement that changes the line count doesn't shift the lines
// the next edit points at.
func (s *CodeService) ApplySuggestions(ctx context.Context, v RefView, branch string, edits []SuggestionEdit, author GitAuthor, check RefCheck) (RefUpdate, error) {
	if len(edits) == 0 {
		return RefUpdate{}, errors.New("no suggestions to apply")
	}
	repo, err := s.openView(ctx, v)
	if err != nil {
		return RefUpdate{}, err
	}
	headCommit, _, err := v.resolve(ctx, repo, branch)
	if err != nil {
		return RefUpdate{}, err
	}
	tree, err := headCommit.Tree()
	if err != nil {
		return RefUpdate{}, err
	}
	files, err := flattenTree(tree)
	if err != nil {
		return RefUpdate{}, err
	}

	byPath := map[string][]SuggestionEdit{}
	var paths []string
	for _, e := range edits {
		if _, seen := byPath[e.Path]; !seen {
			paths = append(paths, e.Path)
		}
		byPath[e.Path] = append(byPath[e.Path], e)
	}
	for _, filePath := range paths {
		fileEdits := byPath[filePath]
		sort.SliceStable(fileEdits, func(i, j int) bool { return fileEdits[i].Line > fileEdits[j].Line })
		for i := 1; i < len(fileEdits); i++ {
			if fileEdits[i].Line >= fileEdits[i-1].firstLine() {
				return RefUpdate{}, fmt.Errorf("%w: %s line %d has more than one suggestion", ErrSuggestionConflict, filePath, fileEdits[i].Line)
			}
		}
		file, err := headCommit.File(filePath)
		if err != nil {
			return RefUpdate{}, fmt.Errorf("read file: %w", err)
		}
		content, err := file.Contents()
		if err != nil {
			return RefUpdate{}, fmt.Errorf("read file: %w", err)
		}
		if _, ok := ParseLFSPointer([]byte(content)); ok {
			return RefUpdate{}, fmt.Errorf("%w: %s", ErrSuggestionLFS, filePath)
		}
		lines := strings.Split(content, "\n")
		for _, e := range fileEdits {
			if e.firstLine() < 1 || e.Line > len(lines) {
				return RefUpdate{}, fmt.Errorf("line %d out of range (file has %d lines)", e.Line, len(lines))
			}
			replacementLines := strings.Split(e.Replacement, "\n")
			updated := make([]string, 0, len(lines)+len(replacementLines))
			updated = append(updated, lines[:e.firstLine()-1]...)
			updated = append(updated, replacementLines...)
			updated = append(updated, lines[e.Line:]...)
			lines = updated
		}

		blobObj := repo.Storer.NewEncodedObject()
		blobObj.SetType(plumbing.BlobObject)
		w, err := blobObj.Writer()
		if err != nil {
			return RefUpdate{}, err
		}
		if _, err := w.Write([]byte(strings.Join(lines, "\n"))); err != nil {
			return RefUpdate{}, err
		}
		_ = w.Close()
		blobHash, err := repo.Storer.SetEncodedObject(blobObj)
		if err != nil {
			return RefUpdate{}, err
		}
		existing, ok := files[filePath]
		if !ok {
			existing = mergeFile{mode: filemode.Regular}
		}
		files[filePath] = mergeFile{hash: blobHash, mode: existing.mode}
	}
	newTreeHash, err := buildTree(repo, files)
	if err != nil {
		return RefUpdate{}, err
	}

	now := time.Now()
	sig := author.signature(now)
	commit := &object.Commit{
		Author:       sig,
		Message:      suggestionCommitMessage(paths, len(edits)),
		TreeHash:     newTreeHash,
		ParentHashes: []plumbing.Hash{headCommit.Hash},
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
	branchRef := plumbing.NewBranchReferenceName(branch)
	if err := gitref.Move(repo.Storer, branchRef, headCommit.Hash, newHash); err != nil {
		return RefUpdate{}, err
	}
	return RefUpdate{Branch: branch, Old: headCommit.Hash, New: newHash}, nil
}

func suggestionCommitMessage(paths []string, n int) string {
	if n == 1 {
		return "Apply suggestion to " + paths[0]
	}
	return fmt.Sprintf("Apply %d suggestions\n\n- %s", n, strings.Join(paths, "\n- "))
}
