package pages

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func activityText(t *testing.T, items ...view.ActivityItem) string {
	t.Helper()
	html := renderHTML(t, pullActivity(view.PullDetailData{
		Owner: "o", RepoName: "r", Pull: model.PullRequest{Number: 5}, Activity: items,
		AllLabels: []model.Label{{Name: "bug", Color: "#d73a4a"}},
	}))
	list := html[strings.Index(html, "<ol"):strings.Index(html, "</ol>")]
	return strings.Join(strings.Fields(tags.ReplaceAllString(list, " ")), " ")
}

func TestPullActivity_ReviewLines(t *testing.T) {
	review := func(state model.PRReviewState, summary bool, started int) view.ActivityItem {
		it := view.ActivityItem{Kind: view.ActivityReview, Actor: "bo", State: state, Summary: summary, Started: started}
		if summary || started > 0 {
			it.Anchor = "comment-1"
		}
		return it
	}
	for want, it := range map[string]view.ActivityItem{
		"bo requested changes and started 3 conversations : read the review": review(model.PRReviewChangesRequested, true, 3),
		"bo reviewed the changes and started 1 conversation":                 review(model.PRReviewCommented, false, 1),
		"bo approved the changes : read the review":                          review(model.PRReviewApproved, true, 0),
		"bo Approved": review(model.PRReviewApproved, false, 0),
		"bo reviewed the changes and replied to a conversation": {Kind: view.ActivityReview, Actor: "bo", Anchor: "thread-1", State: model.PRReviewCommented},
		"ada dismissed the review by bo : reworked":             {Kind: view.ActivityDismissal, Actor: "ada", Reviewer: "bo", Reason: "reworked"},
	} {
		if got := strings.ReplaceAll(activityText(t, it), " :", ":"); !strings.HasPrefix(got, strings.ReplaceAll(want, " :", ":")) {
			t.Errorf("line = %q, want %q", got, want)
		}
	}
}

func TestPullActivity_EveryEventTypeHasItsOwnWords(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "../../model/pull_event.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	types := 0
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || !strings.HasPrefix(spec.Names[0].Name, "PullEvent") {
			return true
		}
		types++
		event, _ := strconv.Unquote(spec.Values[0].(*ast.BasicLit).Value)
		got := activityText(t, view.ActivityItem{Kind: view.ActivityEvent, Event: model.PullEvent{Type: event, ActorName: "ada", Detail: "x"}})
		if strings.Contains(got, "updated this") || len(strings.Fields(got)) < 3 {
			t.Errorf("%s reads %q", event, got)
		}
		return true
	})
	if types < 19 {
		t.Errorf("found %d event types", types)
	}
}
