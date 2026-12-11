package fragments_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

func TestMarkdownEditor_HasASavedRepliesButton(t *testing.T) {
	var sb strings.Builder
	if err := components.MarkdownEditor("body", "body", "", "Comment", 5).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`data-saved-replies-toggle`, `aria-label="Insert a saved reply"`, `data-saved-replies-menu hidden`} {
		if !strings.Contains(sb.String(), want) {
			t.Errorf("editor missing %q", want)
		}
	}
}

func TestSavedRepliesPicker_InsertsBodiesAndLinksToSettingsWhenEmpty(t *testing.T) {
	var sb strings.Builder
	data := view.SavedRepliesPickerFragData{Replies: []model.SavedReply{{ID: 1, Title: "Thanks", Body: "Thanks for the <PR>!"}}}
	if err := fragments.SavedRepliesPicker(data).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sb.String(), `data-saved-reply-body="Thanks for the &lt;PR&gt;!"`) {
		t.Errorf("picker does not carry the escaped body:\n%s", sb.String())
	}
	if strings.Contains(sb.String(), `id="`) {
		t.Error("the picker renders an id, which repeats when a page has several editors")
	}

	sb.Reset()
	if err := fragments.SavedRepliesPicker(view.SavedRepliesPickerFragData{}).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sb.String(), `href="/settings#saved-replies"`) || !strings.Contains(sb.String(), "No saved replies yet") {
		t.Errorf("empty picker:\n%s", sb.String())
	}
}
