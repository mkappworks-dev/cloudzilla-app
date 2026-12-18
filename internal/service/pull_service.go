package service

import (
	"cmp"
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
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// PullService manages pull request creation, state transitions, and merge operations.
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
}

type autoMergeNotifier interface {
	NotifyAutoMergeDisabled(ctx context.Context, repo model.Repository, pr model.PullRequest, actorID int64, actorName string, armerID int64)
}

func (s *PullService) WithAutoMergeNotifier(n autoMergeNotifier) *PullService {
	s.notifs = n
	return s
}

// pullRunStarter creates workflow Runs for a pull request event.
type pullRunStarter interface {
	OnPullRequest(ctx context.Context, base, head *model.Repository, pr *model.PullRequest, action string, userID int64)
}

func (s *PullService) WithRuns(r pullRunStarter) *PullService {
	s.runs = r
	return s
}

// startRuns creates the pull request's workflow Runs in the background. A fork pull request passes its head
// repository, which makes its Runs wait for approval.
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

// NewPullService creates a PullService backed by the given stores.
func NewPullService(pulls *store.PullStore, repos *store.RepoStore, repoSvc *RepoService) *PullService {
	return &PullService{pulls: pulls, repos: repos, repoSvc: repoSvc}
}

// WithPullEvents lets auto-merge changes append to the pull request timeline; without it they leave no entry.
func (s *PullService) WithPullEvents(e *PullEventService) *PullService {
	s.pullEvents = e
	return s
}

// WithBranchProtections lets the list read how many approvals each base branch requires.
func (s *PullService) WithBranchProtections(p *store.BranchProtectionStore) *PullService {
	s.protections = p
	return s
}

// reviewRequirements maps each of branches to what its protection rule demands of reviews; branches without a rule or
// with no approvals required are absent.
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

// WithThreadSubscriptions makes participation subscribe the user to the thread.
func (s *PullService) WithThreadSubscriptions(t threadAutoSubscriber) *PullService {
	s.threads = t
	return s
}

// WithIssueStore lets the service keep links to the issues a PR's closing
// keywords name; without it they aren't kept.
func (s *PullService) WithIssueStore(issues *store.IssueStore) *PullService {
	s.issues = issues
	return s
}

// syncKeywordLinks makes pr's keyword links the issues its title and body close
// that actorID can see, within the repos targets, their token's, cover.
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

// WithReviewThreads lets list rows count each pull request's unresolved threads.
func (s *PullService) WithReviewThreads(t *store.PullReviewThreadStore) *PullService {
	s.reviewThreads = t
	return s
}

// RowMarkers are what a list row says about an open pull request beyond its reviews and checks.
type RowMarkers struct {
	HasConflicts      bool
	UnresolvedThreads int
}

// rowConflicts reports a conflict between head and base. A failed check reports none: the row is a hint, and the pull
// request page says what went wrong. Mergeability is memoized per tip pair, so a list pays once per push.
func (s *PullService) rowConflicts(ctx context.Context, owner, repoName, base, head string) bool {
	if s.code == nil {
		return false
	}
	m, err := s.code.Mergeability(ctx, owner, repoName, base, head)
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

// ListRowMarkers fills RowMarkers for the open pull requests among items, which may span repositories.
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
	// ReviewState is "changes_requested", "approved", "required" or "none"; empty unless the PR is open and not a draft.
	ReviewState   string
	Reviewers     []model.PullReview
	LabelChips    []model.Label
	AssigneeChips []model.User
}

// CountByState returns the per-tab pull request totals, ignoring any filter.
func (s *PullService) CountByState(ctx context.Context, owner, repoName string) (store.PullStateCounts, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return store.PullStateCounts{}, fmt.Errorf("repo not found: %w", err)
	}
	return s.pulls.CountByState(ctx, repo.ID)
}

// ListWithCIStatus returns one page of the repo's pull requests that f matches and the total across all pages. CI
// status resolves a ref per row, so f's Limit is what keeps it cheap.
func (s *PullService) ListWithCIStatus(ctx context.Context, owner, repoName string, f store.ListFilter) ([]PullListRow, int, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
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
	pulls, total, err := s.pulls.ListFiltered(ctx, repo.ID, f)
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
	rows, err := s.listRows(ctx, owner, repoName, pulls, required)
	return rows, total, err
}

