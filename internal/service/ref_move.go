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

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// None of these may name a branch, a list or a person: the pusher may be somebody who can't see the private branch.
var (
	ErrPickUnseen       = errors.New("a copy of this commit on that branch would show it to people who can't see it")
	ErrWouldPublish     = errors.New("this would publish commits of a private branch; open a pull request instead")
	ErrTagWouldPublish  = errors.New("this tag would publish commits of a private branch")
	ErrOtherInviteList  = errors.New("some of these commits belong to a private branch with another invite list")
	ErrOnlyNewIsPrivate = errors.New("the private option only works for a new branch; use Make private for an existing one")
	ErrDefaultPrivate   = errors.New("the default branch can't be private")
	ErrBranchHasRule    = errors.New("only a repository administrator can make this branch private: a branch rule covers it or a branch built on it")
	ErrOthersBuildOnIt  = errors.New("only a repository administrator can make this branch private: somebody else's branch or pull request uses it")
	// Only for somebody who sees the pull request.
	ErrNameHasPrivatePull = errors.New("an open private pull request uses this branch name; close it or choose another name")
	ErrViewChanged        = errors.New("the repository changed meanwhile; try again")
	ErrNoPrivateOwner     = errors.New("a private branch needs a person who creates it")
)

// ErrPublishUnconfirmed goes to somebody who sees the pull request, so it may say that its commits are private.
var ErrPublishUnconfirmed = errors.New("this merge shows private commits to more people; confirm it with publish_private")

