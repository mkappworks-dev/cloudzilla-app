package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type PullService struct {
	pulls         *store.PullStore
	repos         *store.RepoStore
	repoSvc       *RepoService
	pullEvents    *PullEventService
	code          *CodeService
	commitStatus  *CommitStatusService
	reviewStore   *store.PullReviewStore
	labelStore    *store.LabelStore
	assigneeStore *store.AssigneeStore
	commentStore  *store.CommentStore
	contribStats  *store.ContributorStatsStore
	userStore     *store.UserStore
	mentions      *store.MentionStore
	issues        *store.IssueStore
	protections   *store.BranchProtectionStore
	reviewThreads *store.PullReviewThreadStore
	threads       threadAutoSubscriber
	runs          pullRunStarter
	notifs        autoMergeNotifier
	stacks        *StackService
	access        *RefAccessService
	contributions *ContributionService
}

type autoMergeNotifier interface {
	NotifyAutoMergeDisabled(ctx context.Context, repo model.Repository, pr model.PullRequest, actorID int64, actorName string, armerID int64)
}

func (s *PullService) WithAutoMergeNotifier(n autoMergeNotifier) *PullService {
	s.notifs = n
	return s
}

// WithStacks lets a new pull request join the Stack of the one it is based on.
func (s *PullService) WithStacks(st *StackService) *PullService {
	s.stacks = st
	return s
}

type pullRunStarter interface {
	OnPullRequest(ctx context.Context, base, head *model.Repository, pr *model.PullRequest, action string, userID int64)
}

func (s *PullService) WithRuns(r pullRunStarter) *PullService {
	s.runs = r
	return s
}

// A fork pull request passes its head repository, which makes its Runs wait for approval.
func (s *PullService) startRuns(repo *model.Repository, pr model.PullRequest, action string, userID int64) {
	if s.runs == nil {
		return
	}
	concurrency.Go("workflow_run.pull_request", func() {
		ctx, cancel := context.WithTimeout(context.Background(), afterPushTimeout)
		defer cancel()
		var head *model.Repository
		if pr.CrossRepo {
			// A head that is gone has no workflow source to trust: running it as a same-repository pull request
			// would hand a stranger's workflow the base's secrets.
			if pr.HeadRepoID == nil {
				return
			}
			var err error
			if head, err = s.repos.GetByID(ctx, *pr.HeadRepoID); err != nil {
				slog.Warn("pull runs: head repository lookup failed", "pull_id", pr.ID, "error", err)
				return
			}
		}
		s.runs.OnPullRequest(ctx, repo, head, &pr, action, userID)
	})
}

func NewPullService(pulls *store.PullStore, repos *store.RepoStore, repoSvc *RepoService) *PullService {
	return &PullService{pulls: pulls, repos: repos, repoSvc: repoSvc}
}

func (s *PullService) WithContributions(c *ContributionService) *PullService {
	s.contributions = c
	return s
}

func (s *PullService) WithRefAccess(a *RefAccessService) *PullService {
	s.access = a
	return s
}

func (s *PullService) WithPullEvents(e *PullEventService) *PullService {
	s.pullEvents = e
	return s
}

func (s *PullService) WithBranchProtections(p *store.BranchProtectionStore) *PullService {
	s.protections = p
	return s
}

func (s *PullService) reviewRequirements(ctx context.Context, repoID int64, branches []string) (map[string]store.ReviewRequirement, error) {
	if s.protections == nil {
		return nil, nil
	}
	rules, err := s.protections.ListByRepo(ctx, repoID)
	if err != nil || len(rules) == 0 {
		return nil, err
	}
	required := map[string]store.ReviewRequirement{}
	for _, br := range branches {
		if rule := store.MatchProtection(rules, br); rule != nil && rule.RequireReviewCount > 0 {
			required[br] = store.ReviewRequirement{Count: rule.RequireReviewCount, FreshOnly: rule.IgnoreStaleApprovals}
		}
	}
	return required, nil
}

func (s *PullService) WithThreadSubscriptions(t threadAutoSubscriber) *PullService {
	s.threads = t
	return s
}

func (s *PullService) WithIssueStore(issues *store.IssueStore) *PullService {
	s.issues = issues
	return s
}

// Links only issues that actorID can see, within the repos targets, their token's, cover.
func (s *PullService) syncKeywordLinks(ctx context.Context, repo *model.Repository, pr *model.PullRequest, actorID int64, targets []string) {
	if s.issues == nil {
		return
	}
	resolver := closingRefResolver{repos: s.repos, issues: s.issues, repoSvc: s.repoSvc}
	var ids []int64
	for _, issue := range resolver.resolve(ctx, ParseClosingRefs(pr.Title+"\n"+pr.Body), repo, actorID, targets) {
		ids = append(ids, issue.ID)
	}
	if err := s.issues.ReplaceKeywordLinks(ctx, pr.ID, ids); err != nil {
		slog.Error("pull: keyword links not updated", "pull_id", pr.ID, "error", err)
	}
}

func (s *PullService) WithReviewThreads(t *store.PullReviewThreadStore) *PullService {
	s.reviewThreads = t
	return s
}

type RowMarkers struct {
	HasConflicts      bool
	UnresolvedThreads int
}

// A failed check reports no conflict: the row is a hint, and the pull request page says what went wrong. Mergeability
// is memoized per tip pair, so a list pays once per push.
func (s *PullService) rowConflicts(ctx context.Context, owner, repoName, base, head string) bool {
	if s.code == nil {
		return false
	}
	m, err := s.code.Mergeability(ctx, FullViewOf(owner, repoName), base, head)
	return err == nil && m.HasConflicts
}

