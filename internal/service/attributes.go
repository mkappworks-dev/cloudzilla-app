package service

import (
	"context"
	"io"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitattributes"
)

const (
	// Well under a second of work each. A page asks for the first on every view, and the second is cached.
	diffAttributeSteps     = 20_000_000
	languageAttributeSteps = 200_000_000
	// What reading a file costs besides its length, so that empty ones count too.
	attributeFileSteps = 5_000
)

// attributeReader fills a set from the .gitattributes files of one tree, each folder once.
type attributeReader struct {
	b   *walkBudget
	set *gitattributes.Set
	// The tree of each folder looked at, zero for one that isn't there.
	folders map[string]plumbing.Hash
}

func newAttributeReader(ctx context.Context, st storer.EncodedObjectStorer, tree plumbing.Hash, steps int) *attributeReader {
	r := &attributeReader{b: newWalkBudget(ctx, st), set: gitattributes.New(steps), folders: map[string]plumbing.Hash{"": tree}}
	r.add("", r.entries(tree))
	return r
}

// add takes a file it can't read for a missing one: attributes only change how a file is shown.
func (r *attributeReader) add(dir string, entries []object.TreeEntry) {
	e, ok := treeEntry(entries, gitattributes.FileName, false)
	// Git doesn't follow a link here either.
	if !ok || r.set.Spent() || !e.Mode.IsFile() || e.Mode == filemode.Symlink {
		return
	}
	r.set.Charge(attributeFileSteps)
	if size, err := diffedSize(r.b.st, e.Hash); err != nil || size > gitattributes.MaxFileBytes {
		return
	}
	blob, err := object.GetBlob(r.b.st, e.Hash)
	if err != nil {
		return
	}
	src, err := blob.Reader()
	if err != nil {
		return
	}
	defer func() { _ = src.Close() }()
	if text, err := io.ReadAll(src); err == nil {
		r.set.Add(dir, string(text))
	}
}

func (r *attributeReader) of(path string) (gitattributes.Attributes, bool) {
	for i := range len(path) {
		if path[i] != '/' {
			continue
		}
		if r.set.Charge(gitattributes.LookupSteps(path[:i])); r.set.Spent() {
			break
		}
		r.visit(path[:i])
	}
	return r.set.Of(path)
}

// entries charges a folder's size before each time it is read: one too large for walkBudget to keep is read again for
// every folder in it.
func (r *attributeReader) entries(folder plumbing.Hash) []object.TreeEntry {
	if _, kept := r.b.folders[folder]; !kept && !folder.IsZero() {
		size, err := diffedSize(r.b.st, folder)
		if err != nil {
			return nil
		}
		if r.set.Charge(int(size)); r.set.Spent() {
			return nil
		}
	}
	return r.b.folderOrNone(folder)
}

// visit is for a folder whose parent was visited.
func (r *attributeReader) visit(dir string) {
	if _, seen := r.folders[dir]; seen {
		return
	}
	at, name := "", dir
	if i := strings.LastIndexByte(dir, '/'); i >= 0 {
		at, name = dir[:i], dir[i+1:]
	}
	r.folders[dir] = plumbing.ZeroHash
	e, ok := treeEntry(r.entries(r.folders[at]), name, true)
	if !ok || e.Mode != filemode.Dir {
		return
	}
	r.folders[dir] = e.Hash
	r.add(dir, r.entries(e.Hash))
}

// treeEntry relies on Git's order, in which a folder sorts as if its name ended in a slash.
func treeEntry(entries []object.TreeEntry, name string, folder bool) (object.TreeEntry, bool) {
	key := func(e object.TreeEntry) string {
		if e.Mode == filemode.Dir {
			return e.Name + "/"
		}
		return e.Name
	}
	want := name
	if folder {
		want += "/"
	}
	i, ok := slices.BinarySearchFunc(entries, want, func(e object.TreeEntry, want string) int { return strings.Compare(key(e), want) })
	if !ok {
		return object.TreeEntry{}, false
	}
	return entries[i], true
}

// markFiles sets what the .gitattributes files of tree say about files. They decide how a file is shown and never
// whether it is, so past a limit every file stays unmarked.
func markFiles(ctx context.Context, st storer.EncodedObjectStorer, tree plumbing.Hash, files []FileDiff) {
	if len(files) == 0 {
		return
	}
	r := newAttributeReader(ctx, st, tree, diffAttributeSteps)
	marks := make([]gitattributes.Attributes, len(files))
	for i, f := range files {
		var ok bool
		if marks[i], ok = r.of(f.DisplayPath()); !ok || ctx.Err() != nil {
			return
		}
	}
	for i, m := range marks {
		f := &files[i]
		f.Generated, f.DiffOff, f.Language = m.Generated, m.DiffOff && !f.IsBinary, m.Language
	}
}

// UnmarkedFirst is the order in which files share a limit, so that a collapsed file doesn't use up what an open one needs.
func UnmarkedFirst(files []FileDiff) []int {
	order := make([]int, 0, len(files))
	for _, marked := range []bool{false, true} {
		for i := range files {
			if files[i].Marked() == marked {
				order = append(order, i)
			}
		}
	}
	return order
}
