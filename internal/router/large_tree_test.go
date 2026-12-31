package router_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// Ten folders in each of ten folders and so on, over the limits for one page.
func addLargeBranch(t *testing.T, git *gogit.Repository, name string, main plumbing.Hash) plumbing.Hash {
	t.Helper()
	put := func(o object.Object) plumbing.Hash {
		enc := git.Storer.NewEncodedObject()
		if err := o.Encode(enc); err != nil {
			t.Fatal(err)
		}
		h, err := git.Storer.SetEncodedObject(enc)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	parent, err := git.CommitObject(main)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := parent.Tree()
	if err != nil {
		t.Fatal(err)
	}
	h := put(&object.Tree{Entries: []object.TreeEntry{{Name: name, Mode: filemode.Dir, Hash: tree.Hash}}})
	for range 8 {
		next := &object.Tree{}
		for _, name := range strings.Split("abcdefghij", "") {
			next.Entries = append(next.Entries, object.TreeEntry{Name: name, Mode: filemode.Dir, Hash: h})
		}
		h = put(next)
	}
	c := put(&object.Commit{Author: parent.Author, Committer: parent.Committer, Message: "Add the generated folders", TreeHash: h, ParentHashes: []plumbing.Hash{main}})
	if err := git.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(name), c)); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPagesOfATreeThatIsTooLarge(t *testing.T) {
	h, svc, db := newVerificationRouter(t, config.SMTPConfig{})
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	owner := "testuser_" + suffix
	repo, err := svc.Repo.Create(context.Background(), ownerID, owner, "src", "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	pulls := map[string]string{}
	var git *gogit.Repository
	keep := func(g *gogit.Repository, _, _ plumbing.Hash) error { git = g; return nil }
	author := service.GitAuthor{Name: "Tester", Email: "tester@example.com"}
	main, err := svc.Code.CommitFile(context.Background(), service.FullView(repo), "main", "a.txt", []byte("a\n"), author, "Add a", keep)
	if err != nil {
		t.Fatal(err)
	}
	large := addLargeBranch(t, git, "large", main.New)
	addLargeBranch(t, git, "other", main.New)
	for head, base := range map[string]string{"large": "main", "other": "large"} {
		pull, err := svc.Pull.Create(context.Background(), owner, "src", ownerID, head, "", head, base, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		pulls[head] = fmt.Sprintf("/pulls/%d", pull.Number)
	}
	for path, want := range map[string]struct {
		code int
		text string
	}{
		"/commit/" + large.String():            {http.StatusOK, "This commit changes too many files to show here"},
		"/compare/main...large":                {http.StatusOK, "too many"},
		pulls["other"]:                         {http.StatusOK, "The branches hold too many files and folders to merge here"},
		pulls["large"] + "/files":              {http.StatusOK, "This pull request changes too many files to show here"},
		"/tree/large":                          {http.StatusOK, "are searched"},
		"/archive/large.zip":                   {http.StatusRequestEntityTooLarge, "too many files and folders to download"},
		"/commit/" + large.String() + ".patch": {http.StatusRequestEntityTooLarge, "too large"},
	} {
		rr := serve(h, httptest.NewRequest(http.MethodGet, "/"+owner+"/src"+path, nil))
		if rr.Code != want.code || !strings.Contains(rr.Body.String(), want.text) {
			t.Errorf("%s: %d without %q", path, rr.Code, want.text)
		}
		if cd := rr.Header().Get("Content-Disposition"); rr.Code != http.StatusOK && cd != "" {
			t.Errorf("%s: Content-Disposition = %q on an error", path, cd)
		}
	}
}
