package view

import (
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type MilestonesData struct {
	BasePage
	Repo             model.Repository
	Owner            string
	RepoName         string
	OpenMilestones   []model.Milestone
	ClosedMilestones []model.Milestone
	CanWrite         bool
}

type MilestoneNewData struct {
	BasePage
	Repo        model.Repository
	Owner       string
	RepoName    string
	CanWrite    bool
	Error       string
	Title       string
	Description string
	DueDate     string
}

type MilestoneSidebarFragData struct {
	Owner         string
	RepoName      string
	ItemNumber    int
	IsPull        bool
	Current       *model.Milestone
	AllMilestones []model.Milestone
	CanWrite      bool
}

type MilestoneDetailData struct {
	BasePage
	Repo      model.Repository
	Owner     string
	RepoName  string
	Milestone model.Milestone
	CanWrite  bool

	Tab   string
	State string
	Page  int

	Issues []model.Issue
	Pulls  []model.PullRequest

	IssueOpenCount   int
	IssueClosedCount int
	PullOpenCount    int
	PullClosedCount  int

	TotalCount int
	TotalPages int
	PerPage    int

	DescriptionHTML string
	Editing         bool
}

type MilestoneBodyCardData struct {
	Owner           string
	RepoName        string
	Number          int
	Description     string
	DescriptionHTML string
	CanWrite        bool
	Editing         bool
}