func (s *PullService) listRows(ctx context.Context, owner, repoName string, pulls []model.PullRequest, required map[string]store.ReviewRequirement) ([]PullListRow, error) {
	var err error
	pullIDs := make([]int64, len(pulls))
	for i, p := range pulls {
		pullIDs[i] = p.ID
	}
	reviewStates, err := s.pulls.ReviewStates(ctx, pullIDs, required)
	if err != nil {
		return nil, fmt.Errorf("review states: %w", err)
	}

	// Batch the per-PR sidebar lookups so the list page issues a constant
	// number of queries rather than one set per row.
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
			row.HasConflicts = s.rowConflicts(ctx, owner, repoName, p.BaseBranch, p.HeadRef())
		}
		if s.code != nil {
			if commit, _, err := s.code.ResolveRef(ctx, owner, repoName, p.HeadRef()); err == nil {
				row.HeadSHA = commit.Hash.String()
				if s.commitStatus != nil {
					if combined, statuses, err := s.commitStatus.GetCombined(ctx, owner, repoName, row.HeadSHA); err == nil {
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

// ErrPullForbidden is returned when an author lacks read access to the target repo.
var (
	ErrPullForbidden  = fmt.Errorf("forbidden: cannot open pull requests on this repository")
	ErrPullIntoMirror = errors.New("pull mirrors are read-only")

	// ErrPullHeadNotInTree refuses a head repository that is not the base or one of its forks, directly or through a
	// shared source.
	ErrPullHeadNotInTree = errors.New("the head repository must be in the same fork network as the base")
	// ErrPullHeadBranchMissing is returned when the head branch can't be read from the head repository.
	ErrPullHeadBranchMissing = errors.New("the head branch can't be read from the head repository")
	// ErrPullNoChanges refuses a pull request whose head has no commit the base lacks.
	ErrPullNoChanges = errors.New("the base branch already has everything on the head branch")
)

// targets are the repos and orgs the author's token is limited to, if any.
func (s *PullService) Create(ctx context.Context, owner, repoName string, authorID int64, title, body, head, base string, isDraft bool, targets []string) (*model.PullRequest, error) {
	return s.CreateFromHead(ctx, owner, repoName, "", authorID, title, body, head, base, isDraft, targets)
}

// CreateFromHead opens a pull request whose head branch is in headRepo ("owner/name"), a repository in the base's
// fork tree. An empty headRepo, or the base itself, is a same-repository pull request.
func (s *PullService) CreateFromHead(ctx context.Context, owner, repoName, headRepo string, authorID int64, title, body, head, base string, isDraft bool, targets []string) (*model.PullRequest, error) {
	return s.create(ctx, owner, repoName, headRepo, authorID, title, body, head, base, isDraft, targets, true)
}

// CreateLanded opens a same-repository pull request whose head may already be in base, as the seed's merged features
// are: their history is written before the pull request that merges them, so ErrPullNoChanges would refuse them.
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
	headSrc, err := s.resolveHeadRepo(ctx, repo, headRepo, authorID, targets)
	if err != nil {
		return nil, err
	}
	var copied plumbing.Hash
	if headSrc != nil {
		if s.code == nil {
			return nil, errors.New("pull from a fork needs the code service")
		}
		if copied, err = s.code.CopyPullHead(ctx, headSrc.OwnerName, headSrc.Name, head, owner, repoName); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrPullHeadBranchMissing, err)
		}
	}
	if requireChanges && s.code != nil {
		headTip := copied
		if headSrc == nil {
			if c, _, err := s.code.ResolveRef(ctx, owner, repoName, head); err == nil {
				headTip = c.Hash
			}
		}
		if !headTip.IsZero() {
			if adds, err := s.code.HeadAddsCommits(ctx, owner, repoName, base, headTip); err == nil && !adds {
				return nil, ErrPullNoChanges
			}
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
	if err := s.pulls.Create(ctx, pr); err != nil {
		return nil, err
	}
	autoSubscribe(ctx, s.threads, authorID, repo.ID, model.ThreadKindPull, pr.Number, model.ThreadReasonAuthor)
	s.syncKeywordLinks(ctx, repo, pr, authorID, targets)
	if headSrc != nil {
		// Copied again now the row exists: a push to the fork between the first copy and the insert was not synced,
		// because the pull request was not open to follow yet.
		tip, err := s.refreshForkHead(ctx, pr, headSrc)
		if err != nil {
			slog.Warn("pr create: refresh head failed; keeping the first copy", "pull_id", pr.ID, "error", err)
			tip = copied
			if rerr := s.code.SetPullHeadRef(ctx, owner, repoName, pr.Number, copied); rerr != nil {
				slog.Warn("pr create: set head ref failed", "pull_id", pr.ID, "error", rerr)
			}
			if uerr := s.pulls.UpdateHeadSHA(ctx, pr.ID, copied.String()); uerr != nil {
				slog.Warn("pr create: update head sha failed", "pull_id", pr.ID, "error", uerr)
			}
		}
		pr.HeadSHA = tip.String()
	} else if s.code != nil {
		if headCommit, _, resolveErr := s.code.ResolveRef(ctx, owner, repoName, head); resolveErr == nil && headCommit != nil {
			if shaErr := s.pulls.UpdateHeadSHA(ctx, pr.ID, headCommit.Hash.String()); shaErr == nil {
				pr.HeadSHA = headCommit.Hash.String()
			} else {
				slog.Warn("pr create: update head sha failed", "pull_id", pr.ID, "error", shaErr)
			}
		} else if resolveErr != nil {
			slog.Warn("pr create: resolve head ref failed", "pull_id", pr.ID, "head", head, "error", resolveErr)
		}
	}
	s.startRuns(repo, *pr, "opened", authorID)
	return pr, nil
}

// resolveHeadRepo returns the head repository of a cross-repository pull request, or nil when the head is the base.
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

func (s *PullService) List(ctx context.Context, owner, repoName string) ([]model.PullRequest, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	return s.pulls.List(ctx, repo.ID)
}

// ListPage returns one page of the repo's pull requests, newest first, and the total across all pages. state is "open",
// "closed", "merged" or empty for every state.
func (s *PullService) ListPage(ctx context.Context, owner, repoName, state string, limit, offset int) ([]model.PullRequest, int, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, 0, fmt.Errorf("repo not found: %w", err)
	}
	return s.pulls.ListPage(ctx, repo.ID, state, limit, offset)
}

func (s *PullService) Get(ctx context.Context, owner, repoName string, number int) (*model.PullRequest, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	return s.pulls.GetByNumber(ctx, repo.ID, number)
}

// autoMergeGuard validates that auto-merge can be enabled. Returns "" if valid,
// or a human-readable error string. Package-private so the test file can call it.
func autoMergeGuard(pr *model.PullRequest, strategy string) string {
	if pr.State != model.PRStateOpen {
		return "auto-merge requires an open pull request"
	}
	if pr.IsDraft {
		return "cannot enable auto-merge on a draft pull request"
	}
	switch strategy {
	case "ff", "merge", "squash", "rebase":
	default:
		return "strategy must be ff, merge, squash, or rebase"
	}
	return ""
}

func (s *PullService) EnableAutoMerge(ctx context.Context, owner, repoName string, number int, userID int64, strategy string) error {
	pr, err := s.Get(ctx, owner, repoName, number)
	if err != nil {
		return err
	}
	if msg := autoMergeGuard(pr, strategy); msg != "" {
		return fmt.Errorf("%s", msg)
	}
	return s.pulls.SetAutoMerge(ctx, pr.ID, true, strategy, &userID)
}

// DisableAutoMerge records the timeline event only for a user's own disable; userID 0 is the system tidying up an
// auto-merge whose arming user lost access.
func (s *PullService) DisableAutoMerge(ctx context.Context, owner, repoName string, number int, userID int64, username string) error {
	pr, err := s.Get(ctx, owner, repoName, number)
	if err != nil {
		return err
	}
	if pr.State == model.PRStateMerged {
		return fmt.Errorf("cannot change auto-merge on a merged pull request")
	}
	if err := s.pulls.SetAutoMerge(ctx, pr.ID, false, "", nil); err != nil {
		return err
	}
	if pr.AutoMergeEnabled && userID != 0 {
		s.pullEvents.RecordBestEffort(ctx, pr, userID, username, model.PullEventAutoMergeDisabled, model.AutoMergeOffUser)
	}
	return nil
}

// DisarmDisallowedAutoMerge turns off auto-merge on repoID's open pull requests whose armed method settings no longer
// allow, so none is left to fire and be refused. The settings editor is the actor of each timeline event.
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
		if err := s.pulls.SetAutoMerge(ctx, pr.ID, false, "", nil); err != nil {
			return err
		}
		s.pullEvents.RecordBestEffort(ctx, pr, actorID, actorName, model.PullEventAutoMergeDisabled, model.AutoMergeOffMethodDisallowed)
		if s.notifs == nil || pr.AutoMergeBy == nil {
			continue
		}
		if repo == nil {
			if repo, err = s.repos.GetByID(ctx, repoID); err != nil {
				return err
			}
		}
		s.notifs.NotifyAutoMergeDisabled(context.WithoutCancel(ctx), *repo, *pr, actorID, actorName, *pr.AutoMergeBy)
	}
	return nil
}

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
	pr, err := s.Get(ctx, owner, repoName, number)
	if err != nil {
		return err
	}
	if pr.State == model.PRStateMerged || pr.State == model.PRStateClosed {
		return fmt.Errorf("cannot change draft state of a closed or merged pull request")
	}
	return s.pulls.SetDraft(ctx, pr.ID, isDraft)
}

