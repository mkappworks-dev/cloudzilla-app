package pages

import (
	"slices"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

func userNames(users []model.User) []string {
	out := make([]string, len(users))
	for i, u := range users {
		out[i] = u.Username
	}
	return out
}

func labelNames(labels []model.Label) []string {
	out := make([]string, len(labels))
	for i, l := range labels {
		out[i] = l.Name
	}
	return out
}

func milestoneSummary(m *model.Milestone) components.MetaGroup {
	if m == nil {
		return components.MetaGroup{Empty: "No milestone"}
	}
	return components.MetaGroup{Value: m.Title}
}

// Drawn with the page, so a sidebar edit made on the page shows in it after the next load.
func issueMetaSummary(data view.IssueDetailData) string {
	priority := components.MetaGroup{Empty: "No priority"}
	if data.Issue.Priority != nil {
		priority.Value = *data.Issue.Priority
	}
	return components.MetaSummary(
		components.MetaGroup{Value: components.MetaNames(userNames(data.Assignees)), Empty: "No assignees"},
		components.MetaGroup{Value: components.MetaNames(labelNames(data.Labels)), Empty: "No labels"},
		priority,
		milestoneSummary(data.Milestone),
	)
}

func pullMetaSummary(data view.PullDetailData) string {
	groups := []components.MetaGroup{
		{Value: components.MetaNames(reviewerNames(data)), Empty: "No reviewers"},
		{Value: components.MetaNames(userNames(data.Assignees)), Empty: "No assignees"},
		{Value: components.MetaNames(labelNames(data.Labels)), Empty: "No labels"},
		milestoneSummary(data.Milestone),
	}
	if data.Stack != nil {
		groups = slices.Insert(groups, 0, components.MetaGroup{Value: data.Stack.Summary()})
	}
	return components.MetaSummary(groups...)
}

func discussionMetaSummary(data view.DiscussionDetailData) string {
	return components.MetaSummary(components.MetaGroup{Value: data.Category.Name}, components.MetaGroup{Value: components.MetaNames(labelNames(data.Labels)), Empty: "No labels"})
}

func conversationMetaSummary(data view.PullDetailData) string {
	return components.MetaSummary(
		components.MetaGroup{Value: components.MetaNames(reviewerNames(data)), Empty: "No reviewers"},
		components.MetaGroup{Value: components.Count(len(data.Participants), "participant", "participants")},
	)
}

func reviewerNames(data view.PullDetailData) []string {
	var reviewers []string
	for _, r := range reviewersList(&data.Pull, data.Reviews) {
		reviewers = append(reviewers, model.PersonName(r.AuthorName))
	}
	for _, t := range data.TeamRequests {
		reviewers = append(reviewers, data.Owner+"/"+t.Slug)
	}
	return reviewers
}
