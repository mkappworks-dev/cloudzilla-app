package service

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrInviteListNotFound = errors.New("invite list not found")
	ErrNotListManager     = errors.New("only the person who made this list, while they can push, and repository administrators can change it")
	// One answer for both, so an invite says no more about an account than that.
	ErrCannotInvite    = errors.New("nobody with that username can read this repository")
	ErrNothingToReveal = errors.New("only a private pull request that is merged or closed can be revealed")
	ErrHasWorkOnList   = errors.New("only a repository administrator can remove somebody who has a pull request or a branch on this list")
	ErrNotYourBranch   = errors.New("only a repository administrator can make this branch private: somebody else pushed to it too, or it is from before Cloudzilla recorded who pushes")
	ErrCommitsShared   = errors.New("only a repository administrator can make this branch private: it shares commits with a branch that somebody else pushed")
	ErrForkPullOpen    = errors.New("a pull request to another repository is open from this branch; close it first")
	ErrBranchIsPrivate = store.ErrBranchAlreadyPrivate
)

type InviteListService struct {
	refs   *RefAccessService
	repos  *RepoService
	code   *CodeService
	notifs *NotificationService
	queue  *MergeQueueService
}

func (s *InviteListService) WithMergeQueue(q *MergeQueueService) *InviteListService {
	s.queue = q
	return s
}

func (s *InviteListService) WithNotifications(n *NotificationService) *InviteListService {
	s.notifs = n
	return s
}

func NewInviteListService(refs *RefAccessService, repos *RepoService, code *CodeService) *InviteListService {
	return &InviteListService{refs: refs, repos: repos, code: code}
}

type ListedBranch struct {
	Name  string
	Pulls []int
}

type ListedPerson struct {
	Username, InvitedBy string
	Creator             bool
	// Asleep is set while the person can't read the repository. The invite works again when they can.
	Asleep bool
	// HasWork is set when removal would keep them from a pull request or a branch of their own.
	HasWork bool
}

type InviteListDetail struct {
	ID       int64
	Branches []ListedBranch
	// OpenPulls are the pull requests that making the list visible shows.
	OpenPulls []int
	// The creator comes first, unless their account is gone.
	People []ListedPerson
	// Whether the viewer manages the list, and whether they do so as an administrator of the repository.
	Manages, Admin bool
	// Archived leaves administrators the right to remove people, and nobody any other change.
	Archived bool
}

// Changes reports whether the viewer may invite people and make the branches visible.
func (d *InviteListDetail) Changes() bool { return d.Manages && !d.Archived }

func (d *InviteListDetail) Removes(p ListedPerson) bool {
	return !p.Creator && (d.Admin || d.Changes() && !p.HasWork)
}

// Awake returns the usernames that the list opens its branches to now.
func (d *InviteListDetail) Awake() []string {
	var names []string
	for _, p := range d.People {
		if !p.Asleep {
			names = append(names, p.Username)
		}
	}
	return names
}

func (s *InviteListService) Get(ctx context.Context, repo *model.Repository, viewerID, listID int64) (*InviteListDetail, error) {
	list, admin, err := s.seen(ctx, repo, viewerID, listID)
	if err != nil {
		return nil, err
	}
	return s.detail(ctx, repo, list, viewerID, admin)
}

