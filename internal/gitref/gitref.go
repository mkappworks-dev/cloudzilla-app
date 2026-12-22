// Package gitref moves refs with compare-and-swap, so a writer can't overwrite a ref update it never saw.
package gitref

import (
	"errors"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage"
)

var ErrMoved = errors.New("ref changed since it was read")

// Creates the ref when from is zero and deletes it when to is zero. Fails with ErrMoved if the ref doesn't hold from.
func Move(st storer.ReferenceStorer, name plumbing.ReferenceName, from, to plumbing.Hash) error {
	// go-git can't require a ref to be absent or delete one conditionally, and CheckAndSetReference on a deleted ref
	// leaves an empty loose file that breaks every ref listing; checking first narrows these gaps to the instant before
	// the write.
	cur, err := st.Reference(name)
	switch {
	case errors.Is(err, plumbing.ErrReferenceNotFound):
		if !from.IsZero() {
			return ErrMoved
		}
	case err != nil:
		return err
	case cur.Hash() != from:
		return ErrMoved
	}

	if to.IsZero() {
		return st.RemoveReference(name)
	}
	var old *plumbing.Reference
	if !from.IsZero() {
		old = plumbing.NewHashReference(name, from)
	}
	err = st.CheckAndSetReference(plumbing.NewHashReference(name, to), old)
	if errors.Is(err, storage.ErrReferenceHasChanged) || errors.Is(err, plumbing.ErrReferenceNotFound) {
		return ErrMoved
	}
	return err
}
