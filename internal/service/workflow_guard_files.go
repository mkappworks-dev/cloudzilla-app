package service

import (
	"path"
	"slices"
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
		gone, came := subtractEntries(before, after), subtractEntries(after, before)
		for _, e := range slices.Concat(gone, came) {
			if guardedCIFile(path.Join(p.dir, e.Name)) {
				return true, nil
			}
		}
		for _, e := range came {
			if e.Mode != filemode.Dir {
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

func guardedParent(dir, name string) string {
	if p := path.Join(dir, name); p == path.Dir(WorkflowDir) {
		return p
	}
	return "-"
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
