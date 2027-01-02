package gittransport

import (
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
)

// Hides any methods of the wrapped storer that aren't part of storer.Storer itself, above all PackfileWriter(), which
// triggers the broken fast path inside packfile.UpdateObjectStorage. A pushed pack only gets there past receivePack.
// Interface-embedding (not struct-embedding) is load-bearing here: struct-embedding *filesystem.Storage would
// re-promote PackfileWriter and defeat the wrapper.
type receivePackStorer struct {
	storer.Storer
}

func (s receivePackStorer) MoveRef(name plumbing.ReferenceName, from, to plumbing.Hash) error {
	return gitref.Move(s.Storer, name, from, to)
}

func WrapForReceive(s storer.Storer) storer.Storer {
	return receivePackStorer{s}
}

// IsServerRef reports a ref that only the server writes: a fork pull request's head, or a merge queue's commit.
// Any spelling counts, because "refs/QUEUE/1" is the same file on a file system that ignores case. So do the folders
// themselves: a ref "refs/queue" is a file where the folder has to go.
func IsServerRef(name plumbing.ReferenceName) bool {
	n := strings.ToLower(name.String()) + "/"
	return strings.HasPrefix(n, "refs/pull/") || strings.HasPrefix(n, "refs/queue/")
}

// Leaves the server's own refs out of the ref advertisement, as they aren't for clones. Only IterReferences is filtered,
// so a ref is still readable and writable by name.
type hideServerRefs struct {
	storer.Storer
}

func HideServerRefs(s storer.Storer) storer.Storer {
	h := hideServerRefs{s}
	// go-git reuses stored deltas only when the storer it is handed implements DeltaObjectStorer, so the wrapper must
	// keep that interface or every fetch recomputes its deltas.
	if d, ok := s.(storer.DeltaObjectStorer); ok {
		return hideServerRefsDelta{hideServerRefs: h, DeltaObjectStorer: d}
	}
	return h
}

type hideServerRefsDelta struct {
	hideServerRefs
	storer.DeltaObjectStorer
}

func (h hideServerRefs) IterReferences() (storer.ReferenceIter, error) {
	it, err := h.Storer.IterReferences()
	if err != nil {
		return nil, err
	}
	return storer.NewReferenceFilteredIter(func(r *plumbing.Reference) bool {
		return !IsServerRef(r.Name())
	}, it), nil
}