func (s *PullService) unresolvedCounts(ctx context.Context, pullIDs []int64) (map[int64]int, error) {
	if s.reviewThreads == nil {
		return nil, nil
	}
	counts, err := s.reviewThreads.CountUnresolvedByPullIDs(ctx, pullIDs)
	if err != nil {
		return nil, fmt.Errorf("count unresolved threads: %w", err)
	}
	return counts, nil
}

func (s *PullService) ListRowMarkers(ctx context.Context, items []store.PullListItem) (map[int64]RowMarkers, error) {
	var open []store.PullListItem
	ids := []int64{}
	for _, it := range items {
		if it.State == string(model.PRStateOpen) {
			open = append(open, it)
			ids = append(ids, it.ID)
		}
	}
	counts, err := s.unresolvedCounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]RowMarkers, len(open))
	for _, it := range open {
		owner, name, _ := strings.Cut(it.RepoFullName, "/")
		pr := model.PullRequest{Number: it.Number, HeadBranch: it.HeadBranch, CrossRepo: it.CrossRepo}
		out[it.ID] = RowMarkers{
			HasConflicts:      s.rowConflicts(ctx, owner, name, it.BaseBranch, pr.HeadRef()),
			UnresolvedThreads: counts[it.ID],
		}
	}
	return out, nil
}

func (s *PullService) WithCIDeps(code *CodeService, commitStatus *CommitStatusService, reviews *store.PullReviewStore, labels *store.LabelStore, assignees *store.AssigneeStore, comments *store.CommentStore) *PullService {
	s.code = code
	s.commitStatus = commitStatus
	s.reviewStore = reviews
	s.labelStore = labels
	s.assigneeStore = assignees
	s.commentStore = comments
	return s
}

type PullListRow struct {
	model.PullRequest
	HeadSHA      string
	CIStatus     string
	CIPassing    int
	CITotal      int
	CommentCount int
	RowMarkers
	ReviewState   string
	Reviewers     []model.PullReview
	LabelChips    []model.Label
	AssigneeChips []model.User
}

func (s *PullService) CountByState(ctx context.Context, v RefView) (store.PullStateCounts, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, v.owner(), v.name())
	if err != nil {
		return store.PullStateCounts{}, fmt.Errorf("repo not found: %w", err)
	}
	return s.pulls.CountByState(ctx, repo.ID, v.pullSight())
}

// CI status resolves a ref per row, so f's Limit is what keeps it cheap.
func (s *PullService) ListWithCIStatus(ctx context.Context, v RefView, f store.ListFilter) ([]PullListRow, int, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, v.owner(), v.name())
	if err != nil {
		return nil, 0, fmt.Errorf("repo not found: %w", err)
	}
	// Only the review filter needs the requirement of every base branch; the rows' badges need just the page's own.
	if f.Review != "" {
		branches, err := s.pulls.BaseBranches(ctx, repo.ID)
		if err != nil {
			return nil, 0, err
		}
		if f.ReviewRequired, err = s.reviewRequirements(ctx, repo.ID, branches); err != nil {
			return nil, 0, fmt.Errorf("review requirements: %w", err)
		}
	}
	pulls, total, err := s.pulls.ListFiltered(ctx, repo.ID, v.pullSight(), f)
	if err != nil {
		return nil, 0, err
	}
	pageBranches := make([]string, len(pulls))
	for i, p := range pulls {
		pageBranches[i] = p.BaseBranch
	}
	required, err := s.reviewRequirements(ctx, repo.ID, pageBranches)
	if err != nil {
		return nil, 0, fmt.Errorf("review requirements: %w", err)
	}
	rows, err := s.listRows(ctx, v, pulls, required)
	return rows, total, err
}

func (s *PullService) listRows(ctx context.Context, v RefView, pulls []model.PullRequest, required map[string]store.ReviewRequirement) ([]PullListRow, error) {
	var err error
	pullIDs := make([]int64, len(pulls))
	for i, p := range pulls {
		pullIDs[i] = p.ID
	}
	reviewStates, err := s.pulls.ReviewStates(ctx, pullIDs, required)
	if err != nil {
		return nil, fmt.Errorf("review states: %w", err)
	}

	var reviewsByPull map[int64][]model.PullReview
	if s.reviewStore != nil {
		if reviewsByPull, err = s.reviewStore.ListByPullIDs(ctx, pullIDs); err != nil {
			return nil, fmt.Errorf("list reviews: %w", err)
		}
	}
	var labelsByPull map[int64][]model.Label
	if s.labelStore != nil {
		if labelsByPull, err = s.labelStore.ListByPullIDs(ctx, pullIDs); err != nil {
			return nil, fmt.Errorf("list labels: %w", err)
		}
	}
	var assigneesByPull map[int64][]model.User
	if s.assigneeStore != nil {
		if assigneesByPull, err = s.assigneeStore.ListByPullIDs(ctx, pullIDs); err != nil {
			return nil, fmt.Errorf("list assignees: %w", err)
		}
	}
	var openIDs []int64
	for _, p := range pulls {
		if p.State == model.PRStateOpen {
			openIDs = append(openIDs, p.ID)
		}
	}
	unresolved, err := s.unresolvedCounts(ctx, openIDs)
	if err != nil {
		return nil, err
	}
	var commentsByPull map[int64]int
	if s.commentStore != nil {
		if commentsByPull, err = s.commentStore.CountByPullIDs(ctx, pullIDs); err != nil {
			return nil, fmt.Errorf("count comments: %w", err)
		}
	}

	out := make([]PullListRow, 0, len(pulls))
	for _, p := range pulls {
		row := PullListRow{
			PullRequest:   p,
			Reviewers:     reviewsByPull[p.ID],
			LabelChips:    labelsByPull[p.ID],
			AssigneeChips: assigneesByPull[p.ID],
			CommentCount:  commentsByPull[p.ID],
		}
		if p.State == model.PRStateOpen && !p.IsDraft {
			row.ReviewState = reviewStates[p.ID]
		}
		if p.State == model.PRStateOpen {
			row.UnresolvedThreads = unresolved[p.ID]
			row.HasConflicts = s.rowConflicts(ctx, v.owner(), v.name(), p.BaseBranch, p.HeadRef())
		}
		if s.code != nil {
			if commit, _, err := s.code.ResolveRef(ctx, v, p.HeadRef()); err == nil {
				row.HeadSHA = commit.Hash.String()
				if s.commitStatus != nil {
					if combined, statuses, err := s.commitStatus.GetCombined(ctx, FullView(&model.Repository{ID: p.RepoID}), row.HeadSHA); err == nil {
						row.CIStatus = string(combined)
						row.CITotal = len(statuses)
						for _, st := range statuses {
							if st.State == model.CommitStatusSuccess {
								row.CIPassing++
							}
						}
					}
				}
			}
		}
		out = append(out, row)
	}
	return out, nil
}

