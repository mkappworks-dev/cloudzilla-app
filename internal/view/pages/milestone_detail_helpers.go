package pages

import "github.com/mkappworks-dev/cloudzilla-app/internal/view"

func milestoneStateCount(data view.MilestoneDetailData, state string) int {
	if data.Tab == "pulls" {
		if state == "closed" {
			return data.PullClosedCount
		}
		return data.PullOpenCount
	}
	if state == "closed" {
		return data.IssueClosedCount
	}
	return data.IssueOpenCount
}

func milestoneAuthor(name string) string {
	if name == "" {
		return "unknown"
	}
	return name
}

// milestoneComplete is an open milestone whose issues and pull requests are all closed: it is ready to close.
func milestoneComplete(data view.MilestoneDetailData) bool {
	return data.Milestone.State == "open" && data.IssueOpenCount == 0 && data.PullOpenCount == 0 &&
		data.IssueClosedCount+data.PullClosedCount > 0
}
