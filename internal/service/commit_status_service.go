package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	recentScanBatch = 200
	recentScanMax   = 2000
)

type CommitStatusService struct {
	statuses    *store.CommitStatusStore
	repos       *store.RepoStore
	pulls       *store.PullStore
	protections *store.BranchProtectionStore
	code        *CodeService
}

// `pulls`, `protections`, and `code` may be nil in test fixtures; Counts will then return (0, 0, nil).
func NewCommitStatusService(statuses *store.CommitStatusStore, repos *store.RepoStore, pulls *store.PullStore, protections *store.BranchProtectionStore, code *CodeService) *CommitStatusService {
	return &CommitStatusService{statuses: statuses, repos: repos, pulls: pulls, protections: protections, code: code}
}

var ErrStatusCommit = errors.New("commit not found")

func (s *CommitStatusService) seesCommit(ctx context.Context, v RefView, sha string) (bool, error) {
	if v.limits != nil && !plumbing.IsHash(sha) {
		return false, nil
	}
	return v.SeesCommit(ctx, plumbing.NewHash(sha))
}

func (s *CommitStatusService) Upsert(ctx context.Context, v RefView, sha string, cs *model.CommitStatus) error {
	if sees, err := s.seesCommit(ctx, v, sha); err != nil || !sees {
		return cmp.Or(err, ErrStatusCommit)
	}
	cs.RepoID = v.repoID()
	cs.SHA = sha
	if cs.Context == "" {
		cs.Context = "default"
	}
	return s.statuses.Upsert(ctx, cs)
}

// List answers for a commit that v doesn't see as for one that has no status.
func (s *CommitStatusService) List(ctx context.Context, v RefView, sha string) ([]model.CommitStatus, error) {
	if sees, err := s.seesCommit(ctx, v, sha); err != nil || !sees {
		return nil, err
	}
	return s.statuses.ListBySHAs(ctx, v.repoID(), v.pullSight(), []string{sha})
}

func (s *CommitStatusService) GetCombined(ctx context.Context, v RefView, sha string) (model.CommitStatusState, []model.CommitStatus, error) {
	statuses, err := s.List(ctx, v, sha)
	if err != nil {
		return "", nil, err
	}
	return store.CombineStates(statuses), statuses, nil
}

type CommitChecks struct {
	SHA       string
	Subject   string
	State     model.CommitStatusState
	Passed    int
	UpdatedAt time.Time
	Statuses  []model.CommitStatus
}

func (s *CommitStatusService) ListRecentCommits(ctx context.Context, v RefView, page, pageSize int) ([]CommitChecks, bool, error) {
	if page < 1 {
		page = 1
	}
	if page-1 > math.MaxInt32/pageSize {
		return nil, false, nil
	}
	shas, err := s.recentSHAs(ctx, v, pageSize+1, (page-1)*pageSize)
	if err != nil {
		return nil, false, err
	}
	hasMore := len(shas) > pageSize
	if hasMore {
		shas = shas[:pageSize]
	}
	statuses, err := s.statuses.ListBySHAs(ctx, v.repoID(), v.pullSight(), shas)
	if err != nil {
		return nil, false, err
	}
	bySHA := make(map[string][]model.CommitStatus, len(shas))
	for _, cs := range statuses {
		bySHA[cs.SHA] = append(bySHA[cs.SHA], cs)
	}
	var subjects map[string]string
	if s.code != nil {
		subjects = s.code.CommitSubjects(ctx, v, shas)
	}

	commits := make([]CommitChecks, 0, len(shas))
	for _, sha := range shas {
		c := CommitChecks{SHA: sha, Subject: subjects[sha], Statuses: bySHA[sha]}
		c.State = store.CombineStates(c.Statuses)
		for _, cs := range c.Statuses {
			if cs.State == model.CommitStatusSuccess {
				c.Passed++
			}
			if cs.UpdatedAt.After(c.UpdatedAt) {
				c.UpdatedAt = cs.UpdatedAt
			}
		}
		commits = append(commits, c)
	}
	return commits, hasMore, nil
}

// recentSHAs has to look at each commit when v sees only some, so there it stops at the newest recentScanMax.
func (s *CommitStatusService) recentSHAs(ctx context.Context, v RefView, limit, offset int) ([]string, error) {
	if v.limits == nil {
		return s.statuses.ListRecentSHAs(ctx, v.repoID(), limit, offset)
	}
	repo, err := s.code.openRepo(ctx, v.owner(), v.name())
	if errors.Is(err, gogit.ErrRepositoryNotExists) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sees := v.commitCheck(ctx, repo)
	var out []string
	for at := 0; at < recentScanMax; at += recentScanBatch {
		batch, err := s.statuses.ListRecentSHAs(ctx, v.repoID(), recentScanBatch, at)
		if err != nil {
			return nil, err
		}
		for _, sha := range batch {
			seen, err := sees(plumbing.NewHash(sha))
			if err != nil {
				return nil, err
			}
			if !seen {
				continue
			}
			if offset > 0 {
				offset--
				continue
			}
			if out = append(out, sha); len(out) == limit {
				return out, nil
			}
		}
		if len(batch) < recentScanBatch {
			break
		}
	}
	return out, nil
}

