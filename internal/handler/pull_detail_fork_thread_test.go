package handler_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// A fork's head branch can share its name with a branch of the base repository, which must not be quoted in its place.
func TestPagePullDetail_ForkSuggestionQuotesTheForksLine(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	f := forkWithBranch(t, db, api, reposRoot)
	openForkPullViaAPI(t, api, f)
	code := service.NewCodeService(config.GitConfig{ReposRoot: reposRoot})
	if err := code.CreateBranch(context.Background(), service.FullViewOf(f.owner.name, f.name), "fix-x", "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := code.CommitFile(context.Background(), service.FullViewOf(f.owner.name, f.name), "fix-x", "x.txt", []byte("base branch line\n"), raceAuthor, "Add x here"); err != nil {
		t.Fatal(err)
	}
	var pullID int64
	if err := db.QueryRow(`SELECT id FROM pull_requests WHERE repo_id = $1`, f.id).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	testutil.InsertLineComment(t, db, pullID, f.id, f.owner.id, f.owner.name, "x.txt", "right", 1, "try this", "y")

	page := requestAPI(api, http.MethodGet, f.path+"/pulls/1/conversation", f.owner.token).Body.String()

	assertContains(t, page, "Suggested change")
	assertContains(t, page, ">-x</td>")
	if strings.Contains(page, "base branch line") {
		t.Error("the suggestion quotes the base repository's branch of the same name")
	}
}
