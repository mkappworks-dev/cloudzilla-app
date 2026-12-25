package service

import (
	"errors"
	"path"
	"slices"
	"sort"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

const ActionDir = ".cloudzilla/actions"

func isActionFile(name string) bool { return name == "action.yml" || name == "action.yaml" }

// Actions can be published from any directory of a repository, so their files are guarded by name.
func guardedCIFile(p string) bool {
	for _, dir := range []string{WorkflowDir, ActionDir} {
		if p == dir || strings.HasPrefix(p, dir+"/") {
			return true
		}
	}
	return isActionFile(path.Base(p))
}

type treePair struct {
	old, new plumbing.Hash
	// Only for paths that can still lead to a guarded directory, so that a pair seen elsewhere is not walked again.
	dir string
}

// A zero hash is an empty tree. Equal subtrees are skipped, and each differing pair is read once: a hostile tree can
// repeat one subtree so often that walking every path would never end.
func guardedCIFilesDiffer(gitRepo *gogit.Repository, old, new plumbing.Hash) (bool, error) {
	todo := []treePair{{old: old, new: new}}
	seen := map[treePair]bool{}
	for len(todo) > 0 {
		p := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if p.old == p.new || seen[p] {
			continue
		}
		seen[p] = true
		before, err := treeEntries(gitRepo, p.old)
		if err != nil {
			return false, err
		}
		after, err := treeEntries(gitRepo, p.new)
		if err != nil {
			return false, err
		}
		if !canonicalTree(after) {
			return true, nil
		}
		gone, came := subtractEntries(before, after), subtractEntries(after, before)
		for _, e := range slices.Concat(gone, came) {
			// A submodule in place of the parent can name a tree that a later push brings.
			if guardedCIFile(path.Join(p.dir, e.Name)) || e.Mode != filemode.Dir && guardedParent(p.dir, e.Name) != unguarded {
				return true, nil
			}
		}
		for _, e := range came {
			if e.Mode != filemode.Dir {
				if disguised, err := isTree(gitRepo, e.Hash); err != nil || disguised {
					return disguised, err
				}
				continue
			}
			next := treePair{new: e.Hash, dir: guardedParent(p.dir, e.Name)}
			if i := slices.IndexFunc(gone, func(o object.TreeEntry) bool { return o.Name == e.Name && o.Mode == filemode.Dir }); i >= 0 {
				next.old = gone[i].Hash
				gone = slices.Delete(gone, i, i+1)
			}
			todo = append(todo, next)
		}
		for _, e := range gone {
			if e.Mode == filemode.Dir {
				todo = append(todo, treePair{old: e.Hash, dir: guardedParent(p.dir, e.Name)})
			}
		}
	}
	return false, nil
}

const unguarded = "-"

func guardedParent(dir, name string) string {
	if p := path.Join(dir, name); p == path.Dir(WorkflowDir) {
		return p
	}
	return unguarded
}

// go-git finds a path by the first name that matches in tree order, so a tree git would never write can hide an entry
// or offer another one in its place.
func canonicalTree(entries []object.TreeEntry) bool {
	names := make(map[string]bool, len(entries))
	for _, e := range entries {
		if names[e.Name] {
			return false
		}
		names[e.Name] = true
	}
	return sort.IsSorted(object.TreeEntrySorter(entries))
}

// go-git follows a path through any entry whose hash is a tree, whatever its mode says.
func isTree(gitRepo *gogit.Repository, hash plumbing.Hash) (bool, error) {
	_, err := gitRepo.Storer.EncodedObject(plumbing.TreeObject, hash)
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return false, nil
	}
	return err == nil, err
}

var errNoFile = errors.New("no such file")

// treeEntryAt takes each part of the path as git means it, where go-git's own lookup ignores an entry's mode.
func treeEntryAt(gitRepo *gogit.Repository, tree plumbing.Hash, p string) (*object.TreeEntry, error) {
	at := object.TreeEntry{Mode: filemode.Dir, Hash: tree}
	for part := range strings.SplitSeq(p, "/") {
		if at.Mode != filemode.Dir {
			return nil, errNoFile
		}
		entries, err := treeEntries(gitRepo, at.Hash)
		if err != nil {
			return nil, err
		}
		if !canonicalTree(entries) {
			return nil, errors.New("the git tree is malformed")
		}
		i := slices.IndexFunc(entries, func(e object.TreeEntry) bool { return e.Name == part })
		if i < 0 {
			return nil, errNoFile
		}
		at = entries[i]
	}
	return &at, nil
}

func treeEntries(gitRepo *gogit.Repository, hash plumbing.Hash) ([]object.TreeEntry, error) {
	if hash.IsZero() {
		return nil, nil
	}
	tree, err := gitRepo.TreeObject(hash)
	if err != nil {
		return nil, err
	}
	return tree.Entries, nil
}

func subtractEntries(from, other []object.TreeEntry) []object.TreeEntry {
	have := make(map[object.TreeEntry]bool, len(other))
	for _, e := range other {
		have[e] = true
	}
	var out []object.TreeEntry
	for _, e := range from {
		if !have[e] {
			out = append(out, e)
		}
	}
	return out
}
