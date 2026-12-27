package service

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// None of these may name a branch, a list or a person: the pusher may be somebody who can't see the private branch.
var (
	ErrWouldPublish     = errors.New("this would publish commits of a private branch; open a pull request instead")
	ErrTagWouldPublish  = errors.New("this tag would publish commits of a private branch")
	ErrOtherInviteList  = errors.New("some of these commits belong to a private branch with another invite list")
	ErrOnlyNewIsPrivate = errors.New("the private option only works for a new branch; use Make private for an existing one")
	ErrDefaultPrivate   = errors.New("the default branch can't be private")
	ErrViewChanged      = errors.New("the repository changed meanwhile; try again")
	ErrNoPrivateOwner   = errors.New("a private branch needs a person who creates it")
)

// ErrPublishUnconfirmed goes to somebody who sees the pull request, so it may say that its commits are private.
var ErrPublishUnconfirmed = errors.New("this merge shows private commits to more people; confirm it with publish_private")

func isPublishRefusal(err error) bool {
	for _, target := range []error{ErrWouldPublish, ErrTagWouldPublish, ErrOtherInviteList, ErrOnlyNewIsPrivate, ErrDefaultPrivate, ErrNoPrivateOwner, ErrViewChanged, ErrRefNameUnavailable} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// refMove is one accepted ref update. settle must be called on it, once: it holds the repository's lock.
type refMove struct {
	notice string
	// Whether the branch is private, or was until this delete.
	private bool
	settle  func(moved bool)
}

// beginMove decides what a ref update does to private commits, and writes the row that hides a new branch before its
// ref exists. The lock keeps a delete and a create of one name apart, or the delete could unhide the new branch.
func (s *RefAccessService) beginMove(ctx context.Context, v RefView, git *gogit.Repository, cmd *packp.Command, private bool) (refMove, error) {
	open := refMove{settle: func(bool) {}}
	// A view made from names alone has no repository ID. Only tests and the seed move refs with one.
	if s == nil || v.repo == nil || v.repo.ID == 0 {
		return open, nil
	}
	strict, err := s.lists.Strict(ctx, v.repo.ID)
	if err != nil || !strict && !private {
		return open, err
	}
	lock := s.moveLock(v.repo.ID)
	lock.Lock()
	m, err := s.decideMove(ctx, v, git, cmd, private)
	if err != nil {
		lock.Unlock()
		return refMove{}, err
	}
	return refMove{notice: m.notice, private: m.private, settle: func(moved bool) {
		defer lock.Unlock()
		m.settle(moved)
	}}, nil
}

// whileRefsStay runs f while no branch of the repository becomes private.
func (s *RefAccessService) whileRefsStay(repoID int64, f func() error) error {
	if s == nil {
		return f()
	}
	lock := s.moveLock(repoID)
	lock.Lock()
	defer lock.Unlock()
	return f()
}

// land runs move, which merges heads into base, unless that shows private commits and v's merger didn't agree to it.
func (s *RefAccessService) land(ctx context.Context, v RefView, git *gogit.Repository, base string, heads []plumbing.Hash, move func() error) error {
	if s == nil || v.repoID() == 0 {
		return move()
	}
	return s.whileRefsStay(v.repo.ID, func() error {
		shown, audience, err := s.shownByMerge(ctx, v.repo, git, base, heads)
		if err != nil {
			return err
		}
		if len(shown) > 0 {
			agreed := false
			if v.publishes != nil {
				if agreed, err = v.publishes(ctx, audience); err != nil {
					return err
				}
			}
			if !agreed {
				return ErrPublishUnconfirmed
			}
		}
		name := plumbing.NewBranchReferenceName(base)
		was, err := rawBranchTip(git, name)
		if err != nil {
			return err
		}
		if err := move(); err != nil {
			return err
		}
		if len(shown) > 0 {
			s.releaseSecrets(ctx, v.repo)
			if now, err := rawBranchTip(git, name); err != nil {
				slog.Error("private branch: published commits aren't counted", "repo_id", v.repo.ID, "error", err)
			} else if audience == 0 {
				s.countCommits(v.repo, git, []*packp.Command{{Name: name, Old: was, New: now}})
			}
		}
		for _, list := range slices.Sorted(maps.Keys(shown)) {
			s.record(context.WithoutCancel(ctx), v.repo, &v.merger, model.AuditActionPrivateBranchMerge, list, nil)
		}
		return nil
	})
}

// shownByMerge returns the lists whose commits merging heads into base shows to people who aren't on them, and
// base's own list, or 0 when everybody sees base.
func (s *RefAccessService) shownByMerge(ctx context.Context, repo *model.Repository, git *gogit.Repository, base string, heads []plumbing.Hash) (shown map[int64]bool, audience int64, err error) {
	strict, err := s.lists.Strict(ctx, repo.ID)
	if err != nil || !strict {
		return nil, 0, err
	}
	live, err := s.lists.LiveBranches(ctx, repo.ID)
	if err != nil {
		return nil, 0, err
	}
	shown = map[int64]bool{}
	for _, head := range heads {
		held, err := s.privateListsOf(ctx, repo, git, live, head)
		if err != nil {
			return nil, 0, err
		}
		maps.Copy(shown, held)
	}
	delete(shown, live[base])
	return shown, live[base], nil
}

// rawBranchTip is the zero hash for a branch that doesn't exist.
func rawBranchTip(git *gogit.Repository, name plumbing.ReferenceName) (plumbing.Hash, error) {
	raw, err := unfiltered(git)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	ref, err := raw.Reference(name, true)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return plumbing.ZeroHash, nil
	}
	if err != nil {
		return plumbing.ZeroHash, err
	}
	return ref.Hash(), nil
}