var (
	ErrPullForbidden = fmt.Errorf("forbidden: cannot open pull requests on this repository")
	// ErrPullOnAnotherList refuses to reopen a pull request whose branch's name other people's private branch has now.
	ErrPullOnAnotherList = store.ErrPullOnAnotherList
	ErrPullIntoMirror    = errors.New("pull mirrors are read-only")

	ErrPullHeadNotInTree     = errors.New("the head repository must be in the same fork network as the base")
	ErrPullHeadBranchMissing = errors.New("the head branch can't be read from the head repository")
	ErrPullBaseBranchMissing = errors.New("the base branch doesn't exist")
	ErrPullHeadTooLarge      = errors.New("the head branch has more new objects than this server copies at once")
	ErrPullShowsPrivate      = errors.New("the head branch has commits of a private branch of the base repository")
	ErrPullNoChanges         = errors.New("the base branch already has everything on the head branch")
)

// targets are the repos and orgs the author's token is limited to, if any.
func (s *PullService) Create(ctx context.Context, owner, repoName string, authorID int64, title, body, head, base string, isDraft bool, targets []string) (*model.PullRequest, error) {
	return s.CreateFromHead(ctx, owner, repoName, "", authorID, title, body, head, base, isDraft, targets)
}

func (s *PullService) CreateFromHead(ctx context.Context, owner, repoName, headRepo string, authorID int64, title, body, head, base string, isDraft bool, targets []string) (*model.PullRequest, error) {
	return s.create(ctx, owner, repoName, headRepo, authorID, title, body, head, base, isDraft, targets, true)
}

// Skips the ErrPullNoChanges check: the seed writes a merged feature's history before the pull request that merges it.
func (s *PullService) CreateLanded(ctx context.Context, owner, repoName string, authorID int64, title, body, head, base string) (*model.PullRequest, error) {
	return s.create(ctx, owner, repoName, "", authorID, title, body, head, base, false, nil, false)
}

func (s *PullService) create(ctx context.Context, owner, repoName, headRepo string, authorID int64, title, body, head, base string, isDraft bool, targets []string, requireChanges bool) (*model.PullRequest, error) {
	if len(title) > MaxTitleLen {
		return nil, ErrTitleTooLong
	}
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	if !s.repoSvc.CanRead(ctx, repo, &authorID) {
		return nil, ErrPullForbidden
	}
	if repo.IsMirror {
		return nil, ErrPullIntoMirror
	}
	if err := s.contributions.Check(ctx, repo, authorID, model.ContributePulls); err != nil {
		return nil, err
	}
	headSrc, err := s.resolveHeadRepo(ctx, repo, headRepo, authorID, targets)
	if err != nil {
		return nil, err
	}
	// From here on the author's own view decides what exists: a branch hidden from them answers as a missing one.
	view := FullView(repo)
	if s.access != nil {
		if view, err = s.access.View(ctx, repo, &authorID); err != nil {
			return nil, err
		}
	}
	headTip, err := s.checkBranches(ctx, view, head, base, headSrc != nil)
	if err != nil {
		return nil, err
	}
	var copied plumbing.Hash
	if headSrc != nil {
		if copied, err = s.code.CopyPullHead(ctx, headSrc, head, repo); errors.Is(err, ErrPullShowsPrivate) {
			return nil, err
		} else if limit := (*gittransport.PackLimitError)(nil); errors.As(err, &limit) {
			return nil, ErrPullHeadTooLarge
		} else if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrPullHeadBranchMissing, err)
		}
		headTip = copied
	}
	if requireChanges {
		if adds, err := s.code.HeadAddsCommits(ctx, view, base, headTip); err == nil && !adds {
			return nil, ErrPullNoChanges
		}
	}
	pr := &model.PullRequest{
		RepoID:     repo.ID,
		AuthorID:   authorID,
		Title:      title,
		Body:       body,
		State:      model.PRStateOpen,
		HeadBranch: head,
		BaseBranch: base,
		IsDraft:    isDraft,
	}
	if headSrc != nil {
		pr.HeadRepoID = &headSrc.ID
		pr.HeadRepo = headSrc.OwnerName + "/" + headSrc.Name
		pr.CrossRepo = true
	}
	if err := s.access.whileNoneTurnsPrivate(repo.ID, func() error { return s.pulls.Create(ctx, pr) }); err != nil {
		return nil, err
	}
	autoSubscribe(ctx, s.threads, authorID, repo.ID, model.ThreadKindPull, pr.Number, model.ThreadReasonAuthor)
	s.syncKeywordLinks(ctx, repo, pr, authorID, targets)
	if headSrc != nil {
		// Copied again now the row exists: a push to the fork between the first copy and the insert was not synced,
		// because the pull request was not open to follow yet.
		tip, err := s.refreshForkHead(ctx, pr, headSrc, headPush{})
		if err != nil {
			slog.Warn("pr create: refresh head failed; keeping the first copy", "pull_id", pr.ID, "error", err)
			tip = copied
			if rerr := s.code.SetPullHeadRef(ctx, FullView(repo), pr.Number, copied); rerr != nil {
				slog.Warn("pr create: set head ref failed", "pull_id", pr.ID, "error", rerr)
			}
			if uerr := s.pulls.UpdateHeadSHA(ctx, pr.ID, copied.String()); uerr != nil {
				slog.Warn("pr create: update head sha failed", "pull_id", pr.ID, "error", uerr)
			}
		}
		pr.HeadSHA = tip.String()
	} else {
		s.refreshOwnHead(ctx, repo, pr)
	}
	// Reading the repository is enough to open a pull request, but joining changes someone else's Stack.
	if s.stacks != nil && s.repoSvc.CanWrite(ctx, repo, authorID) {
		if err := s.stacks.Join(ctx, repo, authorID, pr); err != nil {
			slog.Warn("pr create: join stack failed; left unstacked", "pull_id", pr.ID, "error", err)
		}
	}
	s.startRuns(repo, *pr, "opened", authorID)
	return pr, nil
}

