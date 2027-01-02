package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const heldCacheMax = 20000

// RefAccessService answers which branches, commits and pull requests of a repository one viewer may see. It is asked
// after RepoService.CanRead and doesn't replace it.
type RefAccessService struct {
	lists *store.InviteListStore
	repos *RepoService
	code  *CodeService
	audit *AuditService
	rules *BranchProtectionService
	held  boundedCache[heldKey, bool]
	// By repository ID.
	trunks   boundedCache[int64, *trunk]
	nearTips int
	// *sync.RWMutex by repository ID.
	moves sync.Map
}

func NewRefAccessService(lists *store.InviteListStore, repos *RepoService, code *CodeService) *RefAccessService {
	s := &RefAccessService{lists: lists, repos: repos, code: code, nearTips: nearTipsMax}
	s.held.max, s.trunks.max = heldCacheMax, trunkCacheMax
	return s
}

// RefView is what one viewer may see of one repository's Git data. The zero value sees nothing.
type RefView struct {
	repo *model.Repository
	// Nil on a view that sees everything.
	limits *refLimits
	// Nil for a deploy key, a signed-out visitor and the server itself.
	viewer *int64
	// Set on what View made, whose answer can be out of date. FullView is always everything.
	asked bool
	// What a branch created with this view becomes. newOnList is 0 for a list of its own.
	newPrivate bool
	newOnList  int64
	// The commit that a branch created with this view copies, whose content the new commit carries without descending from it.
	picked plumbing.Hash
	// Who merges with this view, and whether they agreed that the merge shows private commits.
	merger    int64
	publishes PublishConsent
	// Set by Pinned.
	pins *refPins
}

// CreatingPrivate is v for creating a branch that is private from the start, on a list of its own or on list.
func (v RefView) CreatingPrivate(list int64) RefView {
	v.newPrivate, v.newOnList = true, list
	return v
}

// Merging is v for a merge by one person. Without publish, a merge that shows private commits is refused with
// ErrPublishUnconfirmed.
func (v RefView) Merging(userID int64, publish PublishConsent) RefView {
	v.merger, v.publishes = userID, publish
	return v
}

// PublishConsent says whether the merger agreed to show private commits to audience: an invite list, or everybody when
// it is 0. A merge asks it while no branch can become private or visible.
type PublishConsent func(ctx context.Context, audience int64) (bool, error)

func PublishAnswer(yes bool) PublishConsent {
	return func(context.Context, int64) (bool, error) { return yes, nil }
}

type refLimits struct {
	svc *RefAccessService
	// The lists the viewer is on.
	lists []int64
	// Live private branches that none of lists opens.
	hidden map[string]bool
	// The branches a maintainer may push to in a fork they can't read. Not nil hides everything else: every other branch,
	// the tags and the pull requests. HEAD is one of these branches.
	only map[string]bool
	// The commit of a Job's own Run, which its branch may have left behind. Zero for any other viewer.
	run plumbing.Hash
	// Leaves out queue commits, which can still hold a deleted pull request that was ahead of them.
	unqueued bool
}

// View returns an error rather than a wider view when a lookup fails.
func (s *RefAccessService) View(ctx context.Context, repo *model.Repository, viewerID *int64) (RefView, error) {
	if viewerID != nil {
		if g := jobgrant.For(ctx, *viewerID); g != nil {
			if !s.repos.CanRead(ctx, repo, viewerID) || g.RepoID != repo.ID {
				return s.limited(ctx, repo, viewerID, nil, plumbing.ZeroHash)
			}
			return s.limited(ctx, repo, viewerID, g.Lists, plumbing.NewHash(g.SHA))
		}
	}
	strict, err := s.lists.Strict(ctx, repo.ID)
	if err != nil {
		return RefView{}, err
	}
	if !strict || viewerID != nil && s.repos.CanManage(ctx, repo, *viewerID) {
		return RefView{repo: repo, viewer: viewerID, asked: true}, nil
	}
	var lists []int64
	if viewerID != nil && s.repos.CanRead(ctx, repo, viewerID) {
		if lists, err = s.lists.ListsOf(ctx, repo.ID, *viewerID); err != nil {
			return RefView{}, err
		}
	}
	return s.limited(ctx, repo, viewerID, lists, plumbing.ZeroHash)
}

// JobView is what the token that a Job's runner fetches with sees: what everybody does, and the Job's own Run.
func (s *RefAccessService) JobView(ctx context.Context, repo *model.Repository, t *JobToken) (RefView, error) {
	return s.limited(ctx, repo, nil, t.Lists, plumbing.NewHash(t.SHA))
}

func (s *RefAccessService) limited(ctx context.Context, repo *model.Repository, viewerID *int64, lists []int64, run plumbing.Hash) (RefView, error) {
	strict, err := s.lists.Strict(ctx, repo.ID)
	if err != nil {
		return RefView{}, err
	}
	if !strict {
		return RefView{repo: repo, viewer: viewerID, asked: true}, nil
	}
	branches, err := s.lists.LiveBranches(ctx, repo.ID)
	if err != nil {
		return RefView{}, err
	}
	hidden := map[string]bool{}
	for name, list := range branches {
		if !slices.Contains(lists, list) {
			hidden[name] = true
		}
	}
	return RefView{repo: repo, limits: &refLimits{svc: s, lists: lists, hidden: hidden, run: run}, viewer: viewerID, asked: true}, nil
}

