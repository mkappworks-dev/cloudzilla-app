// Package gitref moves refs with compare-and-swap, so a writer can't overwrite a ref update it never saw.
package gitref

import (
	"errors"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

var ErrMoved = errors.New("ref changed since it was read")

// Mover is a storer that wraps another one and passes a Move on to it.
type Mover interface {
	MoveRef(name plumbing.ReferenceName, from, to plumbing.Hash) error
}

// Creates the ref when from is zero and deletes it when to is zero. Fails with ErrMoved if the ref doesn't hold from.
// A reader of a repository on disk sees the old or the new commit.
func Move(st storer.ReferenceStorer, name plumbing.ReferenceName, from, to plumbing.Hash) error {
	// go-git can't delete a ref conditionally; checking first narrows that gap to the instant before the write.
	if err := holds(st, name, from); err != nil {
		return err
	}
	if to.IsZero() {
		return st.RemoveReference(name)
	}
	switch st := st.(type) {
	case *filesystem.Storage:
		return moveOnDisk(st, name, from, to)
	case Mover:
		return st.MoveRef(name, from, to)
	}
	return setByGoGit(st, name, from, to)
}

func holds(st storer.ReferenceStorer, name plumbing.ReferenceName, from plumbing.Hash) error {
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
	return nil
}

// setByGoGit can't require a ref to be absent, and empties the file before it writes the commit.
func setByGoGit(st storer.ReferenceStorer, name plumbing.ReferenceName, from, to plumbing.Hash) error {
	var old *plumbing.Reference
	if !from.IsZero() {
		old = plumbing.NewHashReference(name, from)
	}
	err := st.CheckAndSetReference(plumbing.NewHashReference(name, to), old)
	if errors.Is(err, storage.ErrReferenceHasChanged) || errors.Is(err, plumbing.ErrReferenceNotFound) {
		return ErrMoved
	}
	return err
}