// checkBranches returns the tip of head, or zero for one in another repository, which CopyPullHead looks up there. A branch
// that the author can't see answers as a missing one.
func (s *PullService) checkBranches(ctx context.Context, v RefView, head, base string, crossRepo bool) (plumbing.Hash, error) {
	if s.code == nil {
		return plumbing.ZeroHash, errors.New("a pull request needs the code service")
	}
	if tip, err := s.code.BranchTip(ctx, v, base); err != nil {
		return plumbing.ZeroHash, err
	} else if tip.IsZero() {
		return plumbing.ZeroHash, ErrPullBaseBranchMissing
	}
	if crossRepo {
		if !isBranchName(head) {
			return plumbing.ZeroHash, ErrPullHeadBranchMissing
		}
		return plumbing.ZeroHash, nil
	}
	tip, err := s.code.BranchTip(ctx, v, head)
	if err == nil && tip.IsZero() {
		err = ErrPullHeadBranchMissing
	}
	return tip, err
}

// refreshOwnHead records where the head branch of pr is now. Pushes move only the pull requests that are open, so one that
// was just created or is being reopened can have missed some.
func (s *PullService) refreshOwnHead(ctx context.Context, repo *model.Repository, pr *model.PullRequest) {
	var saved plumbing.Hash
	// A push can store a newer tip between the read and the write, so the last read has to find what was written.
	for range 5 {
		tip, err := s.code.BranchTip(ctx, FullView(repo), pr.HeadBranch)
		if err == nil && (tip.IsZero() || tip == saved) {
			return
		}
		if err == nil {
			err = s.pulls.UpdateHeadSHA(ctx, pr.ID, tip.String())
		}
		if err != nil {
			slog.Warn("pull request: head not refreshed", "pull_id", pr.ID, "error", err)
			return
		}
		saved, pr.HeadSHA = tip, tip.String()
	}
}

// StackBelow is what a pull request opened by authorID from head to base would stack on, Bottom first; empty when it
// would join no Stack. headRepo is "owner/name", empty for repo itself. It asks what create asks, so it can't name a Stack that Join then declines unless
// something changes in between.
func (s *PullService) StackBelow(ctx context.Context, repo *model.Repository, authorID int64, headRepo, head, base string) ([]model.PullRequest, error) {
	if s.stacks == nil || repo.IsMirror || !s.repoSvc.WouldWrite(ctx, repo, authorID) {
		return nil, nil
	}
	chain, err := s.stacks.joinChain(ctx, repo, &model.PullRequest{
		RepoID:     repo.ID,
		State:      model.PRStateOpen,
		HeadBranch: head,
		BaseBranch: base,
		CrossRepo:  headRepo != "",
	})
	if err != nil {
		return nil, err
	}
	seen := chain[:0]
	for _, m := range chain {
		if sees, err := s.access.SeesPull(ctx, &m, &authorID); err != nil {
			return nil, err
		} else if sees {
			seen = append(seen, m)
		}
	}
	return seen, nil
}

// Returns nil when the head is the base.
func (s *PullService) resolveHeadRepo(ctx context.Context, base *model.Repository, headRepo string, authorID int64, targets []string) (*model.Repository, error) {
	if headRepo == "" {
		return nil, nil
	}
	headOwner, headName, ok := strings.Cut(headRepo, "/")
	if !ok {
		return nil, ErrPullHeadNotInTree
	}
	head, err := s.repos.GetByOwnerAndName(ctx, headOwner, headName)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrPullHeadNotInTree
		}
		return nil, fmt.Errorf("head repo: %w", err)
	}
	if head.ID == base.ID {
		return nil, nil
	}
	if !s.repoSvc.CanWrite(ctx, head, authorID) || (len(targets) > 0 && !model.TargetsCover(targets, head.OwnerName, head.Name)) {
		return nil, ErrPullForbidden
	}
	baseRoot, err := s.repos.ForkRootID(ctx, base.ID)
	if err != nil {
		return nil, err
	}
	headRoot, err := s.repos.ForkRootID(ctx, head.ID)
	if err != nil {
		return nil, err
	}
	if baseRoot != headRoot {
		return nil, ErrPullHeadNotInTree
	}
	return head, nil
}