// PublicView is what a reader on no Invite list sees. Anything built once and shown to everyone is built from it.
func (s *RefAccessService) PublicView(ctx context.Context, repo *model.Repository) (RefView, error) {
	return s.View(ctx, repo, nil)
}

// publicRefs answers whether nothing hides a ref, for sorting what the server found on refs by who may see it.
func (s *RefAccessService) publicRefs(ctx context.Context, repo *model.Repository) (func(plumbing.ReferenceName) bool, error) {
	everything := func(plumbing.ReferenceName) bool { return true }
	if s == nil {
		return everything, nil
	}
	v, err := s.PublicView(ctx, repo)
	if err != nil || v.limits == nil {
		return everything, err
	}
	pulls, err := s.lists.VisiblePullTips(ctx, repo.ID, nil)
	if err != nil {
		return nil, err
	}
	return func(name plumbing.ReferenceName) bool {
		if number, ok := pullOfRef(name); ok {
			return pulls.Numbers[number]
		}
		return !name.IsBranch() || v.SeesBranch(name.Short())
	}, nil
}

// FullView is for the server acting on refs it has already authorized. It must not feed a response.
func FullView(repo *model.Repository) RefView { return RefView{repo: repo} }

// FullViewOf is FullView for a caller that has only the names.
func FullViewOf(owner, name string) RefView {
	return FullView(&model.Repository{OwnerName: owner, Name: name})
}

func (v RefView) owner() string {
	if v.repo == nil {
		return ""
	}
	return v.repo.OwnerName
}

func (v RefView) repoID() int64 {
	if v.repo == nil {
		return 0
	}
	return v.repo.ID
}

func (v RefView) name() string {
	if v.repo == nil {
		return ""
	}
	return v.repo.Name
}

func (v RefView) SeesBranch(name string) bool {
	return v.repo != nil && (v.limits == nil || !v.limits.hidden[name] && (v.limits.only == nil || v.limits.only[name]))
}

// SeesBranchName is SeesBranch for text written in the past, which can name a private branch that is deleted now.
func (v RefView) SeesBranchName(ctx context.Context, name string) (bool, error) {
	if !v.SeesBranch(name) || v.limits == nil {
		return v.SeesBranch(name), nil
	}
	list, err := v.limits.svc.lists.LastListOf(ctx, v.repo.ID, name)
	return err == nil && v.onList(list), err
}

func (v RefView) seesRef(name plumbing.ReferenceName) bool {
	if name.IsBranch() {
		return v.SeesBranch(name.Short())
	}
	return v.repo != nil && (v.limits == nil || v.limits.only == nil)
}

// pullSight is SeesPull for a store query on this view's repository.
func (v RefView) pullSight() store.PullSight {
	if v.repo == nil {
		return store.PullSight{}
	}
	if v.limits == nil {
		return store.PullSight{All: true}
	}
	return store.PullSight{Lists: v.limits.lists}
}

// pullOfRef names the pull request whose readers may see a server ref.
func pullOfRef(name plumbing.ReferenceName) (int, bool) {
	rest := strings.TrimPrefix(strings.TrimPrefix(name.String(), "refs/pull/"), queueRefs)
	n, err := strconv.Atoi(strings.TrimSuffix(rest, "/head"))
	return n, err == nil && (PullHeadRef(n) == name || QueueRef(n) == name)
}

func (v RefView) SeesPull(p *model.PullRequest) bool {
	if v.repo == nil || p == nil || p.RepoID != v.repo.ID {
		return false
	}
	if v.limits == nil {
		return true
	}
	if v.limits.only != nil {
		return false
	}
	return p.Lists != nil && v.onList(p.Lists.Head) && v.onList(p.Lists.Base)
}

// SeesRun answers for the branch or the pull request that the Run is of.
func (v RefView) SeesRun(r *model.WorkflowRun) bool {
	if v.repo == nil || r == nil || r.RepoID != v.repo.ID {
		return false
	}
	return v.limits == nil || v.limits.only == nil && !slices.ContainsFunc(r.Lists, func(id int64) bool { return !slices.Contains(v.limits.lists, id) })
}

func (v RefView) onList(id *int64) bool {
	return id == nil || slices.Contains(v.limits.lists, *id)
}

// SeesCommit answers false for a SHA that isn't stored too.
func (v RefView) SeesCommit(ctx context.Context, sha plumbing.Hash) (bool, error) {
	if v.repo == nil {
		return false, nil
	}
	if v.limits == nil {
		return true, nil
	}
	repo, err := v.limits.svc.code.openRepo(ctx, v.repo.OwnerName, v.repo.Name)
	if errors.Is(err, gogit.ErrRepositoryNotExists) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return v.seesCommitIn(ctx, repo, sha)
}

