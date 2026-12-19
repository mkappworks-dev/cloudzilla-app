package fragments

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestIssueEdit_OneFormOwnsSaveAndCancelForTitleAndBody(t *testing.T) {
	var title, card bytes.Buffer
	if err := IssueTitleSection("o", "r", 7, "A title", true, true, false, "").Render(context.Background(), &title); err != nil {
		t.Fatal(err)
	}
	if err := IssueBodyCard(view.IssueBodyCardData{Owner: "o", RepoName: "r", IssueNumber: 7, AuthorName: "a", Body: "b", CanWrite: true, Editing: true}).Render(context.Background(), &card); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(title.String(), `form="`+IssueEditFormID+`"`) {
		t.Errorf("the title input should join the body card's form: %s", title.String())
	}
	if strings.Contains(title.String(), "<form") || strings.Contains(title.String(), "Save") || strings.Contains(title.String(), "Cancel") {
		t.Errorf("the title editor must not carry its own form, Save or Cancel: %s", title.String())
	}
	if n := strings.Count(card.String(), `type="submit"`); n != 1 {
		t.Errorf("want one Save, got %d", n)
	}
	for _, want := range []string{`id="` + IssueEditFormID + `"`, `/issues/7/edit`, `id="issue-edit-error"`, "Cancel"} {
		if !strings.Contains(card.String(), want) {
			t.Errorf("body card form is missing %q", want)
		}
	}
}

func TestIssueTitleSection_ErrorMarksTheInputAndSitsUnderIt(t *testing.T) {
	var out bytes.Buffer
	if err := IssueTitleSection("o", "r", 7, "", true, true, false, "Title is required.").Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{`aria-invalid="true"`, `aria-describedby="issue-title-input-error"`, `id="issue-title-input-error"`, `for="issue-title-input"`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q: %s", want, got)
		}
	}
	if strings.Index(got, "<input") > strings.Index(got, "Title is required.") {
		t.Errorf("the error should follow the input: %s", got)
	}
}

func TestIssueBodyCard_EditorHasTheCommentComposerToolbar(t *testing.T) {
	var card bytes.Buffer
	if err := IssueBodyCard(view.IssueBodyCardData{Owner: "o", RepoName: "r", IssueNumber: 7, AuthorName: "a", Body: "b", CanWrite: true, Editing: true}).Render(context.Background(), &card); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`data-md-editor`, `data-md-action="quote"`, `data-md-action="task"`, `data-saved-replies`} {
		if !strings.Contains(card.String(), want) {
			t.Errorf("description editor is missing %q", want)
		}
	}
}

func TestIssueTitleSection_NumberStaysWithTheTitleAndEditMarksRequired(t *testing.T) {
	var shown, edit bytes.Buffer
	if err := IssueTitleSection("o", "r", 7, "A title", true, false, false, "").Render(context.Background(), &shown); err != nil {
		t.Fatal(err)
	}
	if err := IssueTitleSection("o", "r", 7, "A title", true, true, false, "").Render(context.Background(), &edit); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(shown.String(), "A title\u00a0<span") {
		t.Errorf("the number should follow the title after a no-break space: %s", shown.String())
	}
	if strings.Contains(shown.String(), "flex-wrap") {
		t.Errorf("a wrapping flex row puts the number on a line of its own: %s", shown.String())
	}
	if !strings.Contains(edit.String(), `text-destructive ml-0.5`) {
		t.Errorf("the title label should carry the required marker: %s", edit.String())
	}
}
