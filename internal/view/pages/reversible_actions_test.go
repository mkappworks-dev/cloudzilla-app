package pages_test

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

const (
	filledRed   = "bg-destructive-fill"
	filledGreen = "bg-success-fill"
)

// buttonTag returns the opening tag of the first <button> that satisfies match.
func buttonTag(t *testing.T, out string, match func(tag string) bool) string {
	t.Helper()
	for _, tag := range regexp.MustCompile(`<button[^>]*>`).FindAllString(out, -1) {
		if match(tag) {
			return tag
		}
	}
	t.Fatalf("no matching button in output")
	return ""
}

func TestCloseIssue_IsReversibleSoItIsNotRed(t *testing.T) {
	out := render(t, pages.IssueDetail(view.IssueDetailData{
		BasePage: view.BasePage{CurrentUser: &middleware.Claims{UserID: 1, Username: "alice"}},
		Owner:    "o", RepoName: "r", CanWrite: true, CanManage: true,
		Issue: model.Issue{Number: 1, Title: "t", State: "open", AuthorName: "alice", CreatedAt: time.Now()},
	}))
	trigger := buttonTag(t, out, func(tag string) bool { return strings.Contains(tag, "close-issue-dialog") })
	if strings.Contains(trigger, "destructive") {
		t.Errorf("Close issue trigger is red: %s", trigger)
	}
	confirm := regexp.MustCompile(`(?s)<dialog id="close-issue-dialog".*?</dialog>`).FindString(out)
	if confirm == "" || strings.Contains(confirm, filledRed) {
		t.Errorf("the Close issue dialog's confirm should not be filled red: %s", confirm)
	}
}

func TestClosePull_IsReversibleSoItIsNotRed(t *testing.T) {
	out := render(t, pages.PullDetail(view.PullDetailData{
		BasePage: view.BasePage{CurrentUser: &middleware.Claims{UserID: 1, Username: "alice"}},
		Owner:    "o", RepoName: "r", CanWrite: true,
		Pull: model.PullRequest{Number: 1, Title: "t", State: model.PRStateOpen, AuthorName: "alice", CreatedAt: time.Now()},
	}))
	confirm := regexp.MustCompile(`(?s)<dialog id="close-pull-dialog".*?</dialog>`).FindString(out)
	if confirm == "" || strings.Contains(confirm, filledRed) || !strings.Contains(confirm, "bg-primary") {
		t.Errorf("the Close pull request dialog's confirm should be primary, like Close issue: %s", confirm)
	}
}

func TestMakeSuperadmin_IsOutlinedDestructiveNotFilled(t *testing.T) {
	out := render(t, pages.AdminUser(view.AdminUserData{
		BasePage: view.BasePage{CurrentUser: &middleware.Claims{UserID: 1, Username: "alice"}},
		Detail:   service.AdminUserDetail{User: model.User{ID: 2, Username: "bob"}},
	}))
	tag := buttonTag(t, out, func(tag string) bool { return strings.Contains(tag, `data-confirm-label="Make superadmin"`) })
	if strings.Contains(tag, filledRed) || !strings.Contains(tag, "border-destructive/40") {
		t.Errorf("Make superadmin should be the destructive outline variant: %s", tag)
	}
}

func TestMarkAsAnswer_IsQuiet(t *testing.T) {
	reply := view.RenderedDiscussionReply{
		DiscussionReply: model.DiscussionReply{ID: 7, AuthorName: "daisy", Body: "ok", CreatedAt: time.Now()},
		BodyHTML:        "<p>ok</p>",
	}
	out := renderReplyFragment(t, reply, 1, true)
	i := strings.Index(out, "Mark as answer")
	if i < 0 {
		t.Fatalf("no Mark as answer button")
	}
	tag := out[strings.LastIndex(out[:i], "<button"):i]
	if strings.Contains(tag, filledGreen) {
		t.Errorf("Mark as answer is a filled green button: %s", tag)
	}
}
