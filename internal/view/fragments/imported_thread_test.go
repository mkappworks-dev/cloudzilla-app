package fragments

import (
	"bytes"
	"context"
	"regexp"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestLineThread_OutsidePeopleShareNoAuthorBadge(t *testing.T) {
	const ghost = 9
	alice, bob := model.ImportedName("alice", "h.test"), model.ImportedName("bob", "h.test")
	var comments []view.RenderedLineComment
	for i, name := range []string{alice, bob} {
		comments = append(comments, view.RenderedLineComment{PullLineComment: model.PullLineComment{ID: int64(i + 1), AuthorID: ghost, AuthorName: name, ImportedAuthor: name}})
	}
	var buf bytes.Buffer
	err := LineThread(view.ThreadFragData{
		PullAuthorID: ghost, PullAuthorName: alice, Thread: view.RenderedThread{Comments: comments},
	}).Render(context.Background(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(regexp.MustCompile(`>\s*Author\s*</span>`).FindAll(buf.Bytes(), -1)); n != 1 {
		t.Errorf("%d Author badges, want alice's only: %s", n, buf.String())
	}
}
