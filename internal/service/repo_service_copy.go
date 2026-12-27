package service

import (
	"context"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/revlist"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const copyPackWindow = 10

// copyGitDir fills dst with what everyone who can read src sees. all is true when that is the whole directory, else
// lfs names the LFS objects that the copied files point to.
func (s *RepoService) copyGitDir(ctx context.Context, src *model.Repository, dst string, defaultBranchOnly bool) (all bool, lfs []string, err error) {
	srcPath, _ := repoDirs(s.cfg.ReposRoot, src.OwnerName, src.Name)
	var refs *RefAccessService
	if s.code != nil {
		refs = s.code.refAccess
	}
	// The lock keeps the first private branch from being written into a directory that is being copied.
	err = refs.whileRefsStay(src.ID, func() error {
		strict := false
		if refs != nil {
			if strict, err = refs.lists.Strict(ctx, src.ID); err != nil {
				return err
			}
		}
		if strict {
			return nil
		}
		all = true
		if err := copyDir(srcPath, dst); err != nil {
			return err
		}
		if defaultBranchOnly {
			return pruneToDefaultBranch(dst, src.DefaultBranch)
		}
		return nil
	})
	if all || err != nil {
		return all, nil, err
	}
	lfs, err = s.copyPublicRefs(ctx, refs, src, srcPath, dst, defaultBranchOnly)
	return false, lfs, err
}

func (s *RepoService) copyPublicRefs(ctx context.Context, access *RefAccessService, src *model.Repository, srcPath, dst string, defaultBranchOnly bool) ([]string, error) {
	from, err := gogit.PlainOpen(srcPath)
	if err != nil {
		return nil, err
	}
	// Read before the view, which then knows of every private branch among them.
	refs, err := mirroredRefs(from)
	if err != nil {
		return nil, err
	}
	public, err := access.PublicView(ctx, src)
	if err != nil {
		return nil, err
	}
	var tips []plumbing.Hash
	hasDefault, others := false, false
	for name, h := range refs {
		switch {
		case name.IsBranch() && !public.SeesBranch(name.Short()):
			delete(refs, name)
			continue
		case name.IsBranch() && name.Short() == src.DefaultBranch:
			hasDefault = true
		case name.IsBranch() && defaultBranchOnly:
			others = true
			delete(refs, name)
			continue
		}
		tips = append(tips, h)
	}
	if others && !hasDefault {
		return nil, ErrForkDefaultBranchMissing
	}
	if err := initBareRepo(dst, src.DefaultBranch); err != nil {
		return nil, err
	}
	if len(tips) == 0 {
		return nil, nil
	}
	to, err := gogit.PlainOpen(dst)
	if err != nil {
		return nil, err
	}
	hashes, err := revlist.Objects(from.Storer, tips, nil)
	if err != nil {
		return nil, fmt.Errorf("list public objects: %w", err)
	}
	if err := writePack(from.Storer, to.Storer, hashes); err != nil {
		return nil, fmt.Errorf("copy public objects: %w", err)
	}
	for name, h := range refs {
		if err := to.Storer.SetReference(plumbing.NewHashReference(name, h)); err != nil {
			return nil, err
		}
	}
	pointers, err := pointersAmong(from, hashes)
	if err != nil {
		return nil, err
	}
	oids := make([]string, len(pointers))
	for i, p := range pointers {
		oids[i] = p.OID
	}
	return oids, nil
}

func writePack(from, to storer.EncodedObjectStorer, hashes []plumbing.Hash) error {
	packs, ok := to.(storer.PackfileWriter)
	if !ok {
		return fmt.Errorf("%T can't take a pack", to)
	}
	w, err := packs.PackfileWriter()
	if err != nil {
		return err
	}
	if _, err := packfile.NewEncoder(w, from, false).Encode(hashes, copyPackWindow); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}