func isPublishRefusal(err error) bool {
	for _, target := range []error{ErrPickUnseen, ErrWouldPublish, ErrTagWouldPublish, ErrOtherInviteList, ErrOnlyNewIsPrivate, ErrDefaultPrivate, ErrBranchHasRule, ErrOthersBuildOnIt, ErrNoPrivateOwner, ErrNameHasPrivatePull, ErrViewChanged, ErrRefNameUnavailable} {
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
	unlock  func()
}

// release lets go of the lock without settling, for a panic: whether the ref moved isn't known then, and undoing the row
// of a branch that was written would show it to everybody. It does nothing after settle.
func (m refMove) release() {
	if m.unlock != nil {
		m.unlock()
	}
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
	unlock, decided := sync.OnceFunc(lock.Unlock), false
	defer func() {
		if !decided {
			unlock()
		}
	}()
	m, err := s.decideMove(ctx, v, git, cmd, private)
	if err != nil {
		return refMove{}, err
	}
	decided = true
	return refMove{notice: m.notice, private: m.private, unlock: unlock, settle: func(moved bool) {
		defer unlock()
		m.settle(moved)
	}}, nil
}

// whileNoneTurnsPrivate runs f while no branch of the repository becomes private or visible. Others may run beside it, so a
// long copy holds up only somebody who makes a branch private, and who comes after them.
func (s *RefAccessService) whileNoneTurnsPrivate(repoID int64, f func() error) error {
	if s == nil {
		return f()
	}
	lock := s.moveLock(repoID)
	lock.RLock()
	defer lock.RUnlock()
	return f()
}

// whileRefsStay is whileNoneTurnsPrivate for f that changes who sees what, or moves a ref of a strict repository.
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
	landed := false
	err := s.whileNoneTurnsPrivate(v.repo.ID, func() error {
		strict, err := s.lists.Strict(ctx, v.repo.ID)
		if err != nil || strict {
			return err
		}
		landed = true
		return move()
	})
	if landed || err != nil {
		return err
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
		held, err := s.privateListsOf(ctx, repo, git, live, head, live[base])
		if err != nil {
			return nil, 0, err
		}
		maps.Copy(shown, held)
	}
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

func (s *RefAccessService) moveLock(repoID int64) *sync.RWMutex {
	lock, _ := s.moves.LoadOrStore(repoID, &sync.RWMutex{})
	return lock.(*sync.RWMutex)
}

func (s *RefAccessService) decideMove(ctx context.Context, v RefView, git *gogit.Repository, cmd *packp.Command, private bool) (refMove, error) {
	open := refMove{settle: func(bool) {}}
	onList, picked := v.newOnList, v.picked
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
	v.newOnList, v.picked = onList, picked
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

	// own is 0 unless the branch is private already.
	if !isPrivate {
		own = 0
	}
	held, err := s.listsMoved(ctx, v, git, live, cmd.New, own)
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
		if len(held) > 0 {
			return open, ErrOtherInviteList
		}
		open.private = true
		return open, s.refuseUnseenPick(ctx, v, git, own)
	}
	raw, err := unfiltered(git)
	if err != nil {
		return open, err
	}
	_, err = raw.Storer.Reference(cmd.Name)
	if err != nil && !errors.Is(err, plumbing.ErrReferenceNotFound) {
		return open, err
	}
	exists := err == nil
	// The name may be that of a deleted branch whose pull requests are still open. The new branch would push to them, so it
	// belongs to their people.
	want, named := v.newOnList, int64(0)
	if !exists && (private || len(held) > 0) {
		lists, err := s.lists.OpenPullLists(ctx, v.repo.ID, []string{name})
		if err != nil {
			return open, err
		}
		for _, list := range lists {
			if v.limits != nil && !v.onList(&list) {
				return open, ErrRefNameUnavailable
			}
			if want != 0 && want != list {
				return open, ErrOtherInviteList
			}
			want, named = list, list
		}
		if private {
			// The caller's copy may be from before the default branch changed.
			now, err := s.repos.repos.GetByID(ctx, v.repo.ID)
			if err != nil {
				return open, err
			}
			if name == now.DefaultBranch {
				return open, ErrDefaultPrivate
			}
		}
		// The name of a deleted branch on its own list was private before.
		if err := s.refuseNewPrivate(ctx, v, name, want == 0); err != nil {
			return open, err
		}
	}
	if !exists && (len(held) > 1 || len(held) == 1 && want != 0) {
		if held, err = s.narrowed(ctx, v, git, live, cmd.New, held, want); err != nil {
			return open, err
		}
	}
	if len(held) <= 1 {
		var audience int64
		for list := range held {
			audience = list
		}
		if err := s.refuseUnseenPick(ctx, v, git, audience); err != nil {
			return open, err
		}
	}
	switch {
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
	// Its people would see the new commits, and whoever opened the pull request chose them.
	case named != 0 && v.newOnList == 0:
		return open, ErrNameHasPrivatePull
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

// refuseNewPrivate holds a new branch to the rule for making one private, for somebody who can't manage the repository.
func (s *RefAccessService) refuseNewPrivate(ctx context.Context, v RefView, name string, newName bool) error {
	var user int64
	if v.viewer != nil {
		user = *v.viewer
	}
	if user != 0 && s.repos.CanManage(ctx, v.repo, user) {
		return nil
	}
	if newName {
		if err := s.refuseRuled(ctx, v.repo.ID, []string{name}); err != nil {
			return err
		}
	}
	others, err := s.lists.HidesOthersPulls(ctx, v.repo.ID, user, []string{name}, true)
	if err == nil && others {
		return ErrOthersBuildOnIt
	}
	return err
}

func (s *RefAccessService) refuseRuled(ctx context.Context, repoID int64, branches []string) error {
	ruled, err := s.rules.ProtectedAmong(ctx, repoID, branches)
	if err != nil {
		return err
	}
	for _, name := range branches {
		if ruled[name] {
			return ErrBranchHasRule
		}
	}
	return nil
}

// branchMoved only logs a failure: without its row the branch counts as somebody else's.
func (s *RefAccessService) branchMoved(ctx context.Context, repoID, userID int64, name string, from, to plumbing.Hash) {
	if s == nil || repoID == 0 {
		return
	}
	sha := func(h plumbing.Hash) string {
		if h.IsZero() {
			return ""
		}
		return h.String()
	}
	if err := s.lists.BranchMoved(context.WithoutCancel(ctx), repoID, userID, name, sha(from), sha(to)); err != nil {
		slog.Error("branch pusher not recorded", "repo_id", repoID, "error", err)
	}
}

// newList is the list made for this branch, or 0.
func (s *RefAccessService) addPrivate(ctx context.Context, v RefView, name string, list, newList int64, notice string) (refMove, error) {
	before, err := s.lists.AddBranch(ctx, v.repo.ID, name, list, v.viewer)
	if err != nil {
		return refMove{}, err
	}
	later := context.WithoutCancel(ctx)
	return refMove{notice: notice, private: true, settle: func(moved bool) {
		if moved {
			s.record(later, v.repo, v.viewer, model.AuditActionPrivateBranchCreate, list, nil)
			return
		}
		err := s.lists.RemoveBranch(later, v.repo.ID, name, before)
		if err == nil && newList != 0 {
			err = s.lists.DeleteUnused(later, newList)
		}
		if err != nil {
			slog.Error("private branch: a row stays for a branch that wasn't made", "repo_id", v.repo.ID, "error", err)
		}
	}}, nil
}

// narrowed returns the one list that already shows every private commit of to: a branch that took in another list's
// commits in a confirmed merge can be built on like any other. Only want will do when it isn't 0. When more than one list
// would, nothing says whose the new branch is.
func (s *RefAccessService) narrowed(ctx context.Context, v RefView, git *gogit.Repository, live map[string]int64, to plumbing.Hash, held map[int64]bool, want int64) (map[int64]bool, error) {
	candidates := slices.Sorted(maps.Keys(held))
	if want != 0 {
		candidates = []int64{want}
	}
	one := map[int64]bool{}
	for _, list := range candidates {
		rest, err := s.listsMoved(ctx, v, git, live, to, list)
		if err != nil {
			return nil, err
		}
		if len(rest) == 0 {
			one[list] = true
		}
	}
	if len(one) != 1 {
		return nil, ErrOtherInviteList
	}
	return one, nil
}

// listsMoved is privateListsOf for a ref moved with v: a picked commit's copy is as private as the commit.
func (s *RefAccessService) listsMoved(ctx context.Context, v RefView, git *gogit.Repository, live map[string]int64, to plumbing.Hash, own int64) (map[int64]bool, error) {
	held, err := s.privateListsOf(ctx, v.repo, git, live, to, own)
	if err != nil || v.picked.IsZero() {
		return held, err
	}
	picked, err := s.privateListsOf(ctx, v.repo, git, live, v.picked, own)
	if err != nil {
		return nil, err
	}
	maps.Copy(held, picked)
	return held, nil
}

// refuseUnseenPick refuses the copy of a commit on a branch for list, or for everybody when it is 0, unless those people
// see the commit itself. listsMoved can't tell: it also finds lists through the commit's ancestors and the branch the copy
// goes to, and it misses a commit that only a merged pull request still shows.
func (s *RefAccessService) refuseUnseenPick(ctx context.Context, v RefView, git *gogit.Repository, list int64) error {
	if v.picked.IsZero() {
		return nil
	}
	var lists []int64
	if list != 0 {
		lists = []int64{list}
	}
	audience, err := s.limited(ctx, v.repo, nil, lists, plumbing.ZeroHash)
	if err != nil {
		return err
	}
	seen, err := audience.seesCommitIn(ctx, git, v.picked)
	if err == nil && !seen {
		return ErrPickUnseen
	}
	return err
}

// privateListsOf returns the lists of the private branches that hold a commit to reaches, unless the public or the people
// on own see that commit too. own is 0 for nobody.
func (s *RefAccessService) privateListsOf(ctx context.Context, repo *model.Repository, git *gogit.Repository, live map[string]int64, to plumbing.Hash, own int64) (map[int64]bool, error) {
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
		// Whether the people on list see the commits, and not only the server's note of where a Stack member starts.
		shown bool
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
		private = append(private, listed{ref.Hash(), list, true})
		tips = append(tips, ref.Hash())
	}
	// A deleted branch leaves its commits to the pull requests that were hidden with it.
	for _, t := range old {
		h := plumbing.NewHash(t.SHA)
		if raw.Storer.HasEncodedObject(h) == nil {
			private = append(private, listed{h, t.List, !t.Boundary})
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
	ours := map[plumbing.Hash]bool{}
	for _, p := range private {
		if p.list == own && p.shown {
			for h := range added[p.tip] {
				ours[h] = true
			}
		}
	}
	for _, p := range private {
		if p.list == own || held[p.list] {
			continue
		}
		for h := range added[p.tip] {
			if _, ok := named[to][h]; !ok || ours[h] {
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
	defer m.release()
	err = move()
	m.settle(err == nil)
	if err == nil && to.IsZero() && name.IsBranch() {
		s.refAccess.branchMoved(ctx, v.repoID(), 0, name.Short(), plumbing.ZeroHash, to)
	}
	return m.private, err
}

// advance moves a branch that exists already.
//
// DECISION(private-branch-delete): Hold the lock for the move. A delete between its last check and its write would leave a
// private branch back on disk with no row that hides it. Remove only if a delete takes the lock of the ref itself.
func (s *CodeService) advance(v RefView, repo *gogit.Repository, name plumbing.ReferenceName, from, to plumbing.Hash) error {
	return s.refAccess.whileNoneTurnsPrivate(v.repoID(), func() error { return gitref.Move(repo.Storer, name, from, to) })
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
