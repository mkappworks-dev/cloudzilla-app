package pages

import (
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

func milestoneSummary(m *model.Milestone) string {
	if m == nil {
		return "No milestone"
	}
	return m.Title
}

// issueMetaSummary is the phone summary line of an issue's sidebar. It is drawn with the page, so a sidebar edit made
// on the page shows in it after the next load.
func issueMetaSummary(data view.IssueDetailData) string {
	priority := "No priority"
	if data.Issue.Priority != nil && *data.Issue.Priority != "" {
		priority = *data.Issue.Priority
	}
	return components.MetaSummary(
		components.MetaNames(userNames(data.Assignees), "No assignees"),
		components.MetaNames(labelNames(data.Labels), "No labels"),
		priority,
		milestoneSummary(data.Milestone),
	)
}

func pullMetaSummary(data view.PullDetailData) string {
	var reviewers []string
	for _, r := range reviewersList(data.Reviews) {
		reviewers = append(reviewers, r.AuthorName)
	}
	for _, t := range data.TeamRequests {
		reviewers = append(reviewers, data.Owner+"/"+t.Slug)
	}
	return components.MetaSummary(
		components.MetaNames(reviewers, "No reviewers"),
		components.MetaNames(userNames(data.Assignees), "No assignees"),
		components.MetaNames(labelNames(data.Labels), "No labels"),
		milestoneSummary(data.Milestone),
	)
}

func discussionMetaSummary(data view.DiscussionDetailData) string {
	return components.MetaSummary(data.Category.Name, components.MetaNames(labelNames(data.Labels), "No labels"))
}
