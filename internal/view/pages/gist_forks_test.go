package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestGistDetail_ForksReadAsText(t *testing.T) {
	data := view.GistDetailData{Gist: model.Gist{ID: "abc123"}, IsOwner: true, Social: model.GistSocial{Forks: 0}}
	data.CurrentUser = &middleware.Claims{Username: "ada"}
	out := render(t, pages.GistDetail(data))
	if !strings.Contains(out, "0 forks") || strings.Contains(out, "/fork\"") {
		t.Error("the owner sees the fork count as text, with no Fork control")
	}
	data.IsOwner = false
	if out := render(t, pages.GistDetail(data)); !strings.Contains(out, `hx-post="/api/v1/gists/abc123/fork"`) {
		t.Error("another user is offered Fork")
	}
}
