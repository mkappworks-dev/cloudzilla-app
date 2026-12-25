package pages

import (
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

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
	return model.PersonName(name)
}

func milestoneComplete(data view.MilestoneDetailData) bool {
	return data.Milestone.State == "open" && data.IssueOpenCount == 0 && data.PullOpenCount == 0 &&
		data.IssueClosedCount+data.PullClosedCount > 0
}
