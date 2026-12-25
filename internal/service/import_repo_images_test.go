package service

import (
	"bytes"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestImport_ImagesOfTheRepositoryComeFromTheClone(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := newPullProject(t, model.ImportProviderGitHub)
	repo := src.open(t)
	client := testutil.NewPushClient(t, repo)
	head := client.Commit(plumbing.NewHash(src.root), map[string]string{"docs/shot.png": string(onePixel(t))}, "shot")
	if err := packfile.UpdateObjectStorage(repo.Storer, bytes.NewReader(client.Pack())); err != nil {
		t.Fatal(err)
	}
	setRef(t, repo.Storer, "refs/pull/10/head", head)
	setRef(t, repo.Storer, "refs/heads/feat/kept", head)
	src.heads[10] = head.String()
	page := src.URL + "/octo/rocket"
	src.Set(ghRepo+"/issues/10/comments", []obj{})
	src.Set(ghRepo+"/pulls", []obj{{
		"number": 10, "title": "Shots", "state": "open", "user": ghUser(1, "octo-alice"), "created_at": day(10), "updated_at": day(10), "html_url": page + "/pull/10",
		"body": strings.Join([]string{
			"![a](" + page + "/blob/fix/deleted/docs/shot.png?raw=true)", "![b](" + page + "/raw/feat/kept/docs/shot.png)", "![c](" + page + "/blob/fix/deleted/docs/none.png?raw=true)",
		}, "\n"),
		"head": obj{"ref": "fix/deleted", "sha": head.String(), "repo": obj{"full_name": "octo/rocket"}}, "base": obj{"ref": "main", "sha": src.root, "repo": obj{"full_name": "octo/rocket"}},
	}})
	id := f.importAll(t, src.FakeSource, model.ImportProviderGitHub, func(r *ImportRequest) { r.Pulls = true })
	got := strings.Split(rows(t, f.db, `SELECT body FROM pull_requests WHERE repo_id = $1 AND number = 10`, id)[0], "\n")
	for i, want := range []string{"![a](/attachments/", "![b](/attachments/", "![c](" + page + "/blob/"} {
		if !strings.HasPrefix(got[i], want) {
			t.Errorf("line %d: %s, want %s", i, got[i], want)
		}
	}
	for _, r := range src.Requests() {
		if strings.HasSuffix(r.Path, "/shot.png") {
			t.Errorf("%s was requested", r.Path)
		}
	}
}

func TestImport_RepoFile(t *testing.T) {
	hub, lab := testImporter(t, "https://github.com/octo/rocket", "github"), testImporter(t, "https://gitlab.com/octo/rocket", "gitlab")
	for _, tc := range []struct {
		r        *recordImporter
		in, want string
	}{
		{hub, "https://github.com/octo/rocket/blob/fix/a/b.png?raw=true", "fix/a/b.png"},
		{hub, "https://github.com/octo/rocket/raw/main/b.png", "main/b.png"},
		{hub, "https://raw.githubusercontent.com/octo/rocket/main/b.png", "main/b.png"},
		{hub, "https://raw.githubusercontent.com/octo/rocket2/main/b.png", ""},
		{hub, "https://github.com/octo/other/raw/main/b.png", ""},
		{hub, "https://example.com/octo/rocket/raw/main/b.png", ""},
		{lab, "https://gitlab.com/octo/rocket/-/raw/main/b.png", "main/b.png"},
		{lab, "https://raw.githubusercontent.com/octo/rocket/main/b.png", ""},
	} {
		if got, ok := tc.r.repoFile(tc.in); got != tc.want || ok != (tc.want != "") {
			t.Errorf("%s = %q %v, want %q", tc.in, got, ok, tc.want)
		}
	}
}
