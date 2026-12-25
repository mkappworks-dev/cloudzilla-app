package handler_test

import (
	"net/http"
	"testing"
)

func TestPullPage_MergeBoxNamesTheChecksThatHoldItBack(t *testing.T) {
	f := newStackFixture(t)
	f.protect(t, "main", `require_status_checks = '{ci/lint,ci/scan,ci/test}'`)
	for _, body := range []string{
		`{"state":"success","context":"ci/lint"}`,
		`{"state":"failure","context":"ci/test","description":"Failed after 2m","target_url":"https://ci.example/9"}`,
	} {
		path := "/api/v1/repos" + f.path + "/statuses/" + branchHash(t, f.git, "a").String()
		if rr := requestAPIBody(f.api, http.MethodPost, path, f.owner.token, body); rr.Code != http.StatusCreated {
			t.Fatalf("status: %d %s", rr.Code, rr.Body)
		}
	}
	html := f.page(t, "/pulls/1")
	wantOn(t, "box", html, "1 of 3 required checks passed</a>", `href="https://ci.example/9"`, ">ci/test</a>", "Failed after 2m", ">ci/scan</a>", "Not reported yet")
	wantNotOn(t, "box", html, ">ci/lint</a>")
}

func TestPullPage_MergeBoxLinksUnverifiedCommits(t *testing.T) {
	f := newStackFixture(t)
	f.protect(t, "main", `require_signed_commits = true`)
	sha := branchHash(t, f.git, "a").String()
	wantOn(t, "one commit", f.page(t, "/pulls/1"), `href="`+f.path+`/commit/`+sha+`"`, ">"+sha[:7]+"</a> is not verified")

	f.commit(t, "a", "a2.txt", "a2\n")
	wantOn(t, "two commits", f.page(t, "/pulls/1"), ">2 commits</a> are not verified")
}

func TestPullPage_ArmedSquashNamesTheMissingSigningKey(t *testing.T) {
	f := newStackFixture(t)
	f.protect(t, "main", `require_signed_commits = true`)
	const noKey = "No instance signing key"
	wantNotOn(t, "a fast-forward needs no key", f.page(t, "/pulls/1"), noKey)
	if code, body := f.patch(1, `{"auto_merge":"enable","auto_merge_strategy":"squash"}`); code >= 300 {
		t.Fatalf("arm: %d %s", code, body)
	}
	wantOn(t, "armed squash", f.page(t, "/pulls/1"), noKey, "Will merge after 2 more branch requirements")
}