func (s *PullService) List(ctx context.Context, v RefView) ([]model.PullRequest, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, v.owner(), v.name())
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	return s.pulls.List(ctx, repo.ID, v.pullSight())
}

func (s *PullService) ListPage(ctx context.Context, v RefView, state string, limit, offset int) ([]model.PullRequest, int, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, v.owner(), v.name())
	if err != nil {
		return nil, 0, fmt.Errorf("repo not found: %w", err)
	}
	return s.pulls.ListPage(ctx, repo.ID, v.pullSight(), state, limit, offset)
}

// Get answers sql.ErrNoRows for a pull request the viewer can't see, as for one that doesn't exist.
func (s *PullService) Get(ctx context.Context, owner, repoName string, number int, viewerID *int64) (*model.PullRequest, error) {
	pr, err := s.get(ctx, owner, repoName, number)
	if err != nil {
		return nil, err
	}
	sees, err := s.VisibleTo(ctx, pr, viewerID)
	if err != nil {
		return nil, err
	}
	if !sees {
		return nil, fmt.Errorf("pr get: %w", sql.ErrNoRows)
	}
	return pr, nil
}

// get is for the server's own work on a pull request that its caller has already shown to somebody.
func (s *PullService) get(ctx context.Context, owner, repoName string, number int) (*model.PullRequest, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	return s.pulls.GetByNumber(ctx, repo.ID, number)
}

// Unopened is the pull request that head and base would make, for asking who would see it.
func (s *PullService) Unopened(ctx context.Context, v RefView, repo *model.Repository, head, base string, crossRepo bool) (*model.PullRequest, error) {
	return s.access.unopened(ctx, v, repo, head, base, crossRepo)
}

func (s *PullService) VisibleTo(ctx context.Context, pr *model.PullRequest, viewerID *int64) (bool, error) {
	return s.access.SeesPull(ctx, pr, viewerID)
}

const autoMergeNeedsBranch = "auto-merge needs a pull request whose head is a branch"

// autoMergeFollows is false for a pull request from an older version whose head isn't a branch name. Auto-merge is for what
// writers push to a branch, so a person has to merge that one.
func autoMergeFollows(pr *model.PullRequest) bool {
	return pr.CrossRepo || isBranchName(pr.HeadBranch)
}

func autoMergeGuard(pr *model.PullRequest, strategy string) string {
	if pr.State != model.PRStateOpen {
		return "auto-merge requires an open pull request"
	}
	if pr.IsDraft {
		return "cannot enable auto-merge on a draft pull request"
	}
	if !autoMergeFollows(pr) {
		return autoMergeNeedsBranch
	}
	switch strategy {
	case "ff", "merge", "squash", "rebase":
	default:
		return "strategy must be ff, merge, squash, or rebase"
	}
	return ""
}

var ErrHeadMoved = errors.New("the pull request has new commits: reload the page and look at them first")

var ErrHeadUnseen = errors.New("send head_sha, the commit you looked at, to turn on auto-merge for a pull request from a fork")

// EnableAutoMerge needs seenHead, the head that the person looked at, for a pull request from a fork: its author can push at
// any time.
func (s *PullService) EnableAutoMerge(ctx context.Context, owner, repoName string, number int, userID int64, strategy string, publishTo *int64, seenHead string) error {
	if jobgrant.For(ctx, userID) != nil {
		return ErrTokenAutoMerge
	}
	pr, err := s.get(ctx, owner, repoName, number)
	if err != nil {
		return err
	}
	if msg := autoMergeGuard(pr, strategy); msg != "" {
		return fmt.Errorf("%s", msg)
	}
	head := ""
	if pr.CrossRepo {
		if head = s.code.RefHash(ctx, FullViewOf(owner, repoName), PullHeadRef(pr.Number)); head == "" {
			return ErrPullHeadGone
		}
		if seenHead == "" {
			return ErrHeadUnseen
		}
		if seenHead != head {
			return ErrHeadMoved
		}
	}
	return s.pulls.SetAutoMerge(ctx, pr.ID, true, strategy, &userID, publishTo, head)
}

// AutoMergeConsent reads the stored answer when the merge asks, since it may have been taken back by then.
func (s *PullService) AutoMergeConsent(pullID int64) PublishConsent {
	return func(ctx context.Context, audience int64) (bool, error) {
		to, err := s.pulls.AutoMergePublishTo(ctx, pullID)
		return to != nil && *to == audience, err
	}
}

// userID 0 is the system tidying up an auto-merge whose arming user lost access, which records no timeline event.
func (s *PullService) DisableAutoMerge(ctx context.Context, owner, repoName string, number int, userID int64, username string) error {
	pr, err := s.get(ctx, owner, repoName, number)
	if err != nil {
		return err
	}
	if pr.State == model.PRStateMerged {
		return fmt.Errorf("cannot change auto-merge on a merged pull request")
	}
	if err := s.pulls.SetAutoMerge(ctx, pr.ID, false, "", nil, nil, ""); err != nil {
		return err
	}
	if pr.AutoMergeEnabled && userID != 0 {
		s.pullEvents.RecordBestEffort(ctx, pr, userID, username, model.PullEventAutoMergeDisabled, model.AutoMergeOffUser)
	}
	return nil
}

