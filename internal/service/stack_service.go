package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrNotStacked   = errors.New("pull request is not in a stack")
	ErrStackTooFew  = errors.New("a stack needs two or more pull requests")
	ErrStackChanged = store.ErrStackChanged
)

// StackChainError names the first pull request that can't take its place in a Stack.
type StackChainError struct {
	Number int
	Reason string
}

func (e *StackChainError) Error() string {
	return fmt.Sprintf("#%d %s", e.Number, e.Reason)
}

// StackService is the only writer of the stack columns on pull_requests.
type StackService struct {
	stacks      *store.StackStore
	pulls       *store.PullStore
	users       *store.UserStore
	reviews     *store.PullReviewStore
	code        *CodeService
	protections *BranchProtectionService
	push        *PushService
	events      *PullEventService
	webhooks    *WebhookService
	access      *RefAccessService
}

func NewStackService(stacks *store.StackStore, pulls *store.PullStore) *StackService {
	return &StackService{stacks: stacks, pulls: pulls}
}

func (s *StackService) WithRefAccess(a *RefAccessService) *StackService {
	s.access = a
	return s
}

// WithTimeline makes each change to a Stack append to the pull request's timeline and dispatch its webhook.
func (s *StackService) WithTimeline(events *PullEventService, webhooks *WebhookService, users *store.UserStore) *StackService {
	s.events, s.webhooks, s.users = events, webhooks, users
	return s
}

// WithRestack gives the service what rewriting a branch needs. Without it no Child is restacked.
func (s *StackService) WithRestack(code *CodeService, protections *BranchProtectionService, reviews *store.PullReviewStore, push *PushService) *StackService {
	s.code, s.protections, s.reviews, s.push = code, protections, reviews, push
	return s
}

// record appends one Stack event to pr's timeline and dispatches the pull_request webhook action of the same name,
// with extra added to the payload.
func (s *StackService) record(ctx context.Context, repo *model.Repository, pr *model.PullRequest, actor CloseActor, event string, detail model.StackEventDetail, extra map[string]any) {
	if s.events == nil {
		return
	}
	s.events.RecordBestEffort(ctx, pr, actor.UserID, actor.Username, event, detail.Encode())
	payload := s.webhooks.PullPayload(event, *repo, *pr)
	maps.Copy(payload, extra)
	concurrency.Go("webhook.dispatch.stack", func() { s.webhooks.DispatchPull(repo.ID, pr.ID, "pull_request", payload) })
}

func (s *StackService) recordStacked(ctx context.Context, repo *model.Repository, pr *model.PullRequest, actor CloseActor, parent *model.PullRequest) {
	number := namedOn(pr, parent)
	if number == 0 {
		return
	}
	s.record(ctx, repo, pr, actor, model.PullEventStacked, model.StackEventDetail{Parent: number}, map[string]any{"stacked_on": number})
}

// ForPull returns the Stack that pull request number is in, or ErrNotStacked.
func (s *StackService) ForPull(ctx context.Context, repoID int64, number int) (*model.Stack, error) {
	pr, err := s.pulls.GetByNumber(ctx, repoID, number)
	if err != nil {
		return nil, err
	}
	if pr.StackID == nil {
		return nil, ErrNotStacked
	}
	return s.stacks.Get(ctx, *pr.StackID)
}

// Places returns the place of each pull request in ids that is in a Stack, counting only the members viewer sees.
func (s *StackService) Places(ctx context.Context, ids []int64, viewer *int64) (map[int64]model.StackPlace, error) {
	return s.stacks.Places(ctx, ids, viewer)
}

// SeenStack is st as v's viewer may know it: without the members they can't see, or nil when that leaves no Stack.
func SeenStack(st *model.Stack, v RefView) *model.Stack {
	seen := *st
	seen.Members = make([]model.PullRequest, 0, len(st.Members))
	for i := range st.Members {
		if v.SeesPull(&st.Members[i]) {
			seen.Members = append(seen.Members, st.Members[i])
		}
	}
	if len(seen.Members) < 2 {
		return nil
	}
	return &seen
}

// namedOn is parent's number for an entry on child's timeline, or 0 when child has a reader who can't see parent.
func namedOn(child, parent *model.PullRequest) int {
	if parent.Lists == nil || child.Lists == nil {
		return 0
	}
	for _, list := range []*int64{parent.Lists.Head, parent.Lists.Base} {
		covers := func(l *int64) bool { return l != nil && *l == *list }
		if list != nil && !covers(child.Lists.Head) && !covers(child.Lists.Base) {
			return 0
		}
	}
	return parent.Number
}