func (v RefView) seesCommitIn(ctx context.Context, repo *gogit.Repository, sha plumbing.Hash) (bool, error) {
	return v.commitCheck(ctx, repo)(sha)
}

// commitCheck lists the tips once for all the commits it is asked about.
func (v RefView) commitCheck(ctx context.Context, repo *gogit.Repository) func(plumbing.Hash) (bool, error) {
	if v.repo == nil || v.limits == nil {
		return func(plumbing.Hash) (bool, error) { return v.repo != nil, nil }
	}
	raw := sync.OnceValues(func() (*gogit.Repository, error) { return unfiltered(repo) })
	branchesAndTags := sync.OnceValues(func() ([]plumbing.Hash, error) {
		repo, err := raw()
		if err != nil {
			return nil, err
		}
		return refTips(repo, func(n plumbing.ReferenceName) bool { return v.seesRef(n) })
	})
	pulls := sync.OnceValues(func() ([]plumbing.Hash, error) {
		if v.limits.only != nil {
			return nil, nil
		}
		repo, err := raw()
		if err != nil {
			return nil, err
		}
		return v.pullTips(ctx, repo)
	})
	return func(sha plumbing.Hash) (bool, error) {
		repo, err := raw()
		if err != nil {
			return false, err
		}
		commit, err := repo.CommitObject(sha)
		if errors.Is(err, plumbing.ErrObjectNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		// Nearly every commit asked for is on a branch or a tag, which needs no list of pull requests.
		for _, list := range []func() ([]plumbing.Hash, error){branchesAndTags, pulls} {
			tips, err := list()
			if err != nil {
				return false, err
			}
			if held, err := v.heldBy(ctx, repo, commit, tips); held || err != nil {
				return held, err
			}
		}
		return false, nil
	}
}

func (v RefView) pullTips(ctx context.Context, repo *gogit.Repository) ([]plumbing.Hash, error) {
	pulls, err := v.limits.svc.lists.VisiblePullTips(ctx, v.repo.ID, v.limits.lists)
	if err != nil {
		return nil, err
	}
	var tips []plumbing.Hash
	if !v.limits.run.IsZero() {
		tips = append(tips, v.limits.run)
	}
	for sha := range pulls.SHAs {
		tips = append(tips, plumbing.NewHash(sha))
	}
	for number := range pulls.Numbers {
		names := []plumbing.ReferenceName{PullHeadRef(number)}
		if !v.limits.unqueued {
			names = append(names, QueueRef(number))
		}
		for _, name := range names {
			ref, err := repo.Reference(name, true)
			if errors.Is(err, plumbing.ErrReferenceNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			tips = append(tips, ref.Hash())
		}
	}
	return tips, nil
}

type heldKey struct {
	repoID int64
	tips   [sha256.Size]byte
	sha    plumbing.Hash
}

func (v RefView) heldBy(ctx context.Context, repo *gogit.Repository, commit *object.Commit, tips []plumbing.Hash) (bool, error) {
	if slices.Contains(tips, commit.Hash) {
		return true, nil
	}
	tips = slices.Clone(tips)
	slices.SortFunc(tips, func(a, b plumbing.Hash) int { return bytes.Compare(a[:], b[:]) })
	digest := sha256.New()
	tips = slices.Compact(tips)
	for _, t := range tips {
		digest.Write(t[:])
	}
	key := heldKey{repoID: v.repo.ID, tips: [sha256.Size]byte(digest.Sum(nil)), sha: commit.Hash}
	cache := &v.limits.svc.held
	if held, ok := cache.get(key); ok {
		return held, nil
	}
	var main plumbing.Hash
	if v.SeesBranch(v.repo.DefaultBranch) {
		ref, err := repo.Reference(plumbing.NewBranchReferenceName(v.repo.DefaultBranch), true)
		if err != nil && !errors.Is(err, plumbing.ErrReferenceNotFound) {
			return false, err
		}
		if err == nil {
			main = ref.Hash()
		}
	}
	held, err := v.limits.svc.heldBy(ctx, repo, v.repo.ID, commit.Hash, main, tips)
	if err != nil {
		return false, fmt.Errorf("walk to %s: %w", commit.Hash, err)
	}
	cache.put(key, held)
	return held, nil
}

// refTips leaves out server refs, whose commits only their own pull request vouches for.
func refTips(repo *gogit.Repository, include func(plumbing.ReferenceName) bool) ([]plumbing.Hash, error) {
	refs, err := repo.References()
	if err != nil {
		return nil, err
	}
	var tips []plumbing.Hash
	err = refs.ForEach(func(r *plumbing.Reference) error {
		name := r.Name()
		if r.Type() == plumbing.HashReference && (name.IsBranch() || name.IsTag()) && include(name) {
			h := r.Hash()
			if name.IsTag() {
				h = peelTag(repo, h)
			}
			tips = append(tips, h)
		}
		return nil
	})
	return tips, err
}