// An auto-merge left armed with a method the settings no longer allow would fire and be refused.
func (s *PullService) DisarmDisallowedAutoMerge(ctx context.Context, repoID int64, settings model.PullSettings, actorID int64, actorName string) error {
	open, err := s.pulls.ListOpen(ctx, repoID)
	if err != nil {
		return err
	}
	var repo *model.Repository
	for _, listed := range open {
		if !listed.AutoMergeEnabled || settings.AllowsStrategy(listed.AutoMergeStrategy) {
			continue
		}
		// ListOpen leaves out who armed it.
		pr, err := s.pulls.GetByID(ctx, listed.ID)
		if err != nil {
			return err
		}
		if repo == nil {
			if repo, err = s.repos.GetByID(ctx, repoID); err != nil {
				return err
			}
		}
		off, err := s.disarm(ctx, pr, actorID, actorName)
		if err != nil {
			return err
		}
		if off && pr.AutoMergeBy != nil && *pr.AutoMergeBy != actorID {
			s.notifyDisarmed(ctx, *repo, pr, actorID, actorName)
		}
	}
	return nil
}

// disarm turns off an auto-merge whose method can't merge any more. off is false when something else did it first.
func (s *PullService) disarm(ctx context.Context, pr *model.PullRequest, actorID int64, actorName string) (off bool, err error) {
	if off, err = s.pulls.DisarmStrategy(ctx, pr.ID, pr.AutoMergeStrategy); err != nil || !off {
		return false, err
	}
	s.pullEvents.RecordBestEffort(ctx, pr, actorID, actorName, model.PullEventAutoMergeDisabled, model.AutoMergeOffMethodDisallowed)
	return true, nil
}

// disarmOutrun turns auto-merge off when the fork's head isn't the commit that it is on for. actorID is who pushed, or 0.
func (s *PullService) disarmOutrun(ctx context.Context, repo *model.Repository, pullID, actorID int64) {
	armer, off, err := s.pulls.DisarmOutrun(ctx, pullID)
	if err != nil {
		slog.Error("auto-merge: turning it off after a push failed; it won't merge the new commits", "pull_id", pullID, "error", err)
	}
	if !off {
		return
	}
	pr, err := s.pulls.GetByID(ctx, pullID)
	if err != nil {
		slog.Error("auto-merge: a pull request whose auto-merge turned off wasn't told", "pull_id", pullID, "error", err)
		return
	}
	actor := CloseActor{UserID: pr.AuthorID, Username: pr.AuthorName}
	if actorID != 0 {
		if u, err := s.repoSvc.users.GetByID(ctx, actorID); err == nil {
			actor = CloseActor{UserID: u.ID, Username: u.Username}
		}
	}
	s.pullEvents.RecordBestEffort(ctx, pr, actor.UserID, actor.Username, model.PullEventAutoMergeDisabled, model.AutoMergeOffNewCommits)
	pr.AutoMergeBy = armer
	s.notifyDisarmed(ctx, *repo, pr, actor.UserID, actor.Username)
}

func (s *PullService) notifyDisarmed(ctx context.Context, repo model.Repository, pr *model.PullRequest, actorID int64, actorName string) {
	if s.notifs != nil && pr.AutoMergeBy != nil {
		s.notifs.NotifyAutoMergeDisabled(context.WithoutCancel(ctx), repo, *pr, actorID, actorName, *pr.AutoMergeBy)
	}
}

// ListOpen is for the server's own work: it returns every open pull request.
func (s *PullService) ListOpen(ctx context.Context, owner, repoName string) ([]model.PullRequest, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	return s.pulls.ListOpen(ctx, repo.ID)
}

func (s *PullService) GetByID(ctx context.Context, id int64) (*model.PullRequest, error) {
	return s.pulls.GetByID(ctx, id)
}

func (s *PullService) SetDraft(ctx context.Context, owner, repoName string, number int, isDraft bool) error {
	pr, err := s.get(ctx, owner, repoName, number)
	if err != nil {
		return err
	}
	if pr.State == model.PRStateMerged || pr.State == model.PRStateClosed {
		return fmt.Errorf("cannot change draft state of a closed or merged pull request")
	}
	return s.pulls.SetDraft(ctx, pr.ID, isDraft)
}

func (s *PullService) SetState(ctx context.Context, owner, repoName string, number int, state model.PRState, actorID int64) (*model.PullRequest, error) {
	pr, err := s.get(ctx, owner, repoName, number)
	if err != nil {
		return nil, err
	}
	if pr.State == model.PRStateMerged {
		return nil, fmt.Errorf("merged PRs cannot be updated")
	}
	reopened := pr.State == model.PRStateClosed && state == model.PRStateOpen
	if reopened && pr.CrossRepo {
		// Pushes to a closed pull request's head are not followed, so its copy of the head may be stale.
		if err := s.refreshClosedForkHead(ctx, pr); err != nil {
			return nil, err
		}
	}
	if err := s.access.whileNoneTurnsPrivate(pr.RepoID, func() error { return s.pulls.UpdateState(ctx, pr.ID, state) }); err != nil {
		return nil, err
	}
	if reopened {
		if repo, err := s.repos.GetByID(ctx, pr.RepoID); err == nil {
			if !pr.CrossRepo && s.code != nil {
				s.refreshOwnHead(ctx, repo, pr)
			}
			s.startRuns(repo, *pr, "reopened", actorID)
		}
	}
	// Re-fetch so merged_at/closed_at and updated_at reflect DB values
	return s.get(ctx, owner, repoName, number)
}

// title must be pre-trimmed.
func (s *PullService) UpdateTitle(ctx context.Context, owner, repoName string, number int, title string, actorID int64, targets []string) (*model.PullRequest, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, number)
	if err != nil {
		return nil, err
	}
	if pr.State == model.PRStateMerged {
		return nil, fmt.Errorf("merged PRs cannot be updated")
	}
	if title == "" {
		return nil, fmt.Errorf("title cannot be empty")
	}
	if len(title) > MaxTitleLen {
		return nil, ErrTitleTooLong
	}
	if err := s.pulls.UpdateTitle(ctx, pr.ID, title); err != nil {
		return nil, err
	}
	pr.Title = title
	s.syncKeywordLinks(ctx, repo, pr, actorID, targets)
	return s.pulls.GetByNumber(ctx, repo.ID, number)
}

