package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestIssueDetail_PhoneOrderIsBodyThenSummaryThenTimeline(t *testing.T) {
	p1 := "P1"
	out := renderHTML(t, IssueDetail(view.IssueDetailData{
		Owner: "o", RepoName: "r",
		Issue:     model.Issue{Number: 1, Title: "t", State: "open", AuthorName: "a", CreatedAt: time.Now(), Priority: &p1},
		Assignees: []model.User{{Username: "ada"}, {Username: "bo"}, {Username: "cy"}},
		Labels:    []model.Label{{Name: "bug"}},
	}))
	body, details, timeline := strings.Index(out, `id="issue-body-card"`), strings.Index(out, "<details"), strings.Index(out, `id="comments"`)
	if body < 0 || details < body || timeline < details {
		t.Fatalf("want body card, then the metadata disclosure, then the timeline: %d %d %d", body, details, timeline)
	}
	if !strings.Contains(out, "ada, bo +1 · bug · P1 · No milestone") {
		t.Errorf("summary line missing or wrong:\n%s", out[details:timeline])
	}
	if !strings.Contains(out[details:timeline], `aria-label="Issue metadata"`) {
		t.Error("the sidebar is not inside the disclosure")
	}
}

func TestIssueNew_TitleComesBeforeTheMetadataSummary(t *testing.T) {
	out := renderHTML(t, IssueNew(view.IssueNewData{Owner: "o", RepoName: "r", ShowForm: true, CanWrite: true}))
	title, details, body := strings.Index(out, `id="title"`), strings.Index(out, "<details"), strings.Index(out, `for="body"`)
	if title < 0 || details < title || body < details {
		t.Fatalf("want Title, then the summary, then Description: %d %d %d", title, details, body)
	}
	if !strings.Contains(out, "No assignees · No labels · No priority · No milestone") {
		t.Error("the no-JavaScript summary line is missing")
	}
}