func (s *InviteListService) List(ctx context.Context, repo *model.Repository, viewerID int64) ([]InviteListDetail, error) {
	admin := s.repos.CanManage(ctx, repo, viewerID)
	var ids []int64
	var err error
	switch {
	case admin:
		ids, err = s.refs.lists.IDsByRepo(ctx, repo.ID)
	case s.repos.CanRead(ctx, repo, &viewerID):
		ids, err = s.refs.lists.ListsOf(ctx, repo.ID, viewerID)
	}
	if err != nil {
		return nil, err
	}
	out := make([]InviteListDetail, 0, len(ids))
	for _, id := range ids {
		list, err := s.refs.lists.Get(ctx, repo.ID, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		d, err := s.detail(ctx, repo, list, viewerID, admin)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, nil
}

// seen answers alike for a list that isn't there and one that the viewer is not on.
func (s *InviteListService) seen(ctx context.Context, repo *model.Repository, viewerID, listID int64) (list *model.InviteList, admin bool, err error) {
	list, err = s.refs.lists.Get(ctx, repo.ID, listID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, ErrInviteListNotFound
	}
	if err != nil {
		return nil, false, err
	}
	if s.repos.CanManage(ctx, repo, viewerID) {
		return list, true, nil
	}
	if !s.repos.CanRead(ctx, repo, &viewerID) {
		return nil, false, ErrInviteListNotFound
	}
	on, err := s.refs.lists.ListsOf(ctx, repo.ID, viewerID)
	if err != nil {
		return nil, false, err
	}
	if !slices.Contains(on, listID) {
		return nil, false, ErrInviteListNotFound
	}
	return list, false, nil
}

func (s *InviteListService) managed(ctx context.Context, repo *model.Repository, actorID, listID int64) (list *model.InviteList, admin bool, err error) {
	list, admin, err = s.seen(ctx, repo, actorID, listID)
	if err != nil {
		return nil, false, err
	}
	if !admin && !s.createdAndWrites(ctx, repo, list, actorID) {
		return nil, false, ErrNotListManager
	}
	return list, admin, nil
}

// changed is managed for whatever an archived repository refuses.
func (s *InviteListService) changed(ctx context.Context, repo *model.Repository, actorID, listID int64) (*model.InviteList, error) {
	list, _, err := s.managed(ctx, repo, actorID, listID)
	if err != nil {
		return nil, err
	}
	return list, CheckContentWritable(repo)
}

func (s *InviteListService) createdAndWrites(ctx context.Context, repo *model.Repository, list *model.InviteList, userID int64) bool {
	return list.CreatedBy != nil && *list.CreatedBy == userID && s.repos.CanWrite(ctx, repo, userID)
}

func (s *InviteListService) detail(ctx context.Context, repo *model.Repository, list *model.InviteList, viewerID int64, admin bool) (*InviteListDetail, error) {
	d := &InviteListDetail{ID: list.ID, Archived: repo.IsArchived, Admin: admin, Manages: admin || s.createdAndWrites(ctx, repo, list, viewerID)}
	live, err := s.refs.lists.LiveBranches(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	pulls, err := s.refs.lists.OpenPullsOf(ctx, list.ID)
	if err != nil {
		return nil, err
	}
	if d.OpenPulls, err = s.refs.lists.OpenPullsOnlyOn(ctx, list.ID); err != nil {
		return nil, err
	}
	for name, id := range live {
		if id != list.ID {
			continue
		}
		b := ListedBranch{Name: name}
		for _, p := range pulls {
			if p.HeadBranch == name {
				b.Pulls = append(b.Pulls, p.Number)
			}
		}
		d.Branches = append(d.Branches, b)
	}
	slices.SortFunc(d.Branches, func(a, b ListedBranch) int { return cmp.Compare(a.Name, b.Name) })
	people, err := s.people(ctx, repo, []int64{list.ID})
	if err != nil {
		return nil, err
	}
	d.People = people[list.ID]
	return d, nil
}

func (s *InviteListService) people(ctx context.Context, repo *model.Repository, listIDs []int64) (map[int64][]ListedPerson, error) {
	members, err := s.refs.lists.Members(ctx, listIDs)
	if err != nil {
		return nil, err
	}
	reads := map[int64]bool{}
	out := map[int64][]ListedPerson{}
	for _, m := range members {
		if _, asked := reads[m.UserID]; !asked {
			reads[m.UserID] = s.repos.ReadsOrdinarily(ctx, repo, m.UserID)
		}
		out[m.ListID] = append(out[m.ListID], ListedPerson{Username: m.Username, InvitedBy: m.InvitedBy, Creator: m.Creator, Asleep: !reads[m.UserID], HasWork: m.HasWork})
	}
	return out, nil
}

// PrivateBranchInfo says which list hides a branch and how many people that list opens it to.
type PrivateBranchInfo struct {
	ListID int64
	People int
}

// OfBranches answers for the private branches that v sees.
func (s *InviteListService) OfBranches(ctx context.Context, v RefView, repo *model.Repository) (map[string]PrivateBranchInfo, error) {
	lists, err := s.refs.ListsByBranch(ctx, v)
	if err != nil || len(lists) == 0 {
		return nil, err
	}
	var ids []int64
	for _, id := range lists {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	people, err := s.people(ctx, repo, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]PrivateBranchInfo, len(lists))
	for name, id := range lists {
		d := InviteListDetail{People: people[id]}
		out[name] = PrivateBranchInfo{ListID: id, People: len(d.Awake())}
	}
	return out, nil
}

// ListsByBranch returns the list of each private branch that v sees.
func (s *RefAccessService) ListsByBranch(ctx context.Context, v RefView) (map[string]int64, error) {
	if v.repoID() == 0 {
		return nil, nil
	}
	live, err := s.lists.LiveBranches(ctx, v.repoID())
	if err != nil {
		return nil, err
	}
	for name := range live {
		if !v.SeesBranch(name) {
			delete(live, name)
		}
	}
	return live, nil
}

func (s *InviteListService) Invite(ctx context.Context, repo *model.Repository, actorID, listID int64, username string) error {
	list, err := s.changed(ctx, repo, actorID, listID)
	if err != nil {
		return err
	}
	user, err := s.repos.users.GetByUsername(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrCannotInvite
	}
	if err != nil {
		return err
	}
	if !s.repos.ReadsOrdinarily(ctx, repo, user.ID) {
		return ErrCannotInvite
	}
	if list.CreatedBy != nil && *list.CreatedBy == user.ID {
		return nil
	}
	added, err := s.refs.lists.AddMember(ctx, listID, user.ID, actorID)
	if err != nil || !added {
		return err
	}
	s.refs.record(ctx, repo, &actorID, model.AuditActionPrivateBranchInvite, listID, map[string]any{"username": user.Username})
	s.tellInvited(ctx, repo, listID, "", actorID, user.ID)
	return nil
}

// tellInvited names branch, or the first one on the list when it is empty.
func (s *InviteListService) tellInvited(ctx context.Context, repo *model.Repository, listID int64, branch string, actorID, invitedID int64) {
	if s.notifs == nil {
		return
	}
	ctx = context.WithoutCancel(ctx)
	if branch == "" {
		live, err := s.refs.lists.LiveBranches(ctx, repo.ID)
		if err != nil {
			slog.Error("invited, but not told", "repo_id", repo.ID, "list_id", listID, "user_id", invitedID, "error", err)
			return
		}
		for name, id := range live {
			if id == listID && (branch == "" || name < branch) {
				branch = name
			}
		}
		if branch == "" {
			return
		}
	}
	actor, err := s.repos.users.GetByID(ctx, actorID)
	if err != nil {
		slog.Error("invited, but not told", "repo_id", repo.ID, "list_id", listID, "user_id", invitedID, "error", err)
		return
	}
	s.notifs.NotifyBranchInvite(ctx, *repo, listID, branch, actorID, actor.Username, invitedID)
}

func (s *InviteListService) Uninvite(ctx context.Context, repo *model.Repository, actorID, listID int64, username string) error {
	_, admin, err := s.managed(ctx, repo, actorID, listID)
	if err != nil {
		return err
	}
	if repo.IsArchived && !admin {
		return ErrRepoArchived
	}
	user, err := s.repos.users.GetByUsername(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	removed, err := s.refs.lists.RemoveMember(ctx, listID, user.ID, admin)
	if err != nil {
		return err
	}
	if !removed {
		members, err := s.refs.lists.Members(ctx, []int64{listID})
		if err == nil && slices.ContainsFunc(members, func(m store.InviteListMember) bool { return m.UserID == user.ID && m.HasWork && !m.Creator }) {
			return ErrHasWorkOnList
		}
		return err
	}
	s.refs.record(ctx, repo, &actorID, model.AuditActionPrivateBranchUninvite, listID, map[string]any{"username": user.Username})
	return nil
}

// MakeVisible shows the list's branches and open pull requests to every reader, and returns the branches.
func (s *InviteListService) MakeVisible(ctx context.Context, repo *model.Repository, actorID, listID int64) ([]string, error) {
	if _, err := s.changed(ctx, repo, actorID, listID); err != nil {
		return nil, err
	}
	var names []string
	err := s.refs.whileRefsStay(repo.ID, func() (err error) {
		if names, err = s.refs.lists.MakeVisible(ctx, listID); err == nil {
			s.refs.releaseSecrets(ctx, repo)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	s.queue.Wake(repo.ID)
	s.countBranches(ctx, repo, names)
	s.refs.record(ctx, repo, &actorID, model.AuditActionPrivateBranchMakeVisible, listID, nil)
	if err := s.refs.lists.DeleteUnused(ctx, listID); err != nil {
		slog.Warn("make visible: an unused invite list stays", "repo_id", repo.ID, "error", err)
	}
	return names, nil
}

func (s *InviteListService) countBranches(ctx context.Context, repo *model.Repository, names []string) {
	git, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		slog.Error("make visible: commits aren't counted", "repo_id", repo.ID, "error", err)
		return
	}
	var commands []*packp.Command
	for _, name := range names {
		ref := plumbing.NewBranchReferenceName(name)
		if tip, err := rawBranchTip(git, ref); err == nil && !tip.IsZero() {
			commands = append(commands, &packp.Command{Name: ref, New: tip})
		}
	}
	s.refs.countCommits(repo, git, commands)
}

func (s *InviteListService) IsPrivate(ctx context.Context, repo *model.Repository, branch string) bool {
	return s.refs.isPrivate(ctx, repo.ID, branch)
}

// Reveal shows a merged or closed pull request, with its whole conversation, to every reader.
func (s *InviteListService) Reveal(ctx context.Context, repo *model.Repository, actorID int64, pr *model.PullRequest) error {
	if !pr.Private() || pr.State == model.PRStateOpen {
		return ErrNothingToReveal
	}
	var lists []int64
	for _, id := range []*int64{pr.Lists.Head, pr.Lists.Base} {
		if id == nil || slices.Contains(lists, *id) {
			continue
		}
		if _, err := s.changed(ctx, repo, actorID, *id); err != nil {
			return err
		}
		lists = append(lists, *id)
	}
	err := s.refs.whileRefsStay(repo.ID, func() error {
		err := s.refs.lists.Reveal(ctx, pr.ID, *pr.Lists)
		if errors.Is(err, store.ErrPullListsChanged) {
			return ErrViewChanged
		}
		if err == nil {
			s.refs.releaseSecrets(ctx, repo)
		}
		return err
	})
	if err != nil {
		return err
	}
	for _, id := range lists {
		s.refs.record(ctx, repo, &actorID, model.AuditActionPullReveal, id, map[string]any{"pull_number": pr.Number})
		if err := s.refs.lists.DeleteUnused(ctx, id); err != nil {
			slog.Warn("reveal: an unused invite list stays", "repo_id", repo.ID, "error", err)
		}
	}
	return nil
}

// PrivatePlan is what making a branch private would do.
type PrivatePlan struct {
	Branch string
	// Above are the branches whose pull requests build on Branch. They hold its commits, so they go with it.
	Above []string
	// Elsewhere are other visible branches that keep some of the commits readable.
	Elsewhere []string
	// The list the branches join, or 0 for a new one.
	list int64
}

func (s *InviteListService) PlanPrivate(ctx context.Context, v RefView, repo *model.Repository, actorID int64, branch string) (*PrivatePlan, error) {
	// MakePrivate asks inside its lock, and the default branch may have changed since the request read it.
	repo, err := s.repos.repos.GetByID(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	if err := CheckContentWritable(repo); err != nil {
		return nil, err
	}
	if !s.code.HasBranch(ctx, v, branch) {
		return nil, ErrRefNotFound
	}
	if branch == repo.DefaultBranch {
		return nil, ErrDefaultPrivate
	}
	live, err := s.refs.lists.LiveBranches(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	if live[branch] != 0 {
		return nil, ErrBranchIsPrivate
	}
	admin := s.repos.CanManage(ctx, repo, actorID)
	if !admin && !s.repos.CanWrite(ctx, repo, actorID) {
		return nil, ErrNotYourBranch
	}
	names, err := s.withAbove(ctx, repo, branch)
	if err != nil {
		return nil, err
	}
	if !admin {
		if err := s.refuseWriter(ctx, repo, actorID, names); err != nil {
			return nil, err
		}
	}
	for _, name := range names {
		open, err := s.repos.pulls.ListOpenFromHead(ctx, repo.ID, name)
		if err != nil {
			return nil, err
		}
		if len(open) > 0 {
			return nil, ErrForkPullOpen
		}
	}
	plan := &PrivatePlan{Branch: branch, Above: names[1:]}
	lists, elsewhere, err := s.sharers(ctx, repo, names, live)
	if err != nil {
		return nil, err
	}
	plan.Elsewhere = elsewhere
	if !admin {
		own, err := s.solelyPushed(ctx, repo, actorID, elsewhere)
		if err != nil {
			return nil, err
		}
		for _, name := range elsewhere {
			if !own[name] {
				return nil, fmt.Errorf("%w (%s)", ErrCommitsShared, name)
			}
		}
	}
	// Pushes to the branches reach these pull requests, which are from an earlier private branch of the name.
	named, err := s.refs.lists.OpenPullLists(ctx, repo.ID, names)
	if err != nil {
		return nil, err
	}
	for _, list := range named {
		if slices.Contains(lists, list) {
			continue
		}
		if _, _, err := s.seen(ctx, repo, actorID, list); errors.Is(err, ErrInviteListNotFound) {
			return nil, ErrOtherInviteList
		} else if err != nil {
			return nil, err
		}
		return nil, ErrNameHasPrivatePull
	}
	switch len(lists) {
	case 0:
	case 1:
		if _, _, err := s.seen(ctx, repo, actorID, lists[0]); errors.Is(err, ErrInviteListNotFound) {
			return nil, ErrOtherInviteList
		} else if err != nil {
			return nil, err
		}
		plan.list = lists[0]
	default:
		return nil, ErrOtherInviteList
	}
	return plan, nil
}

// sharers finds who else holds the commits of the named branches: the lists of private branches, and visible branches.
// What the default branch or the base of a pull request holds is not the branches' own.
func (s *InviteListService) sharers(ctx context.Context, repo *model.Repository, names []string, live map[string]int64) (lists []int64, visible []string, err error) {
	bases, err := s.refs.lists.BasesOf(ctx, repo.ID, names)
	if err != nil {
		return nil, nil, err
	}
	git, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		return nil, nil, err
	}
	refs, err := git.Branches()
	if err != nil {
		return nil, nil, err
	}
	tipOf := map[string]plumbing.Hash{}
	others := map[string]bool{}
	var tips []plumbing.Hash
	if err := refs.ForEach(func(r *plumbing.Reference) error {
		name := r.Name().Short()
		if name != repo.DefaultBranch && (slices.Contains(names, name) || !slices.Contains(bases, name)) {
			others[name] = true
			tipOf[name] = r.Hash()
			tips = append(tips, r.Hash())
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	rest := RefView{repo: repo, limits: &refLimits{svc: s.refs, hidden: others}}
	added, err := gittransport.AddedByTip(refViewStorer{git.Storer, ctx, rest}, tips)
	if err != nil {
		return nil, nil, err
	}
	own := map[plumbing.Hash]bool{}
	for _, name := range names {
		for h := range added[tipOf[name]] {
			own[h] = true
		}
	}
	for name, tip := range tipOf {
		if slices.Contains(names, name) {
			continue
		}
		for h := range added[tip] {
			if !own[h] {
				continue
			}
			if list := live[name]; list == 0 {
				visible = append(visible, name)
			} else if !slices.Contains(lists, list) {
				lists = append(lists, list)
			}
			break
		}
	}
	slices.Sort(visible)
	return lists, visible, nil
}

// withAbove returns the branch and then the ones that go with it.
func (s *InviteListService) withAbove(ctx context.Context, repo *model.Repository, branch string) ([]string, error) {
	above, err := s.refs.lists.BranchesAbove(ctx, repo.ID, branch, repo.DefaultBranch)
	if err != nil {
		return nil, err
	}
	names := []string{branch}
	for _, name := range above {
		if name != branch && s.code.HasBranch(ctx, FullView(repo), name) {
			names = append(names, name)
		}
	}
	return names, nil
}

// solelyPushed returns those of the branches that nobody but the user pushed. What isn't known counts as somebody else's.
func (s *InviteListService) solelyPushed(ctx context.Context, repo *model.Repository, userID int64, branches []string) (map[string]bool, error) {
	tips, err := s.refs.lists.SolePusherTips(ctx, repo.ID, userID, branches)
	if err != nil || len(tips) == 0 {
		return nil, err
	}
	git, err := s.code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		return nil, err
	}
	own := make(map[string]bool, len(tips))
	for name, tip := range tips {
		now, err := rawBranchTip(git, plumbing.NewBranchReferenceName(name))
		if err != nil {
			return nil, err
		}
		own[name] = now.String() == tip
	}
	return own, nil
}

// refuseWriter says why somebody who can't manage the repository may not hide the branches, the first of which they chose.
func (s *InviteListService) refuseWriter(ctx context.Context, repo *model.Repository, userID int64, names []string) error {
	own, err := s.solelyPushed(ctx, repo, userID, names)
	if err != nil {
		return err
	}
	for i, name := range names {
		switch {
		case own[name]:
		case i == 0:
			return ErrNotYourBranch
		default:
			return ErrOthersBuildOnIt
		}
	}
	others, err := s.refs.lists.HidesOthersPulls(ctx, repo.ID, userID, names, false)
	if err != nil {
		return err
	}
	if others {
		return ErrOthersBuildOnIt
	}
	return s.refs.refuseRuled(ctx, repo.ID, names)
}

// MayMakePrivate returns the branches to offer the user Make private for. PlanPrivate can still refuse one of them, since
// comparing commits is too slow for a list.
func (s *InviteListService) MayMakePrivate(ctx context.Context, repo *model.Repository, userID int64, branches []string) (map[string]bool, error) {
	if !s.repos.CanManage(ctx, repo, userID) {
		if !s.repos.CanWrite(ctx, repo, userID) {
			return nil, nil
		}
		own, err := s.solelyPushed(ctx, repo, userID, branches)
		if err != nil {
			return nil, err
		}
		for name, sole := range own {
			if !sole {
				continue
			}
			names, err := s.withAbove(ctx, repo, name)
			if err == nil {
				err = s.refuseWriter(ctx, repo, userID, names)
			}
			switch {
			case errors.Is(err, ErrNotYourBranch), errors.Is(err, ErrOthersBuildOnIt), errors.Is(err, ErrBranchHasRule):
				own[name] = false
			case err != nil:
				return nil, err
			}
		}
		return own, nil
	}
	all := make(map[string]bool, len(branches))
	for _, b := range branches {
		all[b] = true
	}
	return all, nil
}

// MakePrivate hides a branch and what is built on it, with their pull requests, and returns the list. The authors of
// the open pull requests are invited to a new list, or they would lose their own work.
func (s *InviteListService) MakePrivate(ctx context.Context, v RefView, repo *model.Repository, actorID int64, branch string) (int64, error) {
	var listID int64
	var invited []int64
	// Before the lock, which removing an entry's ref needs too. An entry added after this leaves by itself.
	if s.queue != nil {
		plan, err := s.PlanPrivate(ctx, v, repo, actorID, branch)
		if err != nil {
			return 0, err
		}
		if err := s.queue.Hiding(ctx, repo, actorID, append([]string{branch}, plan.Above...)); err != nil {
			return 0, err
		}
	}
	err := s.refs.whileRefsStay(repo.ID, func() error {
		plan, err := s.PlanPrivate(ctx, v, repo, actorID, branch)
		if err != nil {
			return err
		}
		names := append([]string{branch}, plan.Above...)
		live, err := s.refs.lists.LiveBranches(ctx, repo.ID)
		if err != nil {
			return err
		}
		commits, err := s.refs.heldOnlyBy(ctx, repo, names, live)
		if err != nil {
			return err
		}
		var authors []int64
		if listID, authors, err = s.refs.lists.MakePrivate(ctx, repo.ID, plan.list, actorID, names, commits); err != nil {
			return err
		}
		// A merged pull request can still show some of them.
		s.refs.releaseSecrets(ctx, repo)
		if plan.list != 0 {
			return nil
		}
		for _, id := range authors {
			if id == actorID || !s.repos.ReadsOrdinarily(ctx, repo, id) {
				continue
			}
			if _, err := s.refs.lists.AddMember(ctx, listID, id, actorID); err != nil {
				slog.Error("make private: an author wasn't invited", "repo_id", repo.ID, "list_id", listID, "user_id", id, "error", err)
				continue
			}
			invited = append(invited, id)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.refs.record(ctx, repo, &actorID, model.AuditActionPrivateBranchMakePrivate, listID, nil)
	for _, id := range invited {
		s.tellInvited(ctx, repo, listID, branch, actorID, id)
	}
	return listID, nil
}

// record leaves branch names out: people who can't see the branch read the audit log.
func (s *RefAccessService) record(ctx context.Context, repo *model.Repository, actorID *int64, action string, listID int64, meta map[string]any) {
	if s.audit == nil {
		return
	}
	var id int64
	name := "deploy key"
	if actorID != nil {
		id = *actorID
		name = strconv.FormatInt(id, 10)
		if u, err := s.repos.users.GetByID(ctx, id); err == nil {
			name = u.Username
		}
	}
	if meta == nil {
		meta = map[string]any{}
	}
	meta["invite_list_id"] = listID
	if err := s.audit.RecordAs(context.WithoutCancel(ctx), id, name, action, model.AuditTargetRepo, repo.ID, repo.OwnerName+"/"+repo.Name, meta); err != nil {
		slog.Error("private branch not audited", "action", action, "repo_id", repo.ID, "error", err)
	}
}
