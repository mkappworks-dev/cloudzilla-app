package service

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type MissingLFSObjectError struct {
	Path string
	OID  string
}

func (e *MissingLFSObjectError) Error() string {
	return fmt.Sprintf("LFS object missing: %s points to sha256:%s, which this repository doesn't have; run `git lfs push --all` and push again", e.Path, e.OID)
}

type pointerAt struct {
	obj    LFSObject
	path   string
	commit plumbing.Hash
}

// Far more folders than the whole history of a very large repository has.
const maxLFSTreeVisits = 20_000_000

type lfsPushCheck struct {
	links *store.LFSStore
	repo  *model.Repository
	store storer.Storer

	// trees and pointers hold what an earlier commit of the push covered: its pointers were found linked, or are in the
	// check under way.
	trees    map[plumbing.Hash]struct{}
	pointers map[plumbing.Hash]struct{}
	refused  map[plumbing.Hash]error
	visits   int
	// Past maxVisits the push is refused, unlike past maxRead: the visits of a real push stay far below it.
	maxVisits int

	blobs map[plumbing.Hash]*LFSObject
	read  int
	// maxRead bounds the small blobs read; past it the check fails open, so a huge first import isn't refused. 0 is no
	// bound.
	maxRead int
	capped  bool
}

func newLFSPushCheck(links *store.LFSStore, repo *model.Repository, st storer.Storer, maxRead int) *lfsPushCheck {
	return &lfsPushCheck{links: links, repo: repo, store: st, maxRead: maxRead, maxVisits: maxLFSTreeVisits,
		trees: make(map[plumbing.Hash]struct{}), pointers: make(map[plumbing.Hash]struct{}),
		refused: make(map[plumbing.Hash]error), blobs: make(map[plumbing.Hash]*LFSObject)}
}

// check must run before the refs move, so the commits no ref reaches are the push's own. It stamps each link it
// verifies so a concurrent prune can't unlink it before the refs move.
func (c *lfsPushCheck) check(ctx context.Context, newTip plumbing.Hash) (err error) {
	commits, unread, err := gittransport.AddedCommits(c.store, []plumbing.Hash{newTip})
	if err = cmp.Or(err, unread[newTip]); err != nil {
		slog.Warn("lfs push check: walk failed; allowing push", "repo_id", c.repo.ID, "error", err)
		return nil
	}
	for _, cm := range commits {
		if err := c.refused[cm.Hash]; err != nil {
			return err
		}
	}
	defer func() {
		if err != nil {
			clear(c.trees)
			clear(c.pointers)
		}
	}()
	var pointers []pointerAt
	seen := make(map[string]bool)
	// Parents first: a commit skips what its parents hold, which is only right once they were looked at.
	for _, cm := range parentsFirstCommits(commits) {
		found, err := c.pointersOf(ctx, cm)
		if err != nil {
			return err
		}
		for _, p := range found {
			if !seen[p.obj.OID] {
				seen[p.obj.OID] = true
				pointers = append(pointers, p)
			}
		}
	}
	if len(pointers) == 0 {
		return nil
	}
	oids := make([]string, len(pointers))
	for i, p := range pointers {
		oids[i] = p.obj.OID
	}
	linked, err := c.links.TouchLinked(ctx, c.repo.ID, oids)
	if err != nil {
		return fmt.Errorf("check lfs pointers: %w", err)
	}
	for _, p := range pointers {
		if !linked[p.obj.OID] {
			err := &MissingLFSObjectError{Path: p.path, OID: p.obj.OID}
			c.refused[p.commit] = err
			return err
		}
	}
	return nil
}

func (c *lfsPushCheck) pointersOf(ctx context.Context, cm *object.Commit) ([]pointerAt, error) {
	tree, err := cm.Tree()
	if err != nil {
		return nil, nil
	}
	var bases []*object.Tree
	for _, ph := range cm.ParentHashes {
		if pc, err := object.GetCommit(c.store, ph); err == nil {
			if t, err := pc.Tree(); err == nil {
				bases = append(bases, t)
			}
		}
	}
	var out []pointerAt
	err = c.walkTree(ctx, tree, bases, "", func(obj LFSObject, path string) {
		out = append(out, pointerAt{obj: obj, path: path, commit: cm.Hash})
	})
	return out, err
}

// bases are the same directory's trees in the commit's parents.
func (c *lfsPushCheck) walkTree(ctx context.Context, tree *object.Tree, bases []*object.Tree, prefix string, found func(LFSObject, string)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.visits++; c.visits > c.maxVisits {
		return fmt.Errorf("%w: this push has more folders than the Git LFS check can go through; push fewer commits at a time", ErrTooMuchToCheck)
	}
	known := make(map[plumbing.Hash]bool)
	for _, b := range bases {
		if b.Hash == tree.Hash {
			return nil
		}
		for _, e := range b.Entries {
			if e.Mode != filemode.Submodule {
				known[e.Hash] = e.Mode == filemode.Dir
			}
		}
	}
	c.trees[tree.Hash] = struct{}{}
	for _, e := range tree.Entries {
		if isDir, ok := known[e.Hash]; ok && isDir == (e.Mode == filemode.Dir) {
			continue
		}
		switch e.Mode {
		case filemode.Submodule, filemode.Symlink:
		case filemode.Dir:
			if _, ok := c.trees[e.Hash]; ok {
				continue
			}
			sub, err := object.GetTree(c.store, e.Hash)
			if err != nil {
				continue
			}
			var subBases []*object.Tree
			for _, b := range bases {
				for _, be := range b.Entries {
					if be.Name == e.Name && be.Mode == filemode.Dir {
						if bt, err := object.GetTree(c.store, be.Hash); err == nil {
							subBases = append(subBases, bt)
						}
					}
				}
			}
			if err := c.walkTree(ctx, sub, subBases, prefix+e.Name+"/", found); err != nil {
				return err
			}
		default:
			if _, ok := c.pointers[e.Hash]; ok {
				continue
			}
			if obj := c.pointerBlob(e.Hash); obj != nil {
				c.pointers[e.Hash] = struct{}{}
				found(*obj, prefix+e.Name)
			}
		}
	}
	return nil
}

func (c *lfsPushCheck) pointerBlob(h plumbing.Hash) *LFSObject {
	if obj, ok := c.blobs[h]; ok {
		return obj
	}
	c.blobs[h] = nil
	size, err := objectSize(c.store, h)
	if err != nil || size >= LFSPointerMaxBytes {
		return nil
	}
	if c.maxRead > 0 && c.read >= c.maxRead {
		if !c.capped {
			c.capped = true
			slog.Warn("lfs push check: blob cap reached; later pointers unchecked", "repo_id", c.repo.ID, "cap", c.maxRead)
		}
		return nil
	}
	enc, err := c.store.EncodedObject(plumbing.BlobObject, h)
	if err != nil {
		return nil
	}
	c.read++
	r, err := enc.Reader()
	if err != nil {
		return nil
	}
	data, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		return nil
	}
	if obj, ok := ParseLFSPointer(data); ok {
		c.blobs[h] = &obj
	}
	return c.blobs[h]
}
