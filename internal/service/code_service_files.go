package service

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	gogitdiff "github.com/go-git/go-git/v5/plumbing/format/diff"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
)

var ErrPathCollision = errors.New("path collides with an existing entry")

// maxFilePathBytes is Linux's PATH_MAX: no checkout there could hold a longer
// path. It also bounds CommitFile's tree work, which grows with path depth.
const maxFilePathBytes = 4096

var (
	ErrInvalidFilePath = errors.New("invalid file path")
	ErrFilePathTooLong = fmt.Errorf("%w: longer than %d bytes", ErrInvalidFilePath, maxFilePathBytes)
)

var ErrFileUnchanged = errors.New("file is unchanged")

var ErrFileChanged = errors.New("file changed on the branch")

var ErrBranchExists = errors.New("branch already exists")

func CleanFilePath(p string) (string, error) {
	p = strings.Trim(strings.ReplaceAll(p, "\\", "/"), "/")
	if p == "" {
		return "", &filePathError{msg: "empty", reason: "has no name"}
	}
	if len(p) > maxFilePathBytes {
		return "", ErrFilePathTooLong
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", &filePathError{msg: strconv.Quote(p), reason: "isn't a valid path"}
		}
		if isDotGit(seg) {
			msg := strconv.Quote(seg) + " is reserved for Git's own data"
			return "", &filePathError{msg: msg, reason: msg}
		}
	}
	return p, nil
}

// filePathError is an ErrInvalidFilePath whose reason reads after the path in an upload's list of problems.
type filePathError struct{ msg, reason string }

func (e *filePathError) Error() string { return ErrInvalidFilePath.Error() + ": " + e.msg }
func (e *filePathError) Unwrap() error { return ErrInvalidFilePath }

const (
	MaxUploadFiles      = 100
	MaxUploadFileBytes  = 25 << 20
	MaxUploadBatchBytes = 100 << 20
)

var ErrBatchInvalid = errors.New("upload refused")

type BatchProblem struct {
	Path, Reason string
}

func (p BatchProblem) String() string {
	if p.Path == "" {
		return p.Reason
	}
	return p.Path + " " + p.Reason
}

type BatchInvalidError struct {
	Problems []BatchProblem
}

func (e *BatchInvalidError) Error() string {
	parts := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		parts[i] = p.String()
	}
	return ErrBatchInvalid.Error() + ": " + strings.Join(parts, "; ")
}

func (e *BatchInvalidError) Unwrap() error { return ErrBatchInvalid }

func batchInvalid(problems ...BatchProblem) error { return &BatchInvalidError{Problems: problems} }

// CommitFiles opens each in turn and closes it before opening the next.
type UploadedFile struct {
	Path string
	Open func() (io.ReadCloser, error)
}

type RefUpdate struct {
	Branch   string
	Old, New plumbing.Hash
}

// It creates the branch if it does not yet exist, as for the first commit in an empty repo.
func (s *CodeService) CommitFile(ctx context.Context, v RefView, branch, filePath string, content []byte, author GitAuthor, message string, checks ...RefCheck) (RefUpdate, error) {
	filePath, err := CleanFilePath(filePath)
	if err != nil {
		return RefUpdate{}, err
	}

	repo, err := s.openView(ctx, v)
	if err != nil {
		return RefUpdate{}, fmt.Errorf("open repo: %w", err)
	}

	blobHash, err := writeBlob(repo, content)
	if err != nil {
		return RefUpdate{}, err
	}
	parent, baseTree, err := branchBase(repo, branch)
	if err != nil {
		return RefUpdate{}, err
	}
	rootTreeHash, err := insertEntry(repo, baseTree, "", strings.Split(filePath, "/"), object.TreeEntry{Mode: filemode.Regular, Hash: blobHash}, true)
	if err != nil {
		return RefUpdate{}, err
	}
	return s.commitToBranch(ctx, v, repo, branch, parent, rootTreeHash, author, message, checks...)
}

func (s *CodeService) CommitFileOnNewBranch(ctx context.Context, v RefView, branch, newBranch, filePath string, content []byte, author GitAuthor, message string, checks ...RefCheck) (RefUpdate, error) {
	if err := gitref.ValidateBranchName(newBranch); err != nil {
		return RefUpdate{}, err
	}
	filePath, err := CleanFilePath(filePath)
	if err != nil {
		return RefUpdate{}, err
	}
	repo, err := s.openView(ctx, v)
	if err != nil {
		return RefUpdate{}, fmt.Errorf("open repo: %w", err)
	}
	tip, tree, err := branchTipTree(repo, branch)
	if err != nil {
		return RefUpdate{}, err
	}
	blobHash, err := writeBlob(repo, content)
	if err != nil {
		return RefUpdate{}, err
	}
	rootHash, err := insertEntry(repo, tree, "", strings.Split(filePath, "/"), object.TreeEntry{Mode: filemode.Regular, Hash: blobHash}, true)
	if err != nil {
		return RefUpdate{}, err
	}
	return s.commitNewBranch(ctx, v, repo, newBranch, tip, rootHash, author, message, checks...)
}

