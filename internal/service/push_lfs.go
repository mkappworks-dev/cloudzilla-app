package service

import (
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

// MissingLFSObjectError refuses a push whose pointer names an object the repository doesn't link.
type MissingLFSObjectError struct {
	Path string
	OID  string
}

func (e *MissingLFSObjectError) Error() string {
	return fmt.Sprintf("LFS object missing: %s points to sha256:%s, which this repository doesn't have; run `git lfs push --all` and push again", e.Path, e.OID)
}

type pointerAt struct {
	obj  LFSObject
	path string
}

// lfsPushCheck verifies the pointers the new commits of one push add against the repository's links.
type lfsPushCheck struct {
	links *store.LFSStore
	repo  *model.Repository
	store storer.Storer

	byCommit map[plumbing.Hash][]pointerAt
	blobs    map[plumbing.Hash]*LFSObject
	read     int
	// maxRead bounds the small blobs read; past it the check fails open, so a huge first import isn't refused. 0 is no
	// bound.
	maxRead int
	capped  bool
}

func newLFSPushCheck(links *store.LFSStore, repo *model.Repository, st storer.Storer, maxRead int) *lfsPushCheck {
	return &lfsPushCheck{links: links, repo: repo, store: st, maxRead: maxRead,
		byCommit: make(map[plumbing.Hash][]pointerAt), blobs: make(map[plumbing.Hash]*LFSObject)}
}

// check must run before the refs move, so the commits no ref reaches are the push's own. It stamps each link it
// verifies so a concurrent prune can't unlink it before the refs move.
func (c *lfsPushCheck) check(ctx context.Context, newTip plumbing.Hash) error {
	commits, err := gittransport.AddedCommits(c.store, []plumbing.Hash{newTip})
	if err != nil {
		slog.Warn("lfs push check: walk failed; allowing push", "repo_id", c.repo.ID, "error", err)
		return nil
	}
	var pointers []pointerAt
	seen := make(map[string]bool)
	for _, cm := range commits {
		for _, p := range c.pointersOf(cm) {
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
			return &MissingLFSObjectError{Path: p.path, OID: p.obj.OID}
		}
	}
	return nil
}

func (c *lfsPushCheck) pointersOf(cm *object.Commit) []pointerAt {
	if ps, ok := c.byCommit[cm.Hash]; ok {
		return ps
	}
	var out []pointerAt
	tree, err := cm.Tree()
	if err == nil {
		var bases []*object.Tree
		for _, ph := range cm.ParentHashes {
			if pc, err := object.GetCommit(c.store, ph); err == nil {
				if t, err := pc.Tree(); err == nil {
					bases = append(bases, t)
				}
			}
		}
		out = c.walkTree(tree, bases, "", out)
	}
	c.byCommit[cm.Hash] = out
	return out
}

// walkTree collects the pointers tree adds over bases, the same trees one level down in the commit's parents.
func (c *lfsPushCheck) walkTree(tree *object.Tree, bases []*object.Tree, prefix string, out []pointerAt) []pointerAt {
	known := make(map[plumbing.Hash]bool)
	for _, b := range bases {
		if b.Hash == tree.Hash {
			return out
		}
		for _, e := range b.Entries {
			if e.Mode != filemode.Submodule {
				known[e.Hash] = e.Mode == filemode.Dir
			}
		}
	}
	for _, e := range tree.Entries {
		if isDir, ok := known[e.Hash]; ok && isDir == (e.Mode == filemode.Dir) {
			continue
		}
		switch e.Mode {
		case filemode.Submodule, filemode.Symlink:
		case filemode.Dir:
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
			out = c.walkTree(sub, subBases, prefix+e.Name+"/", out)
		default:
			if obj := c.pointerBlob(e.Hash); obj != nil {
				out = append(out, pointerAt{obj: *obj, path: prefix + e.Name})
			}
		}
	}
	return out
}

func (c *lfsPushCheck) pointerBlob(h plumbing.Hash) *LFSObject {
	if obj, ok := c.blobs[h]; ok {
		return obj
	}
	c.blobs[h] = nil
	size, err := c.store.EncodedObjectSize(h)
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