func (s *RefAccessService) moveLock(repoID int64) *sync.Mutex {
	lock, _ := s.moves.LoadOrStore(repoID, &sync.Mutex{})
	return lock.(*sync.Mutex)
}

func (s *RefAccessService) decideMove(ctx context.Context, v RefView, git *gogit.Repository, cmd *packp.Command, private bool) (refMove, error) {
	open := refMove{settle: func(bool) {}}
	onList := v.newOnList
	// An earlier ref of the same push may have made a list, and so may somebody else since the view was made.
	if v.asked {
		fresh, err := s.View(ctx, v.repo, v.viewer)
		if err != nil {
			return open, err
		}
		// The first private branch came during this request, whose objects were checked as if there were none.
		if v.limits == nil && fresh.limits != nil && len(fresh.limits.hidden) > 0 {
			return open, ErrViewChanged
		}
		v = fresh
	}
	v.newOnList = onList
	if v.nameTaken(cmd.Name) {
		return open, ErrRefNameUnavailable
	}
	live, err := s.lists.LiveBranches(ctx, v.repo.ID)
	if err != nil {
		return open, err
	}
	name := cmd.Name.Short()
	own, isPrivate := live[name]
	isPrivate = isPrivate && cmd.Name.IsBranch()
	later := context.WithoutCancel(ctx)

	if cmd.New.IsZero() {
		if !isPrivate {
			return open, nil
		}
		return refMove{private: true, settle: func(moved bool) {
			if !moved {
				return
			}
			if err := s.lists.BranchDeleted(later, v.repo.ID, name); err != nil {
				slog.Error("private branch: its ref is gone but its row stays, so its name stays taken", "repo_id", v.repo.ID, "error", err)
			}
		}}, nil
	}

	held, err := s.privateListsOf(ctx, v.repo, git, live, cmd.New)
	if err != nil {
		return open, err
	}
	if !cmd.Name.IsBranch() {
		switch {
		case len(held) > 0:
			return open, ErrTagWouldPublish
		case private:
			return open, ErrOnlyNewIsPrivate
		}
		return open, nil
	}
	if isPrivate {
		delete(held, own)
		if len(held) > 0 {
			return open, ErrOtherInviteList
		}
		open.private = true
		return open, nil
	}
	raw, err := unfiltered(git)
	if err != nil {
		return open, err
	}
	_, err = raw.Storer.Reference(cmd.Name)
	if err != nil && !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return open, err
	}
	switch exists := err == nil; {
	case len(held) > 0 && (exists || name == v.repo.DefaultBranch):
		return open, ErrWouldPublish
	case len(held) > 1:
		return open, ErrOtherInviteList
	case len(held) == 1:
		for list := range held {
			if v.limits != nil && !v.onList(&list) {
				return open, ErrWouldPublish
			}
			return s.addPrivate(ctx, v, name, list, 0, name+" is private: it holds commits of a private branch, so the same people see it.")
		}
	case !private:
		return open, nil
	case exists:
		return open, ErrOnlyNewIsPrivate
	case name == v.repo.DefaultBranch:
		return open, ErrDefaultPrivate
	case v.viewer == nil || jobgrant.Present(ctx):
		return open, ErrNoPrivateOwner
	case v.newOnList != 0:
		if v.limits != nil && !v.onList(&v.newOnList) {
			return open, ErrOtherInviteList
		}
		return s.addPrivate(ctx, v, name, v.newOnList, 0, "")
	}
	list, err := s.lists.Create(ctx, v.repo.ID, *v.viewer)
	if err != nil {
		return open, err
	}
	m, err := s.addPrivate(ctx, v, name, list.ID, list.ID, name+" is private: only you, the people you invite and the repository's admins see it.")
	if err != nil {
		if derr := s.lists.DeleteUnused(later, list.ID); derr != nil {
			slog.Warn("private branch: an empty invite list stays", "repo_id", v.repo.ID, "error", derr)
		}
	}
	return m, err
}