// Paths and collisions are checked before any file is opened; a failure after that still moves no ref.
func (s *CodeService) CommitFiles(ctx context.Context, v RefView, branch string, files []UploadedFile, author GitAuthor, message string, checks ...RefCheck) (RefUpdate, error) {
	return s.commitFiles(ctx, v, branch, "", files, author, message, checks...)
}

func (s *CodeService) CommitFilesOnNewBranch(ctx context.Context, v RefView, branch, newBranch string, files []UploadedFile, author GitAuthor, message string, checks ...RefCheck) (RefUpdate, error) {
	if err := gitref.ValidateBranchName(newBranch); err != nil {
		return RefUpdate{}, err
	}
	return s.commitFiles(ctx, v, branch, newBranch, files, author, message, checks...)
}

func (s *CodeService) commitFiles(ctx context.Context, v RefView, branch, newBranch string, files []UploadedFile, author GitAuthor, message string, checks ...RefCheck) (RefUpdate, error) {
	paths, err := CleanUploadPaths(files)
	if err != nil {
		return RefUpdate{}, err
	}
	repo, err := s.openView(ctx, v)
	if err != nil {
		return RefUpdate{}, fmt.Errorf("open repo: %w", err)
	}
	var parent *object.Commit
	var baseTree *object.Tree
	if newBranch == "" {
		parent, baseTree, err = branchBase(repo, branch)
	} else {
		if _, refErr := repo.Reference(plumbing.NewBranchReferenceName(newBranch), true); refErr == nil {
			return RefUpdate{}, fmt.Errorf("%w: %s", ErrBranchExists, newBranch)
		}
		parent, baseTree, err = branchTipTree(repo, branch)
	}
	if err != nil {
		return RefUpdate{}, err
	}
	if problems, err := branchCollisions(repo, baseTree, paths); err != nil {
		return RefUpdate{}, err
	} else if len(problems) > 0 {
		return RefUpdate{}, batchInvalid(problems...)
	}

	leaves := make([]treeLeaf, len(files))
	var total int64
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return RefUpdate{}, err
		}
		hash, size, err := writeUploadedBlob(repo, f, MaxUploadBatchBytes-total)
		if err != nil {
			return RefUpdate{}, err
		}
		total += size
		leaves[i] = treeLeaf{segments: strings.Split(paths[i], "/"), entry: object.TreeEntry{Mode: filemode.Regular, Hash: hash}}
	}
	rootHash, changed, err := insertEntries(repo, baseTree, "", leaves, true)
	if err != nil {
		return RefUpdate{}, err
	}
	if !changed {
		return RefUpdate{}, ErrFileUnchanged
	}
	if newBranch == "" {
		return s.commitToBranch(ctx, v, repo, branch, parent, rootHash, author, message, checks...)
	}
	return s.commitNewBranch(ctx, v, repo, newBranch, parent, rootHash, author, message, checks...)
}

func CleanUploadPaths(files []UploadedFile) ([]string, error) {
	switch {
	case len(files) == 0:
		return nil, batchInvalid(BatchProblem{Reason: "choose at least one file"})
	case len(files) > MaxUploadFiles:
		return nil, batchInvalid(BatchProblem{Reason: fmt.Sprintf("more than %d files", MaxUploadFiles)})
	}
	var problems []BatchProblem
	paths := make([]string, len(files))
	seen := make(map[string]int, len(files))
	for i, f := range files {
		p, err := CleanFilePath(f.Path)
		if err != nil {
			problems = append(problems, BatchProblem{Path: f.Path, Reason: FilePathReason(err)})
			continue
		}
		paths[i] = p
		if seen[p]++; seen[p] == 2 {
			problems = append(problems, BatchProblem{Path: p, Reason: "is listed twice"})
		}
	}
	for _, p := range paths {
		if p == "" {
			continue
		}
		for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
			if seen[dir] > 0 {
				problems = append(problems, BatchProblem{Path: dir, Reason: "is both a file and a folder in this upload"})
				seen[dir] = -len(files) // reported once
			}
		}
	}
	if len(problems) > 0 {
		return nil, batchInvalid(problems...)
	}
	return paths, nil
}

