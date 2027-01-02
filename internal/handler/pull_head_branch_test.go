package handler_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
)

func TestCreatePull_HeadAndBaseMustBeBranches(t *testing.T) {
	f := openForkedPull(t)
	copied, err := f.git.Reference("refs/pull/1/head", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.git.Storer.SetReference(plumbing.NewHashReference("refs/tags/v1", copied.Hash())); err != nil {
		t.Fatal(err)
	}
	reader := seedSignedInUser(t, f.db)
	const noHead, noBase = "the head branch can't be read from the head repository", "the base branch doesn't exist"

	for _, name := range []string{"refs/pull/1/head", copied.Hash().String(), "v1", "refs/heads/main", "missing"} {
		for body, want := range map[string]string{
			`{"title":"x","head_branch":"` + name + `","base_branch":"main"}`:                                  noHead,
			`{"title":"x","head_branch":"` + name + `","base_branch":"main","head_repo":"` + f.path[1:] + `"}`: noHead,
			`{"title":"x","head_branch":"main","base_branch":"` + name + `"}`:                                  noBase,
		} {
			rr := requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls", reader.token, body)
			if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), want) {
				t.Errorf("%s = %d %s", body, rr.Code, rr.Body)
			}
		}

		if rr := postForm(t, f.api, reader.token, f.path+"/pulls/new", url.Values{"title": {"x"}, "head_branch": {name}, "base_branch": {"main"}}); rr.Code != http.StatusOK {
			t.Errorf("form with %s = %d, want the form again", name, rr.Code)
		}
	}
	if rr := requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls", f.forker.token,
		`{"title":"x","head_branch":"refs/x","base_branch":"main","head_repo":"`+f.forkRepo+`"}`); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("a fork's = %d %s", rr.Code, rr.Body)
	}
	var n int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM pull_requests WHERE repo_id = $1`, f.id).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d pull requests, %v; want the fork's only", n, err)
	}
}
