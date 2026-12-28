package view

import (
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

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

	Preview *PullCompareData
	// Unavailable is the one answer for a head the viewer can't read, a head that doesn't exist and a missing branch.
	Unavailable bool
	// NotInNetwork is the readable repository ("owner/name") that is not a fork of this one, empty otherwise.
	NotInNetwork string
	CreateURL    string
	CreateNote   string
	// Set beside a note that signing in may answer.
	CreateSignInURL string
	SwapURL         string
}
