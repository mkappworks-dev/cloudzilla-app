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
)

// Exported so callers can use errors.Is rather than message comparison.
var ErrNoCommonAncestor = errors.New("no common ancestor")

type PRDiffResult struct {
	Files        []FileDiff
	TotalAdded   int
	TotalDeleted int
}

type DiffStats struct {
	Files   int
	Added   int
	Deleted int
}

// mergeFile is a non-directory tree entry. A submodule's hash names a commit in
// the submodule's repo, not an object in this one.
type mergeFile struct {
	hash plumbing.Hash
	mode filemode.FileMode
}

// checkFastForward returns true if headCommit is a descendant of baseCommit.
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

// GetPullDiff returns the diff between base and head branches.
func (s *CodeService) GetPullDiff(ctx context.Context, owner, repoName, base, head string) (*PRDiffResult, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return nil, err
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return nil, err
	}
	headCommit, _, err := resolveRef(repo, head)
	if err != nil {
		return nil, err
	}

	return diffCommits(repo, baseCommit, headCommit)
}

// diffCommits is GetPullDiff for commits already resolved.
func diffCommits(repo *gogit.Repository, baseCommit, headCommit *object.Commit) (*PRDiffResult, error) {
	patch, err := pullPatch(repo, baseCommit, headCommit)
	if err != nil {
		return nil, err
	}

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
			OldPath:  oldPath,
			NewPath:  newPath,
			IsBinary: fp.IsBinary(),
			IsNew:    isNew,
			IsDelete: isDelete,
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

// PullDiffStats returns GetPullDiff's file and line totals without building hunks.
func (s *CodeService) PullDiffStats(ctx context.Context, owner, repoName, base, head string) (DiffStats, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return DiffStats{}, err
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return DiffStats{}, err
	}
	headCommit, _, err := resolveRef(repo, head)
	if err != nil {
		return DiffStats{}, err
	}
	patch, err := pullPatch(repo, baseCommit, headCommit)
	if err != nil {
		return DiffStats{}, err
	}

	// Not patch.Stats(): it drops files with no chunks (binary or empty), which
	// GetPullDiff lists.
	var st DiffStats
	for _, fp := range patch.FilePatches() {
		st.Files++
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

// resolveHead resolves the head branch and fails with ErrRefMoved unless it is
// still at want, the commit the merge was checked against.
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

// moveBase moves base from old to new and returns new, or the zero hash if the move fails.
func moveBase(repo *gogit.Repository, base string, old, new plumbing.Hash) (plumbing.Hash, error) {
	if err := gitref.Move(repo.Storer, plumbing.NewBranchReferenceName(base), old, new); err != nil {
		return plumbing.ZeroHash, err
	}
	return new, nil
}

// MergePullRequest fast-forwards base to head, at headHash, and returns the commit base now points at.
func (s *CodeService) MergePullRequest(ctx context.Context, owner, repoName, base, head string, headHash plumbing.Hash) (plumbing.Hash, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	headCommit, err := resolveHead(repo, head, headHash)
	if err != nil {
		return plumbing.ZeroHash, err
	}

	if !checkFastForward(repo, baseCommit, headCommit) {
		return plumbing.ZeroHash, errors.New("cannot merge: branches have diverged (fast-forward not possible)")
	}

	return moveBase(repo, base, baseCommit.Hash, headCommit.Hash)
}

// flattenTree walks a git tree and returns a flat map of full path → mergeFile.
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

// buildTree recursively encodes a flat file map into git tree objects and returns the root tree hash.
func buildTree(repo *gogit.Repository, files map[string]mergeFile) (plumbing.Hash, error) {
	// Sort paths for deterministic tree encoding.
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	// Collect direct children and subdirectory groups.
	subdirs := make(map[string]map[string]mergeFile) // dir name → sub-map
	var entries []object.TreeEntry

	for _, p := range paths {
		mf := files[p]
		slash := strings.Index(p, "/")
		if slash == -1 {
			// Blob entry.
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

	// Gather subdir names sorted.
	subdirNames := make([]string, 0, len(subdirs))
	for d := range subdirs {
		subdirNames = append(subdirNames, d)
	}
	sort.Strings(subdirNames)

	// Build subtree entries first so the final list can be sorted blobs + subtrees.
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

// changedPaths returns the paths added, deleted, or changed in content or mode
// between from and to.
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

// mergeFiles performs a three-way merge of the file trees in memory.
// Returns the merged files, true if no conflicts, and any error.
func mergeFiles(mergeBase, base, head *object.Commit) (map[string]mergeFile, bool, error) {
	merged, conflicts, err := mergeFilesDetailed(mergeBase, base, head)
	return merged, len(conflicts) == 0 && err == nil, err
}

// mergeFilesDetailed is mergeFiles naming every conflicting path, sorted. The merged files are nil when any conflict.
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

	// Conflict: same path modified in both sides.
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

	// Apply head changes onto base file set.
	merged := make(map[string]mergeFile, len(baseFiles))
	for p, mf := range baseFiles {
		merged[p] = mf
	}
	for p := range headChanges {
		if mf, ok := headFiles[p]; ok {
			merged[p] = mf
		} else {
			delete(merged, p) // deleted in head
		}
	}

	// Conflict: a non-directory entry on one side where the other side has a directory.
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

// mergeTreesNoConflict writes mergeFiles' result into repo as a tree.
// Returns the merged tree hash, true if no conflicts, and any error.
func mergeTreesNoConflict(repo *gogit.Repository, mergeBase, base, head *object.Commit) (plumbing.Hash, bool, error) {
	merged, ok, err := mergeFiles(mergeBase, base, head)
	if err != nil || !ok {
		return plumbing.ZeroHash, false, err
	}
	hash, err := buildTree(repo, merged)
	return hash, err == nil, err
}

// DefaultMergeMessage is the commit message a merge commit gets unless its merger edits it.
func DefaultMergeMessage(head, base string) string {
	return "Merge branch '" + head + "' into '" + base + "'"
}

// maxSquashSubjects keeps the default squash message inside the merge message limit.
const maxSquashSubjects = 100

// DefaultSquashMessage names the pull request and lists its commits, which the squash would otherwise erase.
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

// ThreeWayMergePullRequest creates a merge commit combining head, at headHash, into base and returns the merge commit, or
// head's tip when base fast-forwards. An empty message gets the default one.
func (s *CodeService) ThreeWayMergePullRequest(ctx context.Context, owner, repoName, base, head string, headHash plumbing.Hash, author GitAuthor, message string) (plumbing.Hash, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	headCommit, err := resolveHead(repo, head, headHash)
	if err != nil {
		return plumbing.ZeroHash, err
	}

	// If FF is possible, just advance the ref.
	if checkFastForward(repo, baseCommit, headCommit) {
		return moveBase(repo, base, baseCommit.Hash, headCommit.Hash)
	}

	mb, err := findMergeBase(repo, baseCommit, headCommit)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("cannot find merge base: %w", err)
	}
	mergedTreeHash, ok, err := mergeTreesNoConflict(repo, mb, baseCommit, headCommit)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if !ok {
		return plumbing.ZeroHash, errors.New("cannot merge: conflicting changes in both branches")
	}

	now := time.Now()
	sig := author.signature(now)
	commit := &object.Commit{
		Author:       sig,
		Message:      cmp.Or(strings.TrimSpace(message), DefaultMergeMessage(head, base)),
		TreeHash:     mergedTreeHash,
		ParentHashes: []plumbing.Hash{baseCommit.Hash, headCommit.Hash},
	}
	h, err := s.commits.store(ctx, repo.Storer, commit)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return moveBase(repo, base, baseCommit.Hash, h)
}

// ErrBranchUpToDate marks an update-branch request when base has nothing head lacks.
var ErrBranchUpToDate = errors.New("this branch already has everything on the base branch")

// DefaultUpdateBranchMessage is the commit message of a base-into-head merge.
func DefaultUpdateBranchMessage(base, head string) string {
	return "Merge branch '" + base + "' into '" + head + "'"
}

// RefCheck judges a branch update once its commits are in repo's store; its error leaves the branch where it was.
type RefCheck func(repo *gogit.Repository, old, new plumbing.Hash) error

// UpdatePullBranch merges base into head, at headHash, as a new commit on head. A conflict leaves head untouched.
func (s *CodeService) UpdatePullBranch(ctx context.Context, owner, repoName, base, head string, headHash plumbing.Hash, author GitAuthor, check RefCheck) (RefUpdate, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return RefUpdate{}, err
	}
	baseCommit, _, err := resolveRef(repo, base)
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
	if err := gitref.Move(repo.Storer, plumbing.NewBranchReferenceName(head), headCommit.Hash, newHash); err != nil {
		return RefUpdate{}, err
	}
	return RefUpdate{Branch: head, Old: headCommit.Hash, New: newHash}, nil
}

// SquashMergePullRequest creates a single squash commit on base incorporating all
// head changes, up to headHash, and returns that commit.
func (s *CodeService) SquashMergePullRequest(ctx context.Context, owner, repoName, base, head string, headHash plumbing.Hash, author GitAuthor, message string) (plumbing.Hash, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	headCommit, err := resolveHead(repo, head, headHash)
	if err != nil {
		return plumbing.ZeroHash, err
	}

	var treeHash plumbing.Hash
	if checkFastForward(repo, baseCommit, headCommit) {
		// FF case: squash commit uses head's tree directly.
		treeHash = headCommit.TreeHash
	} else {
		mb, err := findMergeBase(repo, baseCommit, headCommit)
		if err != nil {
			return plumbing.ZeroHash, fmt.Errorf("cannot find merge base: %w", err)
		}
		mergedTreeHash, ok, err := mergeTreesNoConflict(repo, mb, baseCommit, headCommit)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		if !ok {
			return plumbing.ZeroHash, errors.New("cannot merge: conflicting changes in both branches")
		}
		treeHash = mergedTreeHash
	}

	now := time.Now()
	sig := author.signature(now)
	commit := &object.Commit{
		Author:       sig,
		Message:      cmp.Or(strings.TrimSpace(message), "Squash merge branch '"+head+"' into '"+base+"'"),
		TreeHash:     treeHash,
		ParentHashes: []plumbing.Hash{baseCommit.Hash},
	}
	h, err := s.commits.store(ctx, repo.Storer, commit)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return moveBase(repo, base, baseCommit.Hash, h)
}

// SuggestionEdit replaces Line (1-based) of Path with Replacement, which may span several lines.
type SuggestionEdit struct {
	Path        string
	Line        int
	Replacement string
}

// ErrSuggestionLFS refuses an edit to a pointer file, which would corrupt it.
var ErrSuggestionLFS = errors.New("a Git LFS file can't be edited in the browser")

// ErrSuggestionConflict marks a batch where two suggestions target the same line.
var ErrSuggestionConflict = errors.New("suggestions conflict")

// ApplySuggestion replaces targetLine (1-based) in filePath on branch with the replacement
// text and creates a new commit on that branch.
func (s *CodeService) ApplySuggestion(ctx context.Context, owner, repoName, branch, filePath string, targetLine int, replacement string, author GitAuthor, check RefCheck) (RefUpdate, error) {
	return s.ApplySuggestions(ctx, owner, repoName, branch, []SuggestionEdit{{Path: filePath, Line: targetLine, Replacement: replacement}}, author, check)
}

// ApplySuggestions applies every edit in one commit on branch. Edits to a file are applied from the bottom up, so a
// replacement that changes the line count doesn't shift the lines the next edit points at.
func (s *CodeService) ApplySuggestions(ctx context.Context, owner, repoName, branch string, edits []SuggestionEdit, author GitAuthor, check RefCheck) (RefUpdate, error) {
	if len(edits) == 0 {
		return RefUpdate{}, errors.New("no suggestions to apply")
	}
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return RefUpdate{}, err
	}
	headCommit, _, err := resolveRef(repo, branch)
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
			if fileEdits[i].Line == fileEdits[i-1].Line {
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
			if e.Line < 1 || e.Line > len(lines) {
				return RefUpdate{}, fmt.Errorf("line %d out of range (file has %d lines)", e.Line, len(lines))
			}
			replacementLines := strings.Split(e.Replacement, "\n")
			updated := make([]string, 0, len(lines)+len(replacementLines)-1)
			updated = append(updated, lines[:e.Line-1]...)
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