// RunNumber is the newest Run that reported on the commit, 0 when only outside systems did.
type CommitCI struct {
	State     model.CommitStatusState
	RunNumber int
}

func (s *CommitStatusService) CIBySHAs(ctx context.Context, v RefView, shas []string) (map[string]CommitCI, error) {
	rows, err := s.statuses.ListCIBySHAs(ctx, v.repoID(), v.pullSight(), shas)
	if err != nil {
		return nil, err
	}
	states := map[string][]model.CommitStatus{}
	newest := map[string]int64{}
	out := map[string]CommitCI{}
	for _, row := range rows {
		states[row.SHA] = append(states[row.SHA], model.CommitStatus{State: row.State})
		ci := out[row.SHA]
		if row.RunID != nil && row.RunNumber != nil && *row.RunID > newest[row.SHA] {
			newest[row.SHA], ci.RunNumber = *row.RunID, *row.RunNumber
		}
		out[row.SHA] = ci
	}
	for sha, ci := range out {
		ci.State = store.CombineStates(states[sha])
		out[sha] = ci
	}
	return out, nil
}

type PullCI struct {
	State          model.CommitStatusState
	Passing, Total int
}

// Read from each pull request's stored head commit, as the ci: filter is.
func (s *CommitStatusService) CIByPullIDs(ctx context.Context, pullIDs []int64) (map[int64]PullCI, error) {
	byPull, err := s.statuses.ListStatesByPullIDs(ctx, pullIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]PullCI, len(byPull))
	for id, states := range byPull {
		ci := PullCI{Total: len(states)}
		statuses := make([]model.CommitStatus, len(states))
		for i, st := range states {
			statuses[i].State = st
			if st == model.CommitStatusSuccess {
				ci.Passing++
			}
		}
		ci.State = store.CombineStates(statuses)
		out[id] = ci
	}
	return out, nil
}

func (s *CommitStatusService) Counts(ctx context.Context, pullID int64) (required int, passing int, err error) {
	required, passing, _, err = s.RequiredCheckCounts(ctx, pullID, "")
	return required, passing, err
}

func (s *CommitStatusService) RequiredContexts(ctx context.Context, repoID int64, branch string) ([]string, error) {
	if s.protections == nil {
		return nil, nil
	}
	rule, err := s.protections.MatchForBranch(ctx, repoID, branch)
	if err != nil || rule == nil {
		return nil, err
	}
	return rule.RequireStatusChecks, nil
}

// The checks are those base requires, the branch a stacked pull request lands on; empty is the pull request's own base.
func (s *CommitStatusService) RequiredCheckCounts(ctx context.Context, pullID int64, base string) (required, passing, failing int, err error) {
	if s.pulls == nil || s.protections == nil || s.code == nil {
		return 0, 0, 0, nil
	}
	pr, err := s.pulls.GetByID(ctx, pullID)
	if err != nil || pr == nil {
		return 0, 0, 0, err
	}
	repo, err := s.repos.GetByID(ctx, pr.RepoID)
	if err != nil || repo == nil {
		return 0, 0, 0, err
	}
	requiredContexts, err := s.RequiredContexts(ctx, pr.RepoID, cmp.Or(base, pr.BaseBranch))
	if err != nil || len(requiredContexts) == 0 {
		return 0, 0, 0, err
	}
	// Prefer the cached head SHA (kept fresh on push); resolve the ref only as a fallback.
	headSHA := pr.HeadSHA
	if headSHA == "" {
		headCommit, _, err := s.code.ResolveRef(ctx, FullView(repo), pr.HeadRef())
		if err != nil {
			return len(requiredContexts), 0, 0, fmt.Errorf("resolve head ref %q: %w", pr.HeadRef(), err)
		}
		if headCommit == nil {
			return len(requiredContexts), 0, 0, fmt.Errorf("resolve head ref %q: head commit not found", pr.HeadRef())
		}
		headSHA = headCommit.Hash.String()
	}
	statuses, err := s.statuses.ListBySHA(ctx, repo.ID, headSHA)
	if err != nil {
		return len(requiredContexts), 0, 0, fmt.Errorf("list statuses for head %s: %w", headSHA, err)
	}
	passingByCtx := make(map[string]bool, len(statuses))
	failedByCtx := make(map[string]bool, len(statuses))
	for _, st := range statuses {
		switch st.State {
		case model.CommitStatusSuccess:
			passingByCtx[st.Context] = true
		case model.CommitStatusFailure, model.CommitStatusError:
			failedByCtx[st.Context] = true
		}
	}
	for _, ctxName := range requiredContexts {
		switch {
		case passingByCtx[ctxName]:
			passing++
		case failedByCtx[ctxName]:
			failing++
		}
	}
	return len(requiredContexts), passing, failing, nil
}