func branchCollisions(repo *gogit.Repository, base *object.Tree, paths []string) ([]BatchProblem, error) {
	if base == nil {
		return nil, nil
	}
	trees := map[string]*object.Tree{"": base}
	reported := map[string]bool{}
	var problems []BatchProblem
	report := func(p string, mode filemode.FileMode) {
		if reported[p] {
			return
		}
		reported[p] = true
		kind := "a file"
		switch mode {
		case filemode.Dir:
			kind = "a folder"
		case filemode.Symlink:
			kind = "a symlink"
		case filemode.Submodule:
			kind = "a submodule"
		}
		problems = append(problems, BatchProblem{Path: p, Reason: "is " + kind + " on this branch"})
	}
	for _, p := range paths {
		dir := ""
		segments := strings.Split(p, "/")
		for i, name := range segments {
			tree := trees[dir]
			entryPath := path.Join(dir, name)
			var entry *object.TreeEntry
			for j := range tree.Entries {
				if tree.Entries[j].Name == name {
					entry = &tree.Entries[j]
					break
				}
			}
			if entry == nil {
				break
			}
			if i == len(segments)-1 {
				if entry.Mode != filemode.Regular && entry.Mode != filemode.Executable {
					report(entryPath, entry.Mode)
				}
				break
			}
			if entry.Mode != filemode.Dir {
				report(entryPath, entry.Mode)
				break
			}
			if _, ok := trees[entryPath]; !ok {
				sub, err := repo.TreeObject(entry.Hash)
				if err != nil {
					return nil, fmt.Errorf("read %s: %w", entryPath, err)
				}
				trees[entryPath] = sub
			}
			dir = entryPath
		}
	}
	return problems, nil
}

// A path a commit would refuse is left out: the submit names those with a reason.
func (s *CodeService) ReplacedFiles(ctx context.Context, v RefView, branch string, paths []string) ([]string, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	_, tree, err := branchBase(repo, branch)
	if err != nil || tree == nil {
		return nil, err
	}
	var replaced []string
	for _, p := range paths {
		clean, err := CleanFilePath(p)
		if err != nil {
			continue
		}
		entry, err := tree.FindEntry(clean)
		switch {
		// go-git answers ErrObjectNotFound for a path under a file, whose hash it reads as a tree.
		case errors.Is(err, object.ErrEntryNotFound), errors.Is(err, object.ErrDirectoryNotFound), errors.Is(err, plumbing.ErrObjectNotFound):
		case err != nil:
			return nil, fmt.Errorf("read %s: %w", clean, err)
		case entry.Mode == filemode.Regular, entry.Mode == filemode.Executable:
			replaced = append(replaced, p)
		}
	}
	return replaced, nil
}

func FilePathReason(err error) string {
	var pathErr *filePathError
	switch {
	case errors.As(err, &pathErr):
		return pathErr.reason
	case errors.Is(err, ErrFilePathTooLong):
		return fmt.Sprintf("is longer than %d bytes", maxFilePathBytes)
	}
	return "isn't a valid path"
}

// Reads f whole: go-git's object writer buffers it anyway.
func writeUploadedBlob(repo *gogit.Repository, f UploadedFile, room int64) (plumbing.Hash, int64, error) {
	rc, err := f.Open()
	if err != nil {
		return plumbing.ZeroHash, 0, fmt.Errorf("open %s: %w", f.Path, err)
	}
	defer func() { _ = rc.Close() }()
	limit := min(int64(MaxUploadFileBytes), room)
	content, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return plumbing.ZeroHash, 0, fmt.Errorf("read %s: %w", f.Path, err)
	}
	if int64(len(content)) > limit {
		if limit < MaxUploadFileBytes {
			return plumbing.ZeroHash, 0, batchInvalid(BatchProblem{Reason: fmt.Sprintf("the files add up to more than %d MB", MaxUploadBatchBytes>>20)})
		}
		return plumbing.ZeroHash, 0, batchInvalid(BatchProblem{Path: f.Path, Reason: fmt.Sprintf("is larger than %d MB", MaxUploadFileBytes>>20)})
	}
	hash, err := writeBlob(repo, content)
	return hash, int64(len(content)), err
}

// branchBase is the tip commit and tree a commit to branch starts from, both nil when branch doesn't exist yet and
// its name is valid.
func branchBase(repo *gogit.Repository, branch string) (*object.Commit, *object.Tree, error) {
	if _, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true); err != nil {
		return nil, nil, gitref.ValidateBranchName(branch)
	}
	return branchTipTree(repo, branch)
}

func branchTipTree(repo *gogit.Repository, branch string) (*object.Commit, *object.Tree, error) {
	tip, err := branchTipCommit(repo, branch)
	if err != nil {
		return nil, nil, err
	}
	tree, err := tip.Tree()
	if err != nil {
		return nil, nil, fmt.Errorf("read tree: %w", err)
	}
	return tip, tree, nil
}

