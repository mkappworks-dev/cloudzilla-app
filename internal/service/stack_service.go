package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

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
	stacks *store.StackStore
	pulls  *store.PullStore
}

func NewStackService(stacks *store.StackStore, pulls *store.PullStore) *StackService {
	return &StackService{stacks: stacks, pulls: pulls}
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

// Join puts a new pull request on top of the open one whose head branch it targets. It stays out, without an error,
// when there is no such pull request, when more than one shares that head branch, or when it already has a Child.
func (s *StackService) Join(ctx context.Context, pr *model.PullRequest) error {
	if pr.CrossRepo || pr.State != model.PRStateOpen {
		return nil
	}
	parents, err := s.pulls.ListOpenByHeadBranch(ctx, pr.RepoID, pr.BaseBranch)
	if err != nil {
		return err
	}
	if len(parents) != 1 || parents[0].ID == pr.ID {
		return nil
	}
	parent, err := s.pulls.GetByID(ctx, parents[0].ID)
	if err != nil {
		return err
	}
	chain := []model.PullRequest{*parent}
	if parent.StackID != nil {
		st, err := s.stacks.Get(ctx, *parent.StackID)
		if err != nil {
			return err
		}
		if st.Top().ID != parent.ID {
			return nil
		}
		chain = st.Members
	}
	var broken *StackChainError
	if err := checkChain(append(chain, *pr)); errors.As(err, &broken) {
		return nil
	}

	child := store.StackAppend{PullID: pr.ID, BaseSHA: parent.HeadSHA}
	if parent.StackID != nil {
		err = s.stacks.Append(ctx, *parent.StackID, parent.ID, []store.StackAppend{child})
	} else {
		_, err = s.stacks.Create(ctx, pr.RepoID, []store.StackAppend{{PullID: parent.ID}, child})
	}
	if errors.Is(err, ErrStackChanged) {
		return nil
	}
	return err
}

// Submit makes a Stack of the pull requests in numbers, Bottom first, or extends the one they start with. created
// reports whether the Stack is new. A chain that breaks the invariant is a *StackChainError.
func (s *StackService) Submit(ctx context.Context, repoID int64, numbers []int) (st *model.Stack, created bool, err error) {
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
		pr, err := s.pulls.GetByNumber(ctx, repoID, n)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, &StackChainError{n, "was not found"}
		}
		if err != nil {
			return nil, false, err
		}
		chain = append(chain, *pr)
	}
	if err := checkChain(chain); err != nil {
		return nil, false, err
	}

	stacked := 0
	if chain[0].StackID != nil {
		current, err := s.stacks.Get(ctx, *chain[0].StackID)
		if err != nil {
			return nil, false, err
		}
		stacked = len(current.Members)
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
			a.BaseSHA = chain[i-1].HeadSHA
		}
		added = append(added, a)
	}

	if stacked == 0 {
		id, err := s.stacks.Create(ctx, repoID, added)
		if err != nil {
			return nil, false, err
		}
		st, err = s.stacks.Get(ctx, id)
		return st, true, err
	}
	id := *chain[0].StackID
	if len(added) > 0 {
		if err := s.stacks.Append(ctx, id, chain[stacked-1].ID, added); err != nil {
			return nil, false, err
		}
	}
	st, err = s.stacks.Get(ctx, id)
	return st, false, err
}

// checkChain reports the first of prs, Bottom first, that breaks the invariant: every member is open and from this
// repository, and each is based on the head branch of the one below. A repeated head branch would close a loop.
func checkChain(prs []model.PullRequest) error {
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
