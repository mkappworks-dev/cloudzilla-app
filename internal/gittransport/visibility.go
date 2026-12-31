package gittransport

import (
	"container/heap"
	"context"
	"errors"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/plumbing/transport"
)

// visibility tells what a client that may not see every ref may name. Anything else gets the error of an object that
// isn't stored. A nil *visibility allows everything.
type visibility struct {
	s          storer.Storer
	seesCommit func(plumbing.Hash) (bool, error)
	// The objects this push sent, and those the refs were found to reach so far.
	found map[plumbing.Hash]struct{}
	// The commits whose trees are still unread. A tree or a blob doesn't say who holds it, so looking for one reads
	// history from the newest commit on; one the client may not name costs a read of all of it.
	unread *commitQueue
	queued map[plumbing.Hash]struct{}
	conn   *connectivity
}

func newVisibility(s storer.Storer, seesCommit func(plumbing.Hash) (bool, error)) *visibility {
	return &visibility{s: s, seesCommit: seesCommit, found: map[plumbing.Hash]struct{}{}}
}

func (v *visibility) requireHash(h plumbing.Hash) error {
	if v == nil {
		return nil
	}
	if _, ok := v.found[h]; ok {
		return nil
	}
	obj, err := v.s.EncodedObject(plumbing.AnyObject, h)
	if err != nil {
		return err
	}
	return v.require(obj)
}

func (v *visibility) require(obj plumbing.EncodedObject) error {
	if v == nil {
		return nil
	}
	h := obj.Hash()
	if _, ok := v.found[h]; ok {
		return nil
	}
	if obj.Type() == plumbing.CommitObject {
		sees, err := v.seesCommit(h)
		if err != nil {
			return err
		}
		if !sees {
			return plumbing.ErrObjectNotFound
		}
		return nil
	}
	if err := v.start(); err != nil {
		return err
	}
	for {
		if _, ok := v.found[h]; ok {
			return nil
		}
		if v.unread.Len() == 0 || obj.Type() == plumbing.TagObject {
			return plumbing.ErrObjectNotFound
		}
		cm := heap.Pop(v.unread).(queuedCommit).c
		if err := v.readTree(cm.tree); err != nil {
			return err
		}
		for _, p := range cm.parents {
			if err := v.queue(p); err != nil {
				return err
			}
		}
	}
}

func (v *visibility) start() error {
	if v.unread != nil {
		return nil
	}
	v.unread, v.queued, v.conn = &commitQueue{}, map[plumbing.Hash]struct{}{}, newConnectivity(v.s)
	refs, err := v.s.IterReferences()
	if err != nil {
		return err
	}
	return refs.ForEach(func(ref *plumbing.Reference) error {
		if ref.Type() != plumbing.HashReference {
			return nil
		}
		return v.startAt(ref.Hash())
	})
}

func (v *visibility) startAt(h plumbing.Hash) error {
	obj, err := v.s.EncodedObject(plumbing.AnyObject, h)
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch obj.Type() {
	case plumbing.CommitObject:
		return v.queue(h)
	case plumbing.TagObject:
		v.found[h] = struct{}{}
		tag, err := object.DecodeTag(v.s, obj)
		if err != nil {
			return err
		}
		return v.startAt(tag.Target)
	case plumbing.TreeObject:
		return v.readTree(h)
	}
	v.found[h] = struct{}{}
	return nil
}

func (v *visibility) queue(h plumbing.Hash) error {
	if _, ok := v.queued[h]; ok {
		return nil
	}
	v.queued[h] = struct{}{}
	cm, err := v.conn.commit(h)
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	v.unread.add(cm)
	return nil
}

func (v *visibility) readTree(h plumbing.Hash) error {
	for todo := []plumbing.Hash{h}; len(todo) > 0; {
		h := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		// A tree the client sent is in found with its entries unchecked, so what was read is kept apart.
		if _, ok := v.conn.trees[h]; ok {
			continue
		}
		v.conn.trees[h] = struct{}{}
		v.found[h] = struct{}{}
		tree, err := object.GetTree(v.s, h)
		if errors.Is(err, plumbing.ErrObjectNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		for _, e := range tree.Entries {
			switch e.Mode {
			case filemode.Submodule:
			case filemode.Dir:
				todo = append(todo, e.Hash)
			default:
				v.found[e.Hash] = struct{}{}
			}
		}
	}
	return nil
}

// sent returns the commits whose trees still have to be checked: those the client sent. The others it has to see.
func (v *visibility) sent(added []*commitInfo) ([]*commitInfo, error) {
	if v == nil {
		return added, nil
	}
	var sent []*commitInfo
	for _, cm := range added {
		if _, ok := v.found[cm.hash]; ok {
			sent = append(sent, cm)
			continue
		}
		if err := v.requireHash(cm.hash); err != nil {
			return nil, err
		}
	}
	return sent, nil
}

type limitedUpload struct {
	transport.UploadPackSession
	seen *visibility
}

// UploadPack refuses a want that git's own clients never send: they ask for what was advertised.
func (l limitedUpload) UploadPack(ctx context.Context, req *packp.UploadPackRequest) (*packp.UploadPackResponse, error) {
	for _, want := range req.Wants {
		obj, err := l.seen.s.EncodedObject(plumbing.AnyObject, want)
		if err != nil {
			return nil, err
		}
		if t := obj.Type(); t == plumbing.TreeObject || t == plumbing.BlobObject {
			return nil, plumbing.ErrObjectNotFound
		}
		if err := l.seen.require(obj); err != nil {
			return nil, err
		}
	}
	var haves []plumbing.Hash
	for _, have := range req.Haves {
		// An unseen commit has to be as useless to the client as one that isn't stored.
		if sees, err := l.seen.seesCommit(have); err != nil {
			return nil, err
		} else if sees {
			haves = append(haves, have)
		}
	}
	req.Haves = haves
	return l.UploadPackSession.UploadPack(ctx, req)
}