// newList is the list made for this branch, or 0.
func (s *RefAccessService) addPrivate(ctx context.Context, v RefView, name string, list, newList int64, notice string) (refMove, error) {
	if err := s.lists.AddBranch(ctx, v.repo.ID, name, list, v.viewer); err != nil {
		return refMove{}, err
	}
	later := context.WithoutCancel(ctx)
	return refMove{notice: notice, private: true, settle: func(moved bool) {
		if moved {
			s.record(later, v.repo, v.viewer, model.AuditActionPrivateBranchCreate, list, nil)
			return
		}
		err := s.lists.RemoveBranch(later, v.repo.ID, name)
		if err == nil && newList != 0 {
			err = s.lists.DeleteUnused(later, newList)
		}
		if err != nil {
			slog.Error("private branch: a row stays for a branch that wasn't made", "repo_id", v.repo.ID, "error", err)
		}
	}}, nil
}

// privateListsOf returns the lists of the private branches that hold a commit to reaches and the public doesn't see.
func (s *RefAccessService) privateListsOf(ctx context.Context, repo *model.Repository, git *gogit.Repository, live map[string]int64, to plumbing.Hash) (map[int64]bool, error) {
	held := map[int64]bool{}
	old, err := s.lists.HiddenPullTips(ctx, repo.ID)
	if err != nil || len(live)+len(old) == 0 {
		return held, err
	}
	raw, err := unfiltered(git)
	if err != nil {
		return nil, err
	}
	hidden := make(map[string]bool, len(live))
	var tips []plumbing.Hash
	type listed struct {
		tip  plumbing.Hash
		list int64
	}
	private := make([]listed, 0, len(live)+len(old))
	for name, list := range live {
		hidden[name] = true
		ref, err := raw.Storer.Reference(plumbing.NewBranchReferenceName(name))
		if errors.Is(err, plumbing.ErrReferenceNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		private = append(private, listed{ref.Hash(), list})
		tips = append(tips, ref.Hash())
	}
	// A deleted branch leaves its commits to the pull requests that were hidden with it.
	for _, t := range old {
		h := plumbing.NewHash(t.SHA)
		if raw.Storer.HasEncodedObject(h) == nil {
			private = append(private, listed{h, t.List})
			tips = append(tips, h)
		}
	}
	public := RefView{repo: repo, limits: &refLimits{svc: s, hidden: hidden}}
	publicRefs := refViewStorer{raw.Storer, ctx, public}
	named, err := gittransport.AddedByTip(publicRefs, []plumbing.Hash{to})
	if err != nil || len(named[to]) == 0 {
		return held, err
	}
	added, err := gittransport.AddedByTip(publicRefs, tips)
	if err != nil {
		return nil, err
	}
	// The refs say nothing of commits that a visible pull request alone still shows.
	isPublic := public.commitCheck(ctx, raw)
	for _, p := range private {
		if held[p.list] {
			continue
		}
		for h := range added[p.tip] {
			if _, ok := named[to][h]; !ok {
				continue
			}
			sees, err := isPublic(h)
			if err != nil {
				return nil, err
			}
			if !sees {
				held[p.list] = true
				break
			}
		}
	}
	return held, nil
}

// moveRef runs move, which writes or deletes a ref for v's viewer, unless that would publish private commits.
func (s *CodeService) moveRef(ctx context.Context, v RefView, repo *gogit.Repository, name plumbing.ReferenceName, to plumbing.Hash, move func() error) error {
	_, err := s.moveRefTold(ctx, v, repo, name, to, move)
	return err
}

func (s *CodeService) moveRefTold(ctx context.Context, v RefView, repo *gogit.Repository, name plumbing.ReferenceName, to plumbing.Hash, move func() error) (private bool, err error) {
	m, err := s.refAccess.beginMove(ctx, v, repo, &packp.Command{Name: name, New: to}, v.newPrivate)
	if err != nil {
		return false, err
	}
	err = move()
	m.settle(err == nil)
	return m.private, err
}

// privateNames returns every branch that was ever private and not made visible since, and whether it is there now.
func (s *RefAccessService) privateNames(ctx context.Context, repoID int64) (map[plumbing.ReferenceName]bool, error) {
	if s == nil {
		return nil, nil
	}
	names, err := s.lists.BranchesEver(ctx, repoID)
	if err != nil {
		return nil, err
	}
	out := make(map[plumbing.ReferenceName]bool, len(names))
	for name, live := range names {
		out[plumbing.NewBranchReferenceName(name)] = live
	}
	return out, nil
}

// isPrivate is for what goes out of the instance, so it answers true when it can't tell.
func (s *RefAccessService) isPrivate(ctx context.Context, repoID int64, branch string) bool {
	if s == nil {
		return false
	}
	live, err := s.lists.LiveBranches(ctx, repoID)
	if err != nil {
		slog.Error("private branches unavailable; treating the branch as private", "repo_id", repoID, "error", err)
		return true
	}
	return live[branch] != 0
}

// Transport is what a Git client of this viewer is served from. The func is nil when it may name any object.
func (v RefView) Transport(ctx context.Context, git *gogit.Repository) (storer.Storer, func(plumbing.Hash) (bool, error)) {
	if v.repo != nil && v.limits == nil {
		return git.Storer, nil
	}
	return refViewStorer{git.Storer, ctx, v}, v.commitCheck(ctx, git)
}
