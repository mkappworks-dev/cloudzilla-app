package components

import (
	"bytes"
	"context"
	"html"
	"strings"
	"testing"
)

func renderReviewDialog(t *testing.T, d ReviewDialogData) string {
	t.Helper()
	var buf bytes.Buffer
	if err := ReviewDialog(d).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	return buf.String()
}

func TestReviewDialog_AuthorCanOnlyComment(t *testing.T) {
	out := renderReviewDialog(t, ReviewDialogData{ReviewsURL: "/api/repos/o/r/pulls/3/reviews", Number: 3, BaseBranch: "main", IsAuthor: true, PullOpen: true})
	if n := strings.Count(out, "disabled"); n < 2 {
		t.Errorf("want the Approve and Request changes radios disabled, found %d disabled attributes", n)
	}
	if !strings.Contains(out, "you can only comment on it") {
		t.Error("missing the line explaining why the author can only comment")
	}
}

func TestReviewDialog_ReviewerGetsAllThreeVerdicts(t *testing.T) {
	out := renderReviewDialog(t, ReviewDialogData{ReviewsURL: "/api/repos/o/r/pulls/3/reviews", Number: 3, BaseBranch: "main", PullOpen: true})
	for _, v := range []string{`value="commented"`, `value="approved"`, `value="changes_requested"`} {
		if !strings.Contains(out, v) {
			t.Errorf("missing radio %s", v)
		}
	}
	if strings.Contains(out, " disabled ") {
		t.Error("a reviewer's radio is disabled")
	}
	if !strings.Contains(out, `hx-post="/api/repos/o/r/pulls/3/reviews"`) || !strings.Contains(out, "location.reload()") {
		t.Error("form must post to the reviews endpoint and reload the page")
	}
	if !strings.Contains(html.UnescapeString(out), `:required="state === 'changes_requested' || (state === 'commented' && pending === 0)"`) {
		t.Errorf("a summary is required for Request changes, and for Comment only with nothing pending: %s", out)
	}
	if strings.Contains(out, "Discard pending review") {
		t.Error("nothing pending, so no Discard")
	}
}

func TestReviewDialog_PendingReviewFinishesAndOffersDiscard(t *testing.T) {
	out := renderReviewDialog(t, ReviewDialogData{ReviewsURL: "/r", Number: 3, BaseBranch: "main", PullOpen: true, PendingCount: 2, DiscardURL: "/r/pending"})
	for _, want := range []string{"Finish your review", "2 pending comments", `hx-delete="/r/pending"`, "Discard pending review"} {
		if !strings.Contains(out, want) {
			t.Errorf("dialog lacks %q", want)
		}
	}
}

func TestReviewDialog_ClosedPullRequestOnlyComments(t *testing.T) {
	out := renderReviewDialog(t, ReviewDialogData{ReviewsURL: "/r", Number: 3, BaseBranch: "main", PullOpen: false})
	if strings.Count(out, " disabled class=") != 2 {
		t.Errorf("Approve and Request changes must be disabled on a closed pull request: %s", out)
	}
}

func TestReviewDialog_SummaryRuleShowsOnlyAfterARejectedSubmit(t *testing.T) {
	out := html.UnescapeString(renderReviewDialog(t, ReviewDialogData{ReviewsURL: "/r", Number: 3, BaseBranch: "main", PullOpen: true}))
	for _, want := range []string{
		`x-on:invalid.capture.prevent="rejected = true; $event.target.focus()"`,
		`:aria-invalid="rejected ? 'true' : null"`,
		`x-show="rejected || (state === 'commented' && pending > 0)"`,
		`:class="rejected ? 'text-destructive' : 'text-muted-foreground'"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q: %s", want, out)
		}
	}
	if strings.Contains(out, "optional when you approve") {
		t.Error("Approve shows no hint")
	}
}