// Join puts a new pull request on top of the chain joinChain finds, and stays out, without an error, when it finds none.
func (s *StackService) Join(ctx context.Context, repo *model.Repository, authorID int64, pr *model.PullRequest) error {
	chain, err := s.joinChain(ctx, repo, pr)
	if err != nil || len(chain) == 0 {
		return err
	}
	parent := &chain[len(chain)-1]

	child := store.StackAppend{PullID: pr.ID, BaseSHA: s.boundary(ctx, repo, parent, pr)}
	if parent.StackID != nil {
		err = s.stacks.Append(ctx, *parent.StackID, parent.ID, []store.StackAppend{child})
	} else {
		_, err = s.stacks.Create(ctx, pr.RepoID, []store.StackAppend{{PullID: parent.ID}, child})
	}
	if errors.Is(err, ErrStackChanged) {
		return nil
	}
	if err != nil {
		return err
	}
	actor := CloseActor{UserID: authorID}
	if s.users != nil {
		if names, err := s.users.UsernamesByIDs(ctx, []int64{authorID}); err == nil {
			actor.Username = names[authorID]
		}
	}
	s.recordStacked(ctx, repo, pr, actor, parent)
	return nil
}

// joinChain is what pr goes on top of, Bottom first, ending with the open pull request whose head branch pr targets. It is
// empty when pr stays out: when more than one shares that head branch, when it already has a Child, or when that branch is
// long-lived. A feature opened on main must not stack on an open main-to-production pull request, because merging the
// feature would merge that too. pr may be one that isn't created yet.
func (s *StackService) joinChain(ctx context.Context, repo *model.Repository, pr *model.PullRequest) ([]model.PullRequest, error) {
	if pr.CrossRepo || pr.State != model.PRStateOpen {
		return nil, nil
	}
	parents, err := s.pulls.ListOpenByHeadBranch(ctx, pr.RepoID, pr.BaseBranch)
	if err != nil {
		return nil, err
	}
	if len(parents) != 1 || parents[0].ID == pr.ID {
		return nil, nil
	}
	if longLived, err := s.longLived(ctx, repo, pr.BaseBranch); err != nil || longLived {
		return nil, err
	}
	parent, err := s.pulls.GetByID(ctx, parents[0].ID)
	if err != nil {
		return nil, err
	}
	chain := []model.PullRequest{*parent}
	if parent.StackID != nil {
		st, err := s.stacks.Get(ctx, *parent.StackID)
		if err != nil {
			return nil, err
		}
		if st.Top().ID != parent.ID {
			return nil, nil
		}
		chain = st.Members
	}
	var broken *StackChainError
	if err := checkChain(append(chain, *pr), repo.DefaultBranch); errors.As(err, &broken) {
		return nil, nil
	}
	return chain, nil
}

func (s *StackService) longLived(ctx context.Context, repo *model.Repository, branch string) (bool, error) {
	if branch == repo.DefaultBranch || s.protections == nil {
		return branch == repo.DefaultBranch, nil
	}
	protected, err := s.protections.ProtectedAmong(ctx, repo.ID, []string{branch})
	return protected[branch], err
}

// boundary is the Parent commit child is built on. A Child branched from an older Parent commit gets that commit, not
// the Parent's head: its own changes start there, and it reads as out of date.
func (s *StackService) boundary(ctx context.Context, repo *model.Repository, parent, child *model.PullRequest) string {
	if s.code == nil {
		return parent.HeadSHA
	}
	h, err := s.code.StackBoundary(ctx, FullView(repo), child.StackBaseSHA, parent.HeadBranch, child.HeadBranch)
	if err != nil {
		slog.Warn("stack: reading where a branch starts failed; using its parent's recorded head",
			"pull_id", child.ID, "parent_id", parent.ID, "error", err)
		return parent.HeadSHA
	}
	return h.String()
}