func (s *CodeService) commitToBranch(ctx context.Context, v RefView, repo *gogit.Repository, branch string, parent *object.Commit, rootHash plumbing.Hash, author GitAuthor, message string, checks ...RefCheck) (RefUpdate, error) {
	branchRef := plumbing.NewBranchReferenceName(branch)
	upd, err := s.commitOnto(ctx, v, repo, branchRef, parent, rootHash, author, message, checks...)
	if err != nil {
		return RefUpdate{}, err
	}
	// HEAD is missing or detached only when the repo had no commits before this one.
	if headRef, hErr := repo.Storer.Reference(plumbing.HEAD); hErr != nil || headRef.Type() == plumbing.HashReference {
		if err := repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, branchRef)); err != nil {
			return RefUpdate{}, fmt.Errorf("set symbolic HEAD: %w", err)
		}
	}
	return upd, nil
}

func (s *CodeService) commitNewBranch(ctx context.Context, v RefView, repo *gogit.Repository, newBranch string, parent *object.Commit, rootHash plumbing.Hash, author GitAuthor, message string, checks ...RefCheck) (RefUpdate, error) {
	commitHash, err := s.writeCommit(ctx, repo, parent, rootHash, author, message)
	if err != nil {
		return RefUpdate{}, err
	}
	return s.newBranchAt(ctx, v, repo, newBranch, commitHash, checks...)
}

// IsEditableText reports whether a textarea can round-trip s: it must be
// UTF-8, and hold no CR outside a CRLF, which the HTML parser turns into a
// line break.
func IsEditableText(s string) bool {
	return utf8.ValidString(s) && strings.Count(s, "\r") == strings.Count(s, "\r\n")
}

type BranchFile struct {
	SHA      string
	Mode     filemode.FileMode
	Size     int64
	IsBinary bool
	// Content is set only for a regular or executable text file of at most
	// GetBranchFile's maxContent bytes.
	Content []byte
}

func (s *CodeService) GetBranchFile(ctx context.Context, v RefView, branch, filePath string, maxContent int64) (*BranchFile, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	tip, err := branchTipCommit(repo, branch)
	if err != nil {
		return nil, err
	}
	f, err := tip.File(filePath)
	if err != nil {
		return nil, err
	}
	out := &BranchFile{SHA: f.Hash.String(), Mode: f.Mode, Size: f.Size}
	if f.Mode == filemode.Symlink {
		return out, nil
	}
	if out.IsBinary, err = f.IsBinary(); err != nil {
		return nil, err
	}
	if !out.IsBinary && f.Size <= maxContent {
		contents, err := f.Contents()
		if err != nil {
			return nil, err
		}
		out.Content = []byte(contents)
	}
	return out, nil
}

// maxOpenedVersions is how many commits back an edit's starting text is looked for.
const maxOpenedVersions = 2000

// An edit reads this to recover the text its author opened after the branch moved on. sha comes from the form, so it has
// to be a version of path that the branch holds. Mode is left unset.
func (s *CodeService) GetOpenedVersion(ctx context.Context, v RefView, branch, path, sha string, maxContent int64) (*BranchFile, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	if err := branchHeldBlob(ctx, repo, branch, path, plumbing.NewHash(sha)); err != nil {
		return nil, err
	}
	blob, err := repo.BlobObject(plumbing.NewHash(sha))
	if err != nil {
		return nil, err
	}
	out := &BranchFile{SHA: sha, Size: blob.Size}
	r, err := blob.Reader()
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	head, err := io.ReadAll(io.LimitReader(r, 8000))
	if err != nil {
		return nil, err
	}
	out.IsBinary = bytes.IndexByte(head, 0) >= 0
	if out.IsBinary || blob.Size > maxContent {
		return out, nil
	}
	rest, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	out.Content = append(head, rest...)
	return out, nil
}

func branchHeldBlob(ctx context.Context, repo *gogit.Repository, branch, path string, want plumbing.Hash) error {
	tip, err := branchTipCommit(repo, branch)
	if err != nil {
		return err
	}
	iter, err := repo.Log(&gogit.LogOptions{From: tip.Hash, Order: gogit.LogOrderCommitterTime})
	if err != nil {
		return err
	}
	defer iter.Close()
	for range maxOpenedVersions {
		if err := ctx.Err(); err != nil {
			return err
		}
		c, err := iter.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if e, err := treeEntryAt(repo, c.TreeHash, path); err == nil && e.Hash == want {
			return nil
		}
	}
	return plumbing.ErrObjectNotFound
}

// A newPath other than oldPath renames the file, keeping its mode. Unlike CommitFile, it never creates the branch.
func (s *CodeService) EditFile(ctx context.Context, v RefView, branch, oldPath, newPath, baseSHA string, content []byte, author GitAuthor, message string, checks ...RefCheck) (RefUpdate, error) {
	return s.editFile(ctx, v, branch, "", oldPath, newPath, baseSHA, content, author, message, checks...)
}

