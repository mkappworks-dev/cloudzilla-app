package service

import (
	"context"
	"errors"
	"io"
	"maps"
	"path"
	"slices"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
)

// ErrRefNameUnavailable is all that somebody who picks the name of a hidden branch is told.
var ErrRefNameUnavailable = errors.New("this name isn't available")

// refViewStorer leaves out the refs a viewer can't see, for reading and for writing. Objects are not filtered: a commit
// named by its SHA has to go through RefView.commitAt.
type refViewStorer struct {
	storage.Storer
	ctx context.Context
	v   RefView
}

func (s *CodeService) openView(ctx context.Context, v RefView) (*gogit.Repository, error) {
	if v.repo == nil {
		return nil, gogit.ErrRepositoryNotExists
	}
	repo, err := s.openRepo(ctx, v.repo.OwnerName, v.repo.Name)
	if err == nil && v.pins != nil {
		repo, err = gogit.Open(pinnedStorer{repo.Storer, v.pins}, nil)
	}
	if err != nil || v.limits == nil {
		return repo, err
	}
	return gogit.Open(refViewStorer{repo.Storer, ctx, v}, nil)
}

// unfiltered undoes openView for the walk that decides what the view holds.
func unfiltered(repo *gogit.Repository) (*gogit.Repository, error) {
	switch st := repo.Storer.(type) {
	case refViewStorer:
		return gogit.Open(st.Storer, nil)
	case fallbackStorer:
		if own, ok := st.Storer.(refViewStorer); ok {
			return gogit.Open(fallbackStorer{own.Storer, st.head}, nil)
		}
	}
	return repo, nil
}

func (s refViewStorer) Reference(name plumbing.ReferenceName) (*plumbing.Reference, error) {
	// The real HEAD names a branch this view hides, and go-git opens no repository without one.
	if s.v.limits.only != nil && name == plumbing.HEAD {
		if branches := slices.Sorted(maps.Keys(s.v.limits.only)); len(branches) > 0 {
			return plumbing.NewSymbolicReference(name, plumbing.NewBranchReferenceName(branches[0])), nil
		}
	}
	if s.v.limits.only != nil && (!name.IsBranch() || !s.v.SeesBranch(name.Short())) {
		return nil, plumbing.ErrReferenceNotFound
	}
	if name == plumbing.HEAD {
		return s.Storer.Reference(name)
	}
	// go-git joins a name to the repository's path, so "refs/heads/../heads/x" would open refs/heads/x.
	if path.Clean(name.String()) != name.String() || strings.Contains(name.String(), `\`) {
		return nil, plumbing.ErrReferenceNotFound
	}
	if number, ok := pullOfRef(name); ok {
		sees, err := s.v.limits.svc.lists.PullVisible(s.ctx, s.v.repo.ID, number, s.v.limits.lists)
		if err != nil {
			return nil, err
		}
		if !sees {
			return nil, plumbing.ErrReferenceNotFound
		}
		return s.Storer.Reference(name)
	}
	if name.IsTag() {
		return s.Storer.Reference(name)
	}
	if !name.IsBranch() {
		// "refs/HEADS/x" is refs/heads/x on a file system that ignores case.
		return exactRef(s.Storer, name)
	}
	if !s.v.SeesBranch(name.Short()) {
		return nil, plumbing.ErrReferenceNotFound
	}
	for hidden := range s.v.limits.hidden {
		// A file system that ignores case would open the hidden branch under this name.
		if strings.EqualFold(hidden, name.Short()) {
			return exactRef(s.Storer, name)
		}
	}
	return s.Storer.Reference(name)
}

func (s refViewStorer) IterReferences() (storer.ReferenceIter, error) {
	it, err := s.Storer.IterReferences()
	if err != nil {
		return nil, err
	}
	return storer.NewReferenceFilteredIter(func(r *plumbing.Reference) bool {
		n := r.Name()
		return !gittransport.IsServerRef(n) && s.v.seesRef(n)
	}, it), nil
}

// go-git sends stored deltas as they are only from a storer that has this method.
func (s refViewStorer) DeltaObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	if d, ok := s.Storer.(storer.DeltaObjectStorer); ok {
		return d.DeltaObject(t, h)
	}
	return s.EncodedObject(t, h)
}

func (s refViewStorer) SetReference(ref *plumbing.Reference) error {
	if s.v.nameTaken(ref.Name()) {
		return ErrRefNameUnavailable
	}
	return s.Storer.SetReference(ref)
}

func (s refViewStorer) CheckAndSetReference(ref, old *plumbing.Reference) error {
	if s.v.nameTaken(ref.Name()) {
		return ErrRefNameUnavailable
	}
	return s.Storer.CheckAndSetReference(ref, old)
}

func (s refViewStorer) MoveRef(name plumbing.ReferenceName, from, to plumbing.Hash) error {
	if s.v.nameTaken(name) {
		return ErrRefNameUnavailable
	}
	return gitref.Move(s.Storer, name, from, to)
}

func (s refViewStorer) RemoveReference(name plumbing.ReferenceName) error {
	if _, err := s.Reference(name); err != nil {
		return err
	}
	return s.Storer.RemoveReference(name)
}

// nameTaken reports a branch name that a hidden branch has, or that can't exist beside it, as a can't beside a/b.
func (v RefView) nameTaken(name plumbing.ReferenceName) bool {
	if v.limits == nil {
		return false
	}
	if v.limits.only != nil {
		return !name.IsBranch() || !v.SeesBranch(name.Short())
	}
	// Any spelling of refs/heads/ is that folder on a file system that ignores case.
	want, ok := strings.CutPrefix(strings.ToLower(name.String()), "refs/heads/")
	if !ok {
		return false
	}
	for hidden := range v.limits.hidden {
		have := strings.ToLower(hidden)
		if have == want || strings.HasPrefix(have, want+"/") || strings.HasPrefix(want, have+"/") {
			return true
		}
	}
	return false
}

func exactRef(st storer.ReferenceStorer, name plumbing.ReferenceName) (*plumbing.Reference, error) {
	refs, err := st.IterReferences()
	if err != nil {
		return nil, err
	}
	defer refs.Close()
	for {
		ref, err := refs.Next()
		if errors.Is(err, io.EOF) {
			return nil, plumbing.ErrReferenceNotFound
		}
		if err != nil {
			return nil, err
		}
		if ref.Name() == name {
			return ref, nil
		}
	}
}

// commitAt answers plumbing.ErrObjectNotFound for a commit the viewer can't see.
func (v RefView) commitAt(ctx context.Context, repo *gogit.Repository, sha string) (*object.Commit, error) {
	h := plumbing.NewHash(sha)
	sees, err := v.seesCommitIn(ctx, repo, h)
	if err != nil {
		return nil, err
	}
	if !sees {
		return nil, plumbing.ErrObjectNotFound
	}
	return repo.CommitObject(h)
}
