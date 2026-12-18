package service

import (
	"context"
	"errors"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/mkappworks-dev/cloudzilla-app/internal/commitquery"
)

// HistoryScanCap is how many commits a filtered history request examines, counted from the tip, before it stops and
// reports Truncated.
const HistoryScanCap = 10_000

const historyScanBudget = 1500 * time.Millisecond

// FilteredCommitLog is a page of the commits that match a history query. Truncated means the scan cap or time budget
// ended the search with history left unread, so the page may be short and there may be older matches.
type FilteredCommitLog struct {
	CommitLog
	Scanned   int
	Truncated bool
}

type historyScan struct {
	commits int
	budget  time.Duration
}

// FilterCommits is GetCommits narrowed to the commits q matches. Paging counts matches, and every page scans from the
// tip, so the cap bounds how deep any page can reach.
func (s *CodeService) FilterCommits(ctx context.Context, owner, repoName, ref string, q commitquery.Query, page, pageSize int) (*FilteredCommitLog, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return nil, err
	}
	tip, resolvedRef, err := resolveRef(repo, ref)
	if err != nil {
		return nil, err
	}
	page = max(page, 1)
	res, err := filterLog(ctx, repo, tip, q, page, pageSize, historyScan{commits: HistoryScanCap, budget: historyScanBudget})
	if err != nil {
		return nil, err
	}
	out := &FilteredCommitLog{
		CommitLog: CommitLog{
			Commits: s.summarizeCommits(ctx, res.commits),
			Ref:     resolvedRef,
			Page:    page,
			HasMore: res.hasMore,
		},
		Scanned:   res.scanned,
		Truncated: res.truncated,
	}
	if page > 1 {
		out.PrevPage = page - 1
	}
	if res.hasMore {
		out.NextPage = page + 1
	}
	return out, nil
}

type filterResult struct {
	commits   []*object.Commit
	scanned   int
	truncated bool
	hasMore   bool
}

func filterLog(ctx context.Context, repo *gogit.Repository, tip *object.Commit, q commitquery.Query, page, pageSize int, scan historyScan) (filterResult, error) {
	iter, err := repo.Log(&gogit.LogOptions{From: tip.Hash, Order: gogit.LogOrderCommitterTime})
	if err != nil {
		return filterResult{}, err
	}
	defer iter.Close()

	var res filterResult
	skip := (page - 1) * pageSize
	author := strings.ToLower(q.Author)
	terms := q.Terms()
	for i, t := range terms {
		terms[i] = strings.ToLower(t)
	}
	start := time.Now()
	olderRun := 0
	err = iter.ForEach(func(c *object.Commit) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if res.scanned >= scan.commits || time.Since(start) >= scan.budget {
			res.truncated = true
			return storer.ErrStop
		}
		res.scanned++
		when := c.Author.When
		if !q.Until.IsZero() && when.After(q.Until) {
			return nil
		}
		if !q.Since.IsZero() {
			// The walk is in committer-time order, so the stop reads committer dates: a rebased run authored long ago
			// sits above newer work. The slop lets a few commits dated before their parents through, as in commitRange.
			if c.Committer.When.Before(q.Since) {
				if olderRun++; olderRun >= rangeWalkSlop {
					return storer.ErrStop
				}
			} else {
				olderRun = 0
			}
			if when.Before(q.Since) {
				return nil
			}
		}
		switch q.Merges {
		case commitquery.MergesOnly:
			if len(c.ParentHashes) < 2 {
				return nil
			}
		case commitquery.MergesHide:
			if len(c.ParentHashes) > 1 {
				return nil
			}
		}
		if author != "" && !strings.Contains(strings.ToLower(c.Author.Name), author) && !strings.Contains(strings.ToLower(c.Author.Email), author) {
			return nil
		}
		if len(terms) > 0 && !containsAll(strings.ToLower(c.Message), terms) {
			return nil
		}
		if skip > 0 {
			skip--
			return nil
		}
		if len(res.commits) == pageSize {
			res.hasMore = true
			return storer.ErrStop
		}
		res.commits = append(res.commits, c)
		return nil
	})
	if err != nil && !errors.Is(err, storer.ErrStop) {
		return filterResult{}, err
	}
	return res, nil
}

func containsAll(s string, terms []string) bool {
	for _, t := range terms {
		if !strings.Contains(s, t) {
			return false
		}
	}
	return true
}
