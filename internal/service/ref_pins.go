package service

import (
	"errors"
	"sync"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage"
)

// Pinned is v for a page that reads the same branch many times: each ref keeps the commit that the first read found, so
// a push meanwhile can't show on one half of the page only. Use it to read; a pin is out of date for a write.
func (v RefView) Pinned() RefView {
	v.pins = &refPins{refs: map[plumbing.ReferenceName]*plumbing.Reference{}}
	return v
}

// refPins holds nil for a ref that didn't exist.
type refPins struct {
	mu   sync.Mutex
	refs map[plumbing.ReferenceName]*plumbing.Reference
}

type pinnedStorer struct {
	storage.Storer
	pins *refPins
}

func (s pinnedStorer) Reference(name plumbing.ReferenceName) (*plumbing.Reference, error) {
	s.pins.mu.Lock()
	defer s.pins.mu.Unlock()
	ref, ok := s.pins.refs[name]
	if !ok {
		var err error
		if ref, err = s.Storer.Reference(name); err != nil && !errors.Is(err, plumbing.ErrReferenceNotFound) {
			return nil, err
		}
		s.pins.refs[name] = ref
	}
	if ref == nil {
		return nil, plumbing.ErrReferenceNotFound
	}
	return ref, nil
}

// IterReferences puts the pinned commits in, because a limited view shows a commit only when a listed ref reaches it.
func (s pinnedStorer) IterReferences() (storer.ReferenceIter, error) {
	it, err := s.Storer.IterReferences()
	if err != nil {
		return nil, err
	}
	s.pins.mu.Lock()
	defer s.pins.mu.Unlock()
	var refs []*plumbing.Reference
	err = it.ForEach(func(r *plumbing.Reference) error {
		if _, ok := s.pins.refs[r.Name()]; !ok {
			refs = append(refs, r)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, r := range s.pins.refs {
		if r != nil {
			refs = append(refs, r)
		}
	}
	return storer.NewReferenceSliceIter(refs), nil
}
