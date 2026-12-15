package service

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
)

// BranchSortName orders the branches page by name; any other sort is by last commit, newest first.
const BranchSortName = "name"

// BranchRow is one row of the branches page: the branch, its tip commit and its divergence from the default branch.
// A default row has no counts; HasCounts is false when they couldn't be read.
type BranchRow struct {
	Name, Hash      string
	IsDefault       bool
	Subject         string
	AuthorName      string
	AuthorEmail     string
	When            time.Time
	Ahead, Behind   int
	Capped          bool
	NoSharedHistory bool
	HasCounts       bool
}

// BranchPage is one page of ListBranchPage. Page is the page shown, the last one when the one asked for is past the end.
type BranchPage struct {
	Rows    []BranchRow
	Total   int
	Page    int
	HasMore bool
}

type tipCommit struct {
	subject, authorName, authorEmail string
	when, committed                  time.Time
}

// ListBranchPage filters the branches by a case-insensitive substring of their name, sorts them (default branch first),
// and returns one page of rows. Only the page's rows are compared with the default branch.
func (s *CodeService) ListBranchPage(ctx context.Context, owner, repoName, defaultBranch, query, sort string, page, pageSize int) (*BranchPage, error) {
	repo, err := s.openRepo(owner, repoName)
	if err != nil {
		return nil, err
	}
	iter, err := repo.Branches()
	if err != nil {
		return nil, err
	}
	type branch struct {
		name string
		hash plumbing.Hash
	}
	var branches []branch
	q := strings.ToLower(query)
	_ = iter.ForEach(func(ref *plumbing.Reference) error {
		name := ref.Name().Short()
		if strings.Contains(strings.ToLower(name), q) {
			branches = append(branches, branch{name, ref.Hash()})
		}
		return nil
	})

	byName := func(a, b branch) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.name), strings.ToLower(b.name)), cmp.Compare(a.name, b.name))
	}
	if sort == BranchSortName {
		slices.SortFunc(branches, byName)
	} else {
		committed := make(map[plumbing.Hash]time.Time, len(branches))
		for _, b := range branches {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if tip, err := s.tipCommit(repo, b.hash); err == nil {
				committed[b.hash] = tip.committed
			}
		}
		slices.SortFunc(branches, func(a, b branch) int {
			return cmp.Or(committed[b.hash].Compare(committed[a.hash]), byName(a, b))
		})
	}
	if i := slices.IndexFunc(branches, func(b branch) bool { return b.name == defaultBranch }); i > 0 {
		def := branches[i]
		copy(branches[1:i+1], branches[:i])
		branches[0] = def
	}

	pageSize = max(pageSize, 1)
	out := &BranchPage{Total: len(branches)}
	pages := max(1, (len(branches)+pageSize-1)/pageSize)
	out.Page = min(max(page, 1), pages)
	out.HasMore = out.Page < pages
	shown := branches[min((out.Page-1)*pageSize, len(branches)):min(out.Page*pageSize, len(branches))]

	var baseHash plumbing.Hash
	if ref, err := repo.Reference(plumbing.NewBranchReferenceName(defaultBranch), true); err == nil {
		baseHash = ref.Hash()
	}
	hashes := make([]plumbing.Hash, len(shown))
	for i, b := range shown {
		row := BranchRow{Name: b.name, Hash: b.hash.String(), IsDefault: b.name == defaultBranch}
		if tip, err := s.tipCommit(repo, b.hash); err == nil {
			row.Subject, row.AuthorName, row.AuthorEmail, row.When = tip.subject, tip.authorName, tip.authorEmail, tip.when
		}
		if !row.IsDefault && !baseHash.IsZero() {
			hashes[i] = b.hash
		}
		out.Rows = append(out.Rows, row)
	}
	if baseHash.IsZero() {
		return out, nil
	}
	divs := make([]DivergenceResult, len(shown))
	if err := s.divergeEach(ctx, repo, baseHash, hashes, divs); err != nil {
		return nil, err
	}
	for i, d := range divs {
		row := &out.Rows[i]
		switch {
		case hashes[i].IsZero():
		case errors.Is(d.Err, ErrNoCommonAncestor):
			row.NoSharedHistory = true
		case d.Err != nil:
			slog.Warn("branch divergence", "owner", owner, "repo", repoName, "branch", row.Name, "error", d.Err)
		default:
			row.Ahead, row.Behind, row.Capped, row.HasCounts = d.Ahead, d.Behind, d.Capped, true
		}
	}
	return out, nil
}

// tipCommit reads a branch tip's summary, cached by hash so that sorting by date reads each tip once.
func (s *CodeService) tipCommit(repo *gogit.Repository, h plumbing.Hash) (tipCommit, error) {
	if t, ok := s.tips.get(h); ok {
		return t, nil
	}
	c, err := repo.CommitObject(h)
	if err != nil {
		return tipCommit{}, err
	}
	t := tipCommit{
		subject:     FirstLine(c.Message),
		authorName:  c.Author.Name,
		authorEmail: c.Author.Email,
		when:        c.Author.When,
		committed:   c.Committer.When,
	}
	s.tips.put(h, t)
	return t, nil
}