func (s *PullService) UpdateBody(ctx context.Context, owner, repoName string, number int, body string, actorID int64, targets []string) (*model.PullRequest, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, number)
	if err != nil {
		return nil, err
	}
	if pr.State == model.PRStateMerged {
		return nil, fmt.Errorf("merged PRs cannot be updated")
	}
	if err := s.pulls.UpdateBody(ctx, pr.ID, body); err != nil {
		return nil, err
	}
	pr.Body = body
	s.syncKeywordLinks(ctx, repo, pr, actorID, targets)
	return s.pulls.GetByNumber(ctx, repo.ID, number)
}

func (s *PullService) CountCreatedSince(ctx context.Context, v RefView, since time.Time) (int, error) {
	return s.pulls.CountCreatedSince(ctx, v.repoID(), v.pullSight(), since)
}

func (s *PullService) CountMergedSince(ctx context.Context, v RefView, since time.Time) (int, error) {
	return s.pulls.CountMergedSince(ctx, v.repoID(), v.pullSight(), since)
}

func (s *PullService) WeeklyCreated(ctx context.Context, v RefView, weeks int) ([]int, error) {
	return s.pulls.WeeklyCreated(ctx, v.repoID(), v.pullSight(), weeks)
}

func (s *PullService) CountOpen(ctx context.Context, v RefView) (int, error) {
	return s.pulls.CountOpen(ctx, v.repoID(), v.pullSight())
}

func (s *PullService) CountOpenByRepoIDs(ctx context.Context, repoIDs []int64, viewerID *int64) (map[int64]int, error) {
	return s.pulls.CountOpenByRepoIDs(ctx, repoIDs, viewerID)
}

func (s *PullService) CountOpenAuthoredBy(ctx context.Context, userID int64) (int, error) {
	return s.pulls.CountOpenAuthoredBy(ctx, userID)
}

func (s *PullService) CountOpenAssignedTo(ctx context.Context, userID int64) (int, error) {
	return s.pulls.CountOpenAssignedTo(ctx, userID)
}

// Must exclude merged/closed PRs, so it reads the state-filtered folded count rather than counting raw pending-review
// rows.
func (s *PullService) CountAwaitingReview(ctx context.Context, userID int64) (int, error) {
	counts, err := s.pulls.CountsForUser(ctx, userID)
	if err != nil {
		return 0, err
	}
	return counts["review_requested:open"], nil
}

func (s *PullService) WithReviewerDeps(contribStats *store.ContributorStatsStore, userStore *store.UserStore) *PullService {
	s.contribStats = contribStats
	s.userStore = userStore
	return s
}

func (s *PullService) WithMentionStore(m *store.MentionStore) *PullService {
	s.mentions = m
	return s
}

func (s *PullService) ListForUser(ctx context.Context, userID int64, mode, state string) ([]store.PullListItem, error) {
	if state != "closed" {
		state = "open"
	}
	switch mode {
	case "review_requested":
		ids, err := s.reviewStore.ListPullIDsAwaitingReviewer(ctx, userID)
		if err != nil {
			return nil, err
		}
		return s.pulls.ListByIDs(ctx, userID, ids, state)
	case "mentioned":
		ids, err := s.mentions.ListPullIDsMentioning(ctx, userID)
		if err != nil {
			return nil, err
		}
		return s.pulls.ListByIDs(ctx, userID, ids, state)
	case "assigned":
		return s.pulls.ListForUser(ctx, userID, "assigned", state)
	default:
		return s.pulls.ListForUser(ctx, userID, "created", state)
	}
}

func (s *PullService) ListInvolving(ctx context.Context, userID int64, f store.ListFilter) ([]store.PullListItem, int, error) {
	return s.pulls.ListInvolving(ctx, userID, f)
}

// No branch's required-review rule is applied, so "required" never appears: a cross-repository list has no one
// repository's rules to apply.
func (s *PullService) ReviewStatesByIDs(ctx context.Context, pullIDs []int64) (map[int64]string, error) {
	return s.pulls.ReviewStates(ctx, pullIDs, nil)
}

// Keyed "mode:state", e.g. "created:open".
func (s *PullService) CountsForUser(ctx context.Context, userID int64) (map[string]int, error) {
	return s.pulls.CountsForUser(ctx, userID)
}

func (s *PullService) SuggestReviewers(ctx context.Context, v RefView, base, head string, limit int) ([]model.User, error) {
	owner, repoName := v.owner(), v.name()
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, err
	}

	if owners := s.codeOwnersFor(ctx, v, repo, base, head); len(owners) > 0 && s.userStore != nil {
		users, usersErr := s.namedUsers(ctx, owners)
		if usersErr != nil {
			slog.Warn("suggest reviewers: resolve CODEOWNERS usernames failed", "owner", owner, "repo", repoName, "error", usersErr)
		}
		if usersErr == nil && len(users) > 0 {
			if limit > 0 && len(users) > limit {
				users = users[:limit]
			}
			return users, nil
		}
	}

	if s.contribStats == nil || s.userStore == nil {
		return nil, nil
	}
	rows, err := s.contribStats.ListForRepo(ctx, repo.ID)
	if err != nil {
		return nil, fmt.Errorf("contributor stats lookup: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	counts := map[int64]int{}
	for _, r := range rows {
		counts[r.UserID] += r.Commits
	}
	type pair struct {
		id int64
		n  int
	}
	pairs := make([]pair, 0, len(counts))
	for id, n := range counts {
		pairs = append(pairs, pair{id, n})
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].n > pairs[j].n })
	if limit > 0 && len(pairs) > limit {
		pairs = pairs[:limit]
	}
	ids := make([]int64, len(pairs))
	for i, p := range pairs {
		ids[i] = p.id
	}
	return s.userStore.GetManyByIDs(ctx, ids)
}

