package view

import "github.com/mkappworks-dev/cloudzilla-app/internal/view/components"

type MergeQueueData struct {
	BasePage
	Owner, RepoName string
	Branch          string
	// Branches are those with a queue.
	Branches       []string
	HasQueue       bool
	AtOnce         int
	TimeoutMinutes int
	// Untested means that no Workflow on Branch runs for its queue.
	Untested            bool
	CanWrite, CanManage bool
	Rows                []MergeQueueRow
}

// MergeQueueRow is only its place when Title is empty: the viewer can't see the pull request.
type MergeQueueRow struct {
	Title string
	// Numbers are those of its pull requests, the one that was added last.
	Numbers []int
	Fork    bool
	Spot    components.QueueSpot
}

func (r MergeQueueRow) Top() int { return r.Numbers[len(r.Numbers)-1] }