func (s *CodeService) EditFileOnNewBranch(ctx context.Context, v RefView, branch, newBranch, oldPath, newPath, baseSHA string, content []byte, author GitAuthor, message string, checks ...RefCheck) (RefUpdate, error) {
	if err := gitref.ValidateBranchName(newBranch); err != nil {
		return RefUpdate{}, err
	}
	return s.editFile(ctx, v, branch, newBranch, oldPath, newPath, baseSHA, content, author, message, checks...)
}

func (s *CodeService) FreeBranchName(ctx context.Context, v RefView, prefix string) (string, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return "", err
	}
	for n := 1; ; n++ {
		name := prefix + strconv.Itoa(n)
		if v.nameTaken(plumbing.NewBranchReferenceName(name)) {
			continue
		}
		_, err := repo.Reference(plumbing.NewBranchReferenceName(name), true)
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			return name, nil
		}
		if err != nil {
			return "", err
		}
	}
}

// UnusedBranchName is name, with a number added when a branch has it.
func (s *CodeService) UnusedBranchName(ctx context.Context, v RefView, name string) (string, error) {
	try := name
	for n := 2; ; n++ {
		taken, err := s.BranchInTheWay(ctx, v, try)
		if err != nil && !errors.Is(err, ErrRefNameUnavailable) {
			return "", err
		}
		if err == nil && taken == "" {
			return try, nil
		}
		try = name + "-" + strconv.Itoa(n)
	}
}

// BranchInTheWay names the branch that keeps a new one from taking a name: that branch itself, or one above or below
// it, because refs are files and "a" can't be both a file and the folder of "a/b".
func (s *CodeService) BranchInTheWay(ctx context.Context, v RefView, name string) (string, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return "", err
	}
	if v.nameTaken(plumbing.NewBranchReferenceName(name)) {
		return "", ErrRefNameUnavailable
	}
	refs, err := repo.Branches()
	if err != nil {
		return "", fmt.Errorf("list branches: %w", err)
	}
	taken := ""
	err = refs.ForEach(func(ref *plumbing.Reference) error {
		other := ref.Name().Short()
		if other == name || strings.HasPrefix(other, name+"/") || strings.HasPrefix(name, other+"/") {
			taken = other
			return storer.ErrStop
		}
		return nil
	})
	return taken, err
}

func (s *CodeService) BranchExists(ctx context.Context, v RefView, branch string) (bool, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return false, err
	}
	// For whoever is picking a name. A read of the branch gets the answer of a missing one instead.
	if v.nameTaken(plumbing.NewBranchReferenceName(branch)) {
		return false, ErrRefNameUnavailable
	}
	_, err = repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (s *CodeService) editFile(ctx context.Context, v RefView, branch, newBranch, oldPath, newPath, baseSHA string, content []byte, author GitAuthor, message string, checks ...RefCheck) (RefUpdate, error) {
	// A pushed path CleanFilePath would rewrite, such as one with a backslash,
	// must not be renamed by an edit that leaves the path field alone.
	if newPath != oldPath {
		var err error
		if newPath, err = CleanFilePath(newPath); err != nil {
			return RefUpdate{}, err
		}
	}
	repo, err := s.openView(ctx, v)
	if err != nil {
		return RefUpdate{}, fmt.Errorf("open repo: %w", err)
	}
	tip, tree, old, err := baseEntry(repo, branch, oldPath, baseSHA, false)
	if err != nil {
		return RefUpdate{}, err
	}
	blobHash, err := writeBlob(repo, content)
	if err != nil {
		return RefUpdate{}, err
	}
	if newPath == oldPath && blobHash == old.Hash {
		return RefUpdate{}, ErrFileUnchanged
	}

	root := tree
	if newPath != oldPath {
		rootHash, err := removeEntry(repo, tree, "", strings.Split(oldPath, "/"))
		if err != nil {
			return RefUpdate{}, err
		}
		if root, err = repo.TreeObject(rootHash); err != nil {
			return RefUpdate{}, fmt.Errorf("read tree: %w", err)
		}
	}
	rootHash, err := insertEntry(repo, root, "", strings.Split(newPath, "/"), object.TreeEntry{Mode: old.Mode, Hash: blobHash}, newPath == oldPath)
	if err != nil {
		return RefUpdate{}, err
	}
	if newBranch == "" {
		return s.commitOnto(ctx, v, repo, plumbing.NewBranchReferenceName(branch), tip, rootHash, author, message, checks...)
	}
	return s.commitNewBranch(ctx, v, repo, newBranch, tip, rootHash, author, message, checks...)
}

