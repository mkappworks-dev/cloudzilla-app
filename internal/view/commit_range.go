package view

import (
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// CommitRange is the part of a pull request the files page shows: the commits after From, up to and including To. An
// empty To is the whole pull request, an empty From its base.
type CommitRange struct {
	// Commits are the pull request's own, newest first.
	Commits  []service.CommitSummary
	From, To string
	// Gone is set when a commit asked for is not in the pull request, as after a force push.
	Gone bool
}

func NewCommitRange(commits []service.CommitSummary, from, to string) CommitRange {
	r := CommitRange{Commits: commits}
	if len(commits) == 0 || from == "" && to == "" {
		return r
	}
	start, end := len(commits), 0
	if from != "" {
		start = r.index(from)
	}
	if to != "" {
		end = r.index(to)
	}
	if start < 0 || end < 0 {
		r.Gone = true
		return r
	}
	if start <= end || start == len(commits) && end == 0 {
		return r
	}
	r.To = commits[end].FullHash
	if start < len(commits) {
		r.From = commits[start].FullHash
	}
	return r
}

func (r CommitRange) index(sha string) int {
	return slices.IndexFunc(r.Commits, func(c service.CommitSummary) bool {
		return len(sha) >= 7 && strings.HasPrefix(c.FullHash, sha)
	})
}

func (r CommitRange) Active() bool { return r.To != "" }

// Old reports a range that stops before the latest commit. Threads and Viewed marks belong to the latest version, so an
// old range has neither.
func (r CommitRange) Old() bool { return r.Active() && r.To != r.Commits[0].FullHash }

func (r CommitRange) Later() int { return r.index(r.To) }

// Before is the From that shows c alone.
func (r CommitRange) Before(c service.CommitSummary) string {
	if len(c.Parents) > 0 && r.index(c.Parents[0]) >= 0 {
		return c.Parents[0]
	}
	return ""
}

func (r CommitRange) Only(c service.CommitSummary) bool {
	return r.To == c.FullHash && r.From == r.Before(c)
}

func (r CommitRange) Single() bool { return r.Active() && r.Only(r.Commits[r.index(r.To)]) }