// In the order of names, each user once.
func (s *PullService) namedUsers(ctx context.Context, names []string) ([]model.User, error) {
	byName, err := s.userStore.GetManyByNamedUsers(ctx, names)
	if err != nil {
		return nil, err
	}
	var users []model.User
	seen := map[int64]bool{}
	for _, name := range names {
		if u, ok := byName[name]; ok && !seen[u.ID] {
			seen[u.ID] = true
			users = append(users, u)
		}
	}
	return users, nil
}

func (s *PullService) codeOwnersFor(ctx context.Context, v RefView, repo *model.Repository, base, head string) []string {
	if s.code == nil {
		return nil
	}
	rules, _ := s.code.GetCodeOwners(ctx, v, repo.DefaultBranch)
	if len(rules) == 0 {
		return nil
	}
	files, err := s.code.PullFiles(ctx, v, base, head)
	if err != nil {
		slog.Warn("suggest reviewers: pull diff lookup failed", "owner", repo.OwnerName, "repo", repo.Name, "error", err)
		return nil
	}
	changed := make([]string, 0, len(files))
	for _, f := range files {
		changed = append(changed, f.NewPath)
	}
	return s.code.MatchCodeOwners(ctx, rules, changed)
}

func (s *PullService) CodeOwnerTeamSlugs(ctx context.Context, v RefView, base, head string) ([]string, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, v.owner(), v.name())
	if err != nil {
		return nil, err
	}
	return TeamSlugsOf(repo, s.codeOwnersFor(ctx, v, repo, base, head)), nil
}

func TeamSlugsOf(repo *model.Repository, owners []string) []string {
	if repo.OrgID == 0 {
		return nil
	}
	var slugs []string
	for _, o := range owners {
		if org, slug, ok := strings.Cut(o, "/"); ok && strings.EqualFold(org, repo.OwnerName) && !slices.Contains(slugs, slug) {
			slugs = append(slugs, slug)
		}
	}
	return slugs
}

// A private fork must not be named to the base's readers. A head that no longer exists keeps its label.
func (s *PullService) HideUnreadableHead(ctx context.Context, pr *model.PullRequest, viewerID *int64) {
	if !pr.CrossRepo || pr.HeadRepoID == nil {
		return
	}
	head, err := s.repos.GetByID(ctx, *pr.HeadRepoID)
	if err == nil && s.repoSvc.CanRead(ctx, head, viewerID) {
		return
	}
	pr.HeadRepo = ""
	pr.HeadRepoHidden = true
}

const maxHeadRepoChoices = 200

func (s *PullService) HeadRepoChoices(ctx context.Context, base *model.Repository, userID int64) ([]model.Repository, error) {
	root, err := s.repos.ForkRootID(ctx, base.ID)
	if err != nil {
		return nil, err
	}
	tree, err := s.repos.ForkTree(ctx, root, maxHeadRepoChoices)
	if err != nil {
		return nil, err
	}
	var out []model.Repository
	for i := range tree {
		if tree[i].ID == base.ID {
			continue
		}
		if s.repoSvc.CanWrite(ctx, &tree[i], userID) {
			out = append(out, tree[i])
		}
	}
	return out, nil
}

var ErrPullHeadGone = errors.New("the head repository or branch no longer exists")

func (s *PullService) refreshForkHead(ctx context.Context, pr *model.PullRequest, head *model.Repository, push headPush) (plumbing.Hash, error) {
	base, err := s.repos.GetByID(ctx, pr.RepoID)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	tip, err := s.code.CopyPullHead(ctx, head, pr.HeadBranch, base)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if err := s.code.SetPullHeadRef(ctx, FullView(base), pr.Number, tip); err != nil {
		return plumbing.ZeroHash, err
	}
	if err := s.repoSvc.followHead(ctx, base, pr.ID, tip, push); err != nil {
		return plumbing.ZeroHash, err
	}
	return tip, nil
}

// FollowForkHead copies what userID just committed on the server to the head branch of pr in fork, before the next request
// reads it. The work after the push does it too, later.
func (s *PullService) FollowForkHead(ctx context.Context, pr *model.PullRequest, fork *model.Repository, userID int64, upd RefUpdate) error {
	_, err := s.refreshForkHead(ctx, pr, fork, headPush{by: userID, from: upd.Old, to: upd.New})
	return err
}

func (s *PullService) refreshClosedForkHead(ctx context.Context, pr *model.PullRequest) error {
	if pr.HeadRepoID == nil || s.code == nil {
		return ErrPullHeadGone
	}
	head, err := s.repos.GetByID(ctx, *pr.HeadRepoID)
	if err != nil {
		return ErrPullHeadGone
	}
	if banned, err := s.contributions.Banned(ctx, pr.RepoID, pr.AuthorID); err != nil {
		return err
	} else if banned {
		return nil
	}
	if s.contributions != nil {
		base, err := s.repos.GetByID(ctx, pr.RepoID)
		if err != nil {
			return err
		}
		if s.repoSvc.bannedMayPush(ctx, base, head) {
			return nil
		}
	}
	if _, err := s.refreshForkHead(ctx, pr, head, headPush{}); err != nil {
		return fmt.Errorf("%w: %v", ErrPullHeadGone, err)
	}
	return nil
}
