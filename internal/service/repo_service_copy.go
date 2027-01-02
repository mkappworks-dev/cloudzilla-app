package service

import (
	"context"
	"fmt"
	"strings"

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
	var from *gogit.Repository
	var public RefView
	var names map[plumbing.ReferenceName]plumbing.Hash
	var refs *RefAccessService
	if s.code != nil {
		refs = s.code.refAccess
	}
	// The lock keeps the first private branch from being written into a directory that is being copied, and a private
	// branch from being deleted between the two reads, after which it would look visible.
	err = refs.whileNoneTurnsPrivate(src.ID, func() error {
		strict := false
		if refs != nil {
			if strict, err = refs.lists.Strict(ctx, src.ID); err != nil {
				return err
			}
		}
		if strict {
			if from, err = gogit.PlainOpen(srcPath); err != nil {
				return err
			}
			if names, err = mirroredRefs(from); err != nil {
				return err
			}
			public, err = refs.PublicView(ctx, src)
			return err
		}
		all = true
		if err := copyDir(srcPath, dst); err != nil {
			return err
		}
		if err := dropQueueRefs(dst); err != nil {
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
	lfs, err = copyPublicRefs(public, from, names, dst, defaultBranchOnly)
	return false, lfs, err
}

func dropQueueRefs(gitDir string) error {
	repo, err := gogit.PlainOpen(gitDir)
	if err != nil {
		return err
	}
	refs, err := repo.References()
	if err != nil {
		return err
	}
	var drop []plumbing.ReferenceName
	if err := refs.ForEach(func(r *plumbing.Reference) error {
		if strings.HasPrefix(r.Name().String()+"/", queueRefs) {
			drop = append(drop, r.Name())
		}
		return nil
	}); err != nil {
		return err
	}
	for _, name := range drop {
		if err := repo.Storer.RemoveReference(name); err != nil {
			return err
		}
	}
	return nil
}

func copyPublicRefs(public RefView, from *gogit.Repository, refs map[plumbing.ReferenceName]plumbing.Hash, dst string, defaultBranchOnly bool) ([]string, error) {
	var tips []plumbing.Hash
	hasDefault, others := false, false
	for name, h := range refs {
		switch {
		case name.IsBranch() && !public.SeesBranch(name.Short()):
			delete(refs, name)
			continue
		case name.IsBranch() && name.Short() == public.repo.DefaultBranch:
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
	if err := initBareRepo(dst, public.repo.DefaultBranch); err != nil {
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
