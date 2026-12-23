package fragments

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestPullChrome_AddCommentOnEveryTab(t *testing.T) {
	pull := &model.PullRequest{Number: 4, State: model.PRStateOpen}
	signedIn := view.BasePage{CurrentUser: &middleware.Claims{UserID: 1, Username: "ada"}}
	for _, tab := range []string{"overview", "conversation", "commits", "checks", "files"} {
		out := renderChrome(t, PullChromeData{Base: signedIn, Pull: pull, Active: tab})
		for _, want := range []string{
			`data-popdown-open="comment-panel"`, `aria-expanded="false"`, `id="comment-panel"`,
			`data-draft-path="/o/r/pulls/4/conversation"`, `href="/o/r/pulls/4/conversation#new-comment"`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: missing %q", tab, want)
			}
		}
		if got := strings.Contains(out, `hx-target="#conv-open-list"`); got != (tab == "conversation") {
			t.Errorf("%s: adds the card to the page = %v", tab, got)
		}
	}
	if out := renderChrome(t, PullChromeData{Pull: pull, Active: "overview"}); strings.Contains(out, "comment-panel") {
		t.Error("a signed-out viewer has the comment box")
	}
}