func (s *PullService) SetState(ctx context.Context, owner, repoName string, number int, state model.PRState) (*model.PullRequest, error) {
	pr, err := s.Get(ctx, owner, repoName, number)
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
	if err := s.pulls.UpdateState(ctx, pr.ID, state); err != nil {
		return nil, err
	}
	if reopened {
		if repo, err := s.repos.GetByID(ctx, pr.RepoID); err == nil {
			s.startRuns(repo, *pr, "reopened", pr.AuthorID)
		}
	}
	// Re-fetch so merged_at/closed_at and updated_at reflect DB values
	return s.Get(ctx, owner, repoName, number)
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

func (s *PullService) CountCreatedSince(ctx context.Context, repoID int64, since time.Time) (int, error) {
	return s.pulls.CountCreatedSince(ctx, repoID, since)
}

func (s *PullService) CountMergedSince(ctx context.Context, repoID int64, since time.Time) (int, error) {
	return s.pulls.CountMergedSince(ctx, repoID, since)
}

func (s *PullService) WeeklyCreated(ctx context.Context, repoID int64, weeks int) ([]int, error) {
	return s.pulls.WeeklyCreated(ctx, repoID, weeks)
}

func (s *PullService) CountOpen(ctx context.Context, repoID int64) (int, error) {
	return s.pulls.CountOpen(ctx, repoID)
}

func (s *PullService) CountOpenByRepoIDs(ctx context.Context, repoIDs []int64) (map[int64]int, error) {
	return s.pulls.CountOpenByRepoIDs(ctx, repoIDs)
}

func (s *PullService) CountOpenAuthoredBy(ctx context.Context, userID int64) (int, error) {
	return s.pulls.CountOpenAuthoredBy(ctx, userID)
}

func (s *PullService) CountOpenAssignedTo(ctx context.Context, userID int64) (int, error) {
	return s.pulls.CountOpenAssignedTo(ctx, userID)
}

// CountAwaitingReview counts open PRs with a pending review request for the
// user. It must exclude merged/closed PRs, so it reads the state-filtered
// folded count rather than counting raw pending-review rows.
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

// mode is one of "created", "assigned", "review_requested", "mentioned"; state is "open" or "closed".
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

// ListInvolving returns one page of the pull requests that involve userID and f matches, plus the total across all pages.
func (s *PullService) ListInvolving(ctx context.Context, userID int64, f store.ListFilter) ([]store.PullListItem, int, error) {
	return s.pulls.ListInvolving(ctx, userID, f)
}

// ReviewStatesByIDs is each pull request's review state without any branch's required-review rule, so "required" never
// appears: a cross-repository list has no one repository's rules to apply. Keyed by pull request ID.
func (s *PullService) ReviewStatesByIDs(ctx context.Context, pullIDs []int64) (map[int64]string, error) {
	return s.pulls.ReviewStates(ctx, pullIDs, nil)
}

// CountsForUser returns the PR count for every /pulls filter tab, keyed
// "mode:state" (e.g. "created:open") across all four filters and both states.
func (s *PullService) CountsForUser(ctx context.Context, userID int64) (map[string]int, error) {
	return s.pulls.CountsForUser(ctx, userID)
}

// SuggestReviewers returns up to limit candidate reviewers for a PR between base and head.
// Preference order: (1) CODEOWNERS matches on the repo's default branch; (2) top contributors by commit count.
func (s *PullService) SuggestReviewers(ctx context.Context, owner, repoName, base, head string, limit int) ([]model.User, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, err
	}

	if owners := s.codeOwnersFor(ctx, repo, base, head); len(owners) > 0 && s.userStore != nil {
		users, usersErr := s.userStore.GetManyByUsernames(ctx, owners)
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

// codeOwnersFor returns the CODEOWNERS entries, read from the default branch, that own a file changed between base and
// head. A missing CODEOWNERS or an unreadable diff yields none.
func (s *PullService) codeOwnersFor(ctx context.Context, repo *model.Repository, base, head string) []string {
	if s.code == nil {
		return nil
	}
	rules, _ := s.code.GetCodeOwners(ctx, repo.OwnerName, repo.Name, repo.DefaultBranch)
	if len(rules) == 0 {
		return nil
	}
	diff, err := s.code.GetPullDiff(ctx, repo.OwnerName, repo.Name, base, head)
	if err != nil {
		slog.Warn("suggest reviewers: pull diff lookup failed", "owner", repo.OwnerName, "repo", repo.Name, "error", err)
		return nil
	}
	changed := make([]string, 0, len(diff.Files))
	for _, f := range diff.Files {
		changed = append(changed, cmp.Or(f.NewPath, f.OldPath))
	}
	return s.code.MatchCodeOwners(ctx, rules, changed)
}

// CodeOwnerTeamSlugs returns the slugs of the repository's organization teams that CODEOWNERS names for the files
// changed between base and head.
func (s *PullService) CodeOwnerTeamSlugs(ctx context.Context, owner, repoName, base, head string) ([]string, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, err
	}
	return TeamSlugsOf(repo, s.codeOwnersFor(ctx, repo, base, head)), nil
}

// TeamSlugsOf picks the "org/team" entries of owners that name a team of repo's organization, as slugs.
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

// HideUnreadableHead withholds the head repository's name from a viewer who can't read it, so a private fork isn't
// named to the base's readers. A head that no longer exists keeps its label.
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

// maxHeadRepoChoices bounds the head picker: a network with more writable repositories than this is cut short.
const maxHeadRepoChoices = 200

// HeadRepoChoices lists the repositories other than base in its fork network that userID can write to, which are the
// ones a pull request into base may take its head from.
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

// ErrPullHeadGone refuses reopening a fork pull request whose head repository or branch no longer exists.
var ErrPullHeadGone = errors.New("the head repository or branch no longer exists")

// refreshForkHead copies the head branch's current tip into the base, points the pull request's ref at it and records
// it as head_sha.
func (s *PullService) refreshForkHead(ctx context.Context, pr *model.PullRequest, head *model.Repository) (plumbing.Hash, error) {
	base, err := s.repos.GetByID(ctx, pr.RepoID)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	tip, err := s.code.CopyPullHead(ctx, head.OwnerName, head.Name, pr.HeadBranch, base.OwnerName, base.Name)
	if err != nil {
		return plumbing.ZeroHash, err
	}
	if err := s.code.SetPullHeadRef(ctx, base.OwnerName, base.Name, pr.Number, tip); err != nil {
		return plumbing.ZeroHash, err
	}
	if err := s.pulls.UpdateHeadSHA(ctx, pr.ID, tip.String()); err != nil {
		return plumbing.ZeroHash, err
	}
	return tip, nil
}

func (s *PullService) refreshClosedForkHead(ctx context.Context, pr *model.PullRequest) error {
	if pr.HeadRepoID == nil || s.code == nil {
		return ErrPullHeadGone
	}
	head, err := s.repos.GetByID(ctx, *pr.HeadRepoID)
	if err != nil {
		return ErrPullHeadGone
	}
	if _, err := s.refreshForkHead(ctx, pr, head); err != nil {
		return fmt.Errorf("%w: %v", ErrPullHeadGone, err)
	}
	return nil
}
