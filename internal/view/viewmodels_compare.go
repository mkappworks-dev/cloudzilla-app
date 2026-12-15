package view

import (
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// ComparePageData is the read-only compare page: a base branch of this repository against a head branch of it or of
// a fork in its network.
type ComparePageData struct {
	BasePage
	Repo     model.Repository
	Owner    string
	RepoName string

	Base         string
	BaseBranches []service.BranchInfo
	// HeadRepo is the "owner/name" of the head, this repository's own when the head is a branch of it.
	HeadRepo        string
	HeadRepoChoices []string
	HeadBranch      string
	HeadBranches    []service.BranchInfo

	// Preview is nil until a head branch is chosen.
	Preview *PullCompareData
	// Unavailable is the one answer for a head the viewer can't read, a head that doesn't exist and a missing branch.
	Unavailable bool
	// NotInNetwork is the readable repository ("owner/name") that is not a fork of this one, empty otherwise.
	NotInNetwork string
	// CreateURL opens New pull request for this comparison; empty unless the viewer can write the head.
	CreateURL string
	// CreateNote says why CreateURL is empty: signed out, or no write access to the head.
	CreateNote string
	// SwapURL is the same comparison the other way round; empty when the head is this repository or can't be swapped.
	SwapURL string
}