// DeleteFile returns the nearest folder of filePath that remains, "" for the root.
func (s *CodeService) DeleteFile(ctx context.Context, v RefView, branch, filePath, baseSHA string, author GitAuthor, message string, checks ...RefCheck) (string, RefUpdate, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return "", RefUpdate{}, fmt.Errorf("open repo: %w", err)
	}
	tip, tree, _, err := baseEntry(repo, branch, filePath, baseSHA, true)
	if err != nil {
		return "", RefUpdate{}, err
	}
	rootHash, err := removeEntry(repo, tree, "", strings.Split(filePath, "/"))
	if err != nil {
		return "", RefUpdate{}, err
	}
	upd, err := s.commitOnto(ctx, v, repo, plumbing.NewBranchReferenceName(branch), tip, rootHash, author, message, checks...)
	if err != nil {
		return "", RefUpdate{}, err
	}
	root, err := repo.TreeObject(rootHash)
	if err != nil {
		return "", RefUpdate{}, fmt.Errorf("read tree: %w", err)
	}
	dir := path.Dir(filePath)
	for dir != "." {
		if _, err := root.Tree(dir); err == nil {
			return dir, upd, nil
		}
		dir = path.Dir(dir)
	}
	return "", upd, nil
}

func branchTipCommit(repo *gogit.Repository, branch string) (*object.Commit, error) {
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrRefNotFound, branch)
	}
	tip, err := repo.CommitObject(ref.Hash())
	if err != nil {
		return nil, fmt.Errorf("resolve branch tip: %w", err)
	}
	return tip, nil
}

func baseEntry(repo *gogit.Repository, branch, filePath, baseSHA string, symlinkOK bool) (*object.Commit, *object.Tree, *object.TreeEntry, error) {
	tip, err := branchTipCommit(repo, branch)
	if err != nil {
		return nil, nil, nil, err
	}
	tree, err := tip.Tree()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read tree: %w", err)
	}
	e, err := tree.FindEntry(filePath)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: %s is gone", ErrFileChanged, filePath)
	}
	if (e.Mode == filemode.Dir || e.Mode == filemode.Submodule) && e.Hash.String() == baseSHA {
		return nil, nil, nil, fmt.Errorf("%w: %s", object.ErrFileNotFound, filePath)
	}
	isFile := e.Mode == filemode.Regular || e.Mode == filemode.Executable || (symlinkOK && e.Mode == filemode.Symlink)
	if !isFile || e.Hash.String() != baseSHA {
		return nil, nil, nil, fmt.Errorf("%w: %s", ErrFileChanged, filePath)
	}
	return tip, tree, e, nil
}

func (s *CodeService) commitOnto(ctx context.Context, v RefView, repo *gogit.Repository, branchRef plumbing.ReferenceName, parent *object.Commit, tree plumbing.Hash, author GitAuthor, message string, checks ...RefCheck) (RefUpdate, error) {
	var oldTip plumbing.Hash
	if parent != nil {
		oldTip = parent.Hash
	}
	commitHash, err := s.writeCommit(ctx, repo, parent, tree, author, message)
	if err != nil {
		return RefUpdate{}, err
	}
	if err := runChecks(repo, oldTip, commitHash, checks); err != nil {
		return RefUpdate{}, err
	}
	if err := s.advance(v, repo, branchRef, oldTip, commitHash); err != nil {
		return RefUpdate{}, fmt.Errorf("advance branch: %w", err)
	}
	return RefUpdate{Branch: branchRef.Short(), Old: oldTip, New: commitHash}, nil
}

func (s *CodeService) writeCommit(ctx context.Context, repo *gogit.Repository, parent *object.Commit, tree plumbing.Hash, author GitAuthor, message string) (plumbing.Hash, error) {
	var parentHashes []plumbing.Hash
	if parent != nil {
		parentHashes = []plumbing.Hash{parent.Hash}
	}
	sig := author.signature(time.Now())
	return s.commits.store(ctx, repo.Storer, &object.Commit{
		Author:       sig,
		Message:      message,
		TreeHash:     tree,
		ParentHashes: parentHashes,
	})
}

func writeBlob(repo *gogit.Repository, content []byte) (plumbing.Hash, error) {
	obj := repo.Storer.NewEncodedObject()
	obj.SetType(plumbing.BlobObject)
	obj.SetSize(int64(len(content)))
	w, err := obj.Writer()
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if _, err := w.Write(content); err != nil {
		return plumbing.ZeroHash, err
	}
	if err := w.Close(); err != nil {
		return plumbing.ZeroHash, err
	}
	return repo.Storer.SetEncodedObject(obj)
}

// writeTree stores entries as a tree in the order git requires, where a
// directory sorts as if its name ended in "/": docs.md before docs/.
func writeTree(repo *gogit.Repository, entries []object.TreeEntry) (plumbing.Hash, error) {
	sort.Sort(object.TreeEntrySorter(entries))
	obj := repo.Storer.NewEncodedObject()
	if err := (&object.Tree{Entries: entries}).Encode(obj); err != nil {
		return plumbing.ZeroHash, err
	}
	return repo.Storer.SetEncodedObject(obj)
}