// Submit makes a Stack of the pull requests in numbers, Bottom first, or extends the one they start with. created
// reports whether the Stack is new. A chain that breaks the invariant is a *StackChainError.
func (s *StackService) Submit(ctx context.Context, repo *model.Repository, actor CloseActor, numbers []int) (st *model.Stack, created bool, err error) {
	if len(numbers) < 2 {
		return nil, false, ErrStackTooFew
	}
	chain := make([]model.PullRequest, 0, len(numbers))
	seen := make(map[int]bool, len(numbers))
	for _, n := range numbers {
		if seen[n] {
			return nil, false, &StackChainError{n, "is listed twice"}
		}
		seen[n] = true
		pr, err := s.pulls.GetByNumber(ctx, repo.ID, n)
		sees := false
		if err == nil {
			sees, err = s.access.SeesPull(ctx, pr, &actor.UserID)
		}
		if err == nil && !sees || errors.Is(err, sql.ErrNoRows) {
			return nil, false, &StackChainError{n, "was not found"}
		}
		if err != nil {
			return nil, false, err
		}
		chain = append(chain, *pr)
	}
	if err := checkChain(chain, repo.DefaultBranch); err != nil {
		return nil, false, err
	}

	stacked := 0
	if chain[0].StackID != nil {
		current, err := s.stacks.Get(ctx, *chain[0].StackID)
		if err != nil {
			return nil, false, err
		}
		stacked = len(current.Members)
		for i := range current.Members {
			if sees, err := s.access.SeesPull(ctx, &current.Members[i], &actor.UserID); err != nil {
				return nil, false, err
			} else if !sees {
				return nil, false, &StackChainError{chain[0].Number, "is in a stack that you can't change"}
			}
		}
		for i, m := range current.Members {
			if i >= len(chain) {
				return nil, false, &StackChainError{m.Number, "is in this stack but not in the list"}
			}
			if chain[i].ID != m.ID {
				return nil, false, &StackChainError{chain[i].Number, fmt.Sprintf("takes the place of #%d in its stack", m.Number)}
			}
		}
	}
	added := make([]store.StackAppend, 0, len(chain)-stacked)
	for i := stacked; i < len(chain); i++ {
		if chain[i].StackID != nil {
			return nil, false, &StackChainError{chain[i].Number, "is already in another stack"}
		}
		a := store.StackAppend{PullID: chain[i].ID}
		if i > 0 {
			a.BaseSHA = s.boundary(ctx, repo, &chain[i-1], &chain[i])
		}
		added = append(added, a)
	}

	if stacked == 0 {
		id, err := s.stacks.Create(ctx, repo.ID, added)
		if err != nil {
			return nil, false, err
		}
		s.recordAdded(ctx, repo, actor, chain, 0)
		st, err = s.stacks.Get(ctx, id)
		return st, true, err
	}
	id := *chain[0].StackID
	if len(added) > 0 {
		if err := s.stacks.Append(ctx, id, chain[stacked-1].ID, added); err != nil {
			return nil, false, err
		}
		s.recordAdded(ctx, repo, actor, chain, stacked)
	}
	st, err = s.stacks.Get(ctx, id)
	return st, false, err
}

func (s *StackService) recordAdded(ctx context.Context, repo *model.Repository, actor CloseActor, chain []model.PullRequest, from int) {
	for i := max(from, 1); i < len(chain); i++ {
		s.recordStacked(ctx, repo, &chain[i], actor, &chain[i-1])
		if chain[i].AutoMergeEnabled && s.events != nil {
			s.events.RecordBestEffort(ctx, &chain[i], actor.UserID, actor.Username, model.PullEventAutoMergeDisabled, model.AutoMergeOffStacked)
		}
	}
}

// checkChain reports the first of prs, Bottom first, that breaks the invariant: every member is open and from this
// repository, and each is based on the head branch of the one below. A repeated head branch would close a loop, and the default branch
// can't be above the Bottom, where a restack would rewrite it.
func checkChain(prs []model.PullRequest, defaultBranch string) error {
	heads := make(map[string]int, len(prs))
	for i := range prs {
		pr := &prs[i]
		switch {
		case pr.State != model.PRStateOpen:
			return &StackChainError{pr.Number, "is " + string(pr.State)}
		case pr.CrossRepo:
			return &StackChainError{pr.Number, "is from a fork"}
		case i > 0 && pr.BaseBranch != prs[i-1].HeadBranch:
			return &StackChainError{pr.Number, fmt.Sprintf("is based on %s, not on %s, the branch of #%d", pr.BaseBranch, prs[i-1].HeadBranch, prs[i-1].Number)}
		case i > 0 && pr.HeadBranch == defaultBranch:
			return &StackChainError{pr.Number, "has the default branch as its branch"}
		case pr.HeadBranch == prs[0].BaseBranch:
			return &StackChainError{pr.Number, fmt.Sprintf("has %s as its branch, which #%d is based on", pr.HeadBranch, prs[0].Number)}
		}
		if other, ok := heads[pr.HeadBranch]; ok {
			return &StackChainError{pr.Number, fmt.Sprintf("has the same branch as #%d", other)}
		}
		heads[pr.HeadBranch] = pr.Number
	}
	return nil
}
