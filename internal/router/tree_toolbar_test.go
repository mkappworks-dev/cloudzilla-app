package router_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestTreePage_ToolbarAndAddFileGating(t *testing.T) {
	e := newTransferEnv(t)
	ctx := context.Background()
	owner, reader, writer := e.account(t), e.account(t), e.account(t)
	repo, err := e.svc.Repo.Create(ctx, owner.id, owner.name, "toolbar_"+testutil.UniqueSuffix(t), "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatalf("create repo: %v", err)
	}
	author := service.GitAuthor{Name: "T", Email: "t@example.test"}
	if _, err := e.svc.Code.CommitFile(ctx, service.FullViewOf(owner.name, repo.Name), repo.DefaultBranch, "docs/guide.md", []byte("hi"), author, "add guide"); err != nil {
		t.Fatalf("commit file: %v", err)
	}
	if err := e.svc.Repo.AddCollaborator(ctx, repo, owner.id, reader.name, string(model.RoleReader)); err != nil {
		t.Fatalf("add reader: %v", err)
	}
	if err := e.svc.Repo.AddCollaborator(ctx, repo, owner.id, writer.name, string(model.RoleWriter)); err != nil {
		t.Fatalf("add writer: %v", err)
	}

	treePath := "/" + owner.name + "/" + repo.Name + "/tree/" + repo.DefaultBranch + "/docs"
	addFile := "/" + owner.name + "/" + repo.Name + "/new/" + repo.DefaultBranch + "/docs"
	for _, c := range []struct {
		name, session string
		canAdd        bool
	}{
		{"owner", owner.session, true},
		{"writer", writer.session, true},
		{"reader", reader.session, false},
		{"anonymous", "", false},
	} {
		rr := serve(e.h, browserRequest(http.MethodGet, treePath, c.session, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: GET %s = %d", c.name, treePath, rr.Code)
		}
		body := rr.Body.String()
		for _, want := range []string{`placeholder="Go to file"`, `aria-label="Clone this repository"`, "Download ZIP", ".git"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: tree toolbar lacks %q", c.name, want)
			}
		}
		if got := strings.Contains(body, `href="`+addFile+`"`); got != c.canAdd {
			t.Errorf("%s: Add file into the directory = %t, want %t", c.name, got, c.canAdd)
		}
	}
}
