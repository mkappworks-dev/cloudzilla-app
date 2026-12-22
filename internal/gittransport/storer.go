// Package gittransport adapts go-git's receive-pack path. See docs/git-transport.md, "Thin packs", "Connectivity" and
// "Concurrent ref updates".
package gittransport

import (
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/storer"
)

// Hides any methods of the wrapped storer that aren't part of storer.Storer itself, above all PackfileWriter(), which
// triggers the broken fast path inside packfile.UpdateObjectStorage.
// Interface-embedding (not struct-embedding) is load-bearing here: struct-embedding *filesystem.Storage would
// re-promote PackfileWriter and defeat the wrapper.
type receivePackStorer struct {
	storer.Storer
}

// For go-git's NewReceivePackSession: it forces the slow-but-correct parse-with-storage pack-ingestion path.
func WrapForReceive(s storer.Storer) storer.Storer {
	return receivePackStorer{s}
}

// Leaves refs/pull/* out of the ref advertisement; a fork pull request's head is for the server, not for clones. Only
// IterReferences is filtered, so a ref is still readable and writable by name.
type hidePullRefs struct {
	storer.Storer
}

func HidePullRefs(s storer.Storer) storer.Storer {
	h := hidePullRefs{s}
	// go-git reuses stored deltas only when the storer it is handed implements DeltaObjectStorer, so the wrapper must
	// keep that interface or every fetch recomputes its deltas.
	if d, ok := s.(storer.DeltaObjectStorer); ok {
		return hidePullRefsDelta{hidePullRefs: h, DeltaObjectStorer: d}
	}
	return h
}

type hidePullRefsDelta struct {
	hidePullRefs
	storer.DeltaObjectStorer
}

func (h hidePullRefs) IterReferences() (storer.ReferenceIter, error) {
	it, err := h.Storer.IterReferences()
	if err != nil {
		return nil, err
	}
	return storer.NewReferenceFilteredIter(func(r *plumbing.Reference) bool {
		return !strings.HasPrefix(r.Name().String(), "refs/pull/")
	}, it), nil
}