// insertEntry rebuilds the tree chain so segments resolve to leaf, returning
// the new root tree hash. A nil base starts from an empty tree, and dir is
// base's path. With replace, a file already at the path is replaced and keeps
// its mode; any other entry in the way is an ErrPathCollision.
func insertEntry(repo *gogit.Repository, base *object.Tree, dir string, segments []string, leaf object.TreeEntry, replace bool) (plumbing.Hash, error) {
	hash, changed, err := insertEntries(repo, base, dir, []treeLeaf{{segments: segments, entry: leaf}}, replace)
	if err == nil && !changed {
		return plumbing.ZeroHash, ErrFileUnchanged
	}
	return hash, err
}

type treeLeaf struct {
	segments []string
	entry    object.TreeEntry
}

// insertEntries is insertEntry for many leaves, writing each tree on their paths once. No leaf may share its path
// with another or sit at another's folder. It reports whether any leaf changed base; an unchanged base comes back
// as its own hash, with no tree written.
func insertEntries(repo *gogit.Repository, base *object.Tree, dir string, leaves []treeLeaf, replace bool) (plumbing.Hash, bool, error) {
	groups := map[string][]treeLeaf{}
	var names []string
	for _, l := range leaves {
		name := l.segments[0]
		if _, ok := groups[name]; !ok {
			names = append(names, name)
		}
		groups[name] = append(groups[name], l)
	}
	existing := map[string]*object.TreeEntry{}
	entries := []object.TreeEntry{}
	if base != nil {
		for i, e := range base.Entries {
			if _, ok := groups[e.Name]; ok {
				existing[e.Name] = &base.Entries[i]
			} else {
				entries = append(entries, e)
			}
		}
	}

	changed := false
	for _, name := range names {
		group := groups[name]
		entryPath := path.Join(dir, name)
		old := existing[name]
		if len(group[0].segments) == 1 {
			if len(group) > 1 {
				return plumbing.ZeroHash, false, fmt.Errorf("%w: %s is listed more than once", ErrInvalidFilePath, entryPath)
			}
			leaf := group[0].entry
			leaf.Name = name
			if old != nil {
				if !replace || (old.Mode != filemode.Regular && old.Mode != filemode.Executable) {
					return plumbing.ZeroHash, false, pathCollision(entryPath, old.Mode)
				}
				leaf.Mode = old.Mode
			}
			changed = changed || old == nil || old.Hash != leaf.Hash
			entries = append(entries, leaf)
			continue
		}
		var subTree *object.Tree
		if old != nil {
			if old.Mode != filemode.Dir {
				return plumbing.ZeroHash, false, pathCollision(entryPath, old.Mode)
			}
			var err error
			if subTree, err = repo.TreeObject(old.Hash); err != nil {
				return plumbing.ZeroHash, false, fmt.Errorf("read %s: %w", entryPath, err)
			}
		}
		rest := make([]treeLeaf, len(group))
		for i, l := range group {
			if len(l.segments) == 1 {
				return plumbing.ZeroHash, false, fmt.Errorf("%w: %s is both a file and a folder", ErrInvalidFilePath, entryPath)
			}
			rest[i] = treeLeaf{segments: l.segments[1:], entry: l.entry}
		}
		subHash, subChanged, err := insertEntries(repo, subTree, entryPath, rest, replace)
		if err != nil {
			return plumbing.ZeroHash, false, err
		}
		changed = changed || subChanged
		entries = append(entries, object.TreeEntry{Name: name, Mode: filemode.Dir, Hash: subHash})
	}

	if !changed && base != nil {
		return base.Hash, false, nil
	}
	hash, err := writeTree(repo, entries)
	return hash, changed, err
}

// removeEntry rebuilds the tree chain without the entry at segments, which
// must exist, dropping every folder that leaves empty except the root.
func removeEntry(repo *gogit.Repository, base *object.Tree, dir string, segments []string) (plumbing.Hash, error) {
	name := segments[0]
	entries := []object.TreeEntry{}
	for _, e := range base.Entries {
		if e.Name != name {
			entries = append(entries, e)
			continue
		}
		if len(segments) == 1 {
			continue
		}
		sub, err := repo.TreeObject(e.Hash)
		if err != nil {
			return plumbing.ZeroHash, fmt.Errorf("read %s: %w", path.Join(dir, name), err)
		}
		subHash, err := removeEntry(repo, sub, path.Join(dir, name), segments[1:])
		if err != nil {
			return plumbing.ZeroHash, err
		}
		if subHash != plumbing.ZeroHash {
			entries = append(entries, object.TreeEntry{Name: name, Mode: filemode.Dir, Hash: subHash})
		}
	}
	if len(entries) == 0 && dir != "" {
		return plumbing.ZeroHash, nil
	}
	return writeTree(repo, entries)
}

