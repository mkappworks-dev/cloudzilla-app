package fragments

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestWebhooksList_PullRequestReviewCheckboxFollowsTheHooksEvents(t *testing.T) {
	render := func(events string) string {
		t.Helper()
		var sb strings.Builder
		data := view.WebhooksFragData{Owner: "o", RepoName: "r", CanManage: true, Webhooks: []model.Webhook{{ID: 1, URL: "https://x.test/h", Events: events}}}
		if err := WebhooksList(data).Render(context.Background(), &sb); err != nil {
			t.Fatalf("render: %v", err)
		}
		return sb.String()
	}
	const off = `<input type="checkbox" name="pull_request_review" value="1" class="`
	const on = `<input type="checkbox" name="pull_request_review" value="1" checked`
	if html := render("push,issues,pull_request"); !strings.Contains(html, off) || strings.Contains(html, on) {
		t.Error("a hook without the event must show its checkbox unchecked")
	}
	if html := render("push,pull_request_review"); !strings.Contains(html, on) {
		t.Error("a hook with the event must show its checkbox checked")
	}
}