func pathCollision(p string, mode filemode.FileMode) error {
	kind := "file"
	switch mode {
	case filemode.Dir:
		kind = "directory"
	case filemode.Symlink:
		kind = "symlink"
	case filemode.Submodule:
		kind = "submodule"
	}
	return fmt.Errorf("%w: %s is a %s", ErrPathCollision, p, kind)
}

func (s *CodeService) ArchiveZip(ctx context.Context, v RefView, ref string, w io.Writer) error {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return fmt.Errorf("open repo: %w", err)
	}
	commit, _, err := v.resolve(ctx, repo, ref)
	if err != nil {
		return fmt.Errorf("resolve ref: %w", err)
	}

	if err := checkArchiveSize(ctx, repo, commit.TreeHash); err != nil {
		return err
	}

	zw := zip.NewWriter(w)
	prefix := v.name() + "-" + strings.ReplaceAll(ref, "/", "-") + "/"
	err = newWalkBudget(ctx, repo.Storer).walk(commit.TreeHash, func(path string, e object.TreeEntry) error {
		if !archived(e) {
			return nil
		}
		blob, err := repo.BlobObject(e.Hash)
		if err != nil {
			return err
		}
		fw, err := zw.Create(prefix + path)
		if err != nil {
			return err
		}
		rc, err := blob.Reader()
		if err != nil {
			return err
		}
		defer func() { _ = rc.Close() }()
		_, err = io.Copy(fw, rc)
		return err
	})
	if err != nil {
		return err
	}
	return zw.Close()
}

// Copies of a file count, not the first: that the repository really holds.
const maxArchiveRepeatedBytes = 10 << 30

func archived(e object.TreeEntry) bool {
	return e.Mode == filemode.Regular || e.Mode == filemode.Executable
}

// checkArchiveSize refuses before the first byte is sent, while the visitor can still get a message.
func checkArchiveSize(ctx context.Context, repo *gogit.Repository, tree plumbing.Hash) error {
	left := int64(maxArchiveRepeatedBytes)
	seen := repeatedSizes{}
	return newWalkBudget(ctx, repo.Storer).walk(tree, func(_ string, e object.TreeEntry) error {
		if !archived(e) {
			return nil
		}
		size, err := seen.next(repo.Storer, e.Hash)
		if err != nil {
			return err
		}
		if left -= size; left < 0 {
			return ErrTreeTooLarge
		}
		return nil
	})
}

// repeatedSizes reads the size of a file only once it comes up a second time.
type repeatedSizes map[plumbing.Hash]int64

// next returns 0 the first time it gets h, and the size of the file after that.
func (r repeatedSizes) next(st storer.EncodedObjectStorer, h plumbing.Hash) (int64, error) {
	const unread = -1
	size, again := r[h]
	if !again {
		r[h] = unread
		return 0, nil
	}
	if size != unread {
		return size, nil
	}
	size, err := objectSize(st, h)
	if err != nil {
		return 0, err
	}
	r[h] = size
	return size, nil
}

const (
	maxFileList = 2000
	// Lower than for other walks, because every view of a repository's page lists its files.
	maxFileListEntries = 100_000
)

func (s *CodeService) ListAllFiles(ctx context.Context, v RefView, ref string) ([]string, bool, error) {
	return s.listFiles(ctx, v, ref, maxFileList)
}

func (s *CodeService) listFiles(ctx context.Context, v RefView, ref string, limit int) ([]string, bool, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, false, err
	}
	commit, _, err := v.resolve(ctx, repo, ref)
	if err != nil {
		return nil, false, err
	}
	b := newWalkBudget(ctx, repo.Storer)
	b.entries = maxFileListEntries
	var files []string
	truncated := false
	err = b.walk(commit.TreeHash, func(path string, e object.TreeEntry) error {
		if !archived(e) {
			return nil
		}
		// The file past the cap proves truncation, so the walk stops there.
		if truncated = len(files) == limit; truncated {
			return storer.ErrStop
		}
		files = append(files, path)
		return nil
	})
	if errors.Is(err, ErrTreeTooLarge) {
		return files, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	return files, truncated, nil
}

type textChunk struct {
	content string
	op      gogitdiff.Operation
}

func (c textChunk) Content() string           { return c.content }
func (c textChunk) Type() gogitdiff.Operation { return c.op }

func (s *CodeService) DiffContent(ctx context.Context, oldPath, newPath string, oldContent, newContent []byte) FileDiff {
	fd := diffTexts(string(oldContent), string(newContent))
	fd.OldPath, fd.NewPath = oldPath, newPath
	return fd
}

func diffTexts(old, now string) FileDiff {
	var fd FileDiff
	chunks := lineChunks(old, now, time.Hour)
	fd.Hunks = buildHunks(chunks)
	fd.NewLines = newLineCount(chunks)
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
	return fd
}
