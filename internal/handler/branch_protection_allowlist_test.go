package handler_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (r editRepo) allowPush(t *testing.T, pattern string, userID int64) {
	t.Helper()
	var ruleID int64
	if err := r.db.QueryRow(`INSERT INTO branch_protections (repo_id, pattern, block_force_push, restrict_pushes) VALUES ($1, $2, FALSE, TRUE) RETURNING id`, r.id, pattern).Scan(&ruleID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, r.db, `INSERT INTO branch_protection_allowances (protection_id, kind, user_id) VALUES ($1, 'push', $2)`, ruleID, userID)
}

func TestPushAllowlist_RefusesAPushAndAWebCommitFromAnUnlistedUser(t *testing.T) {
	r := seedEditRepo(t)
	r.allowPush(t, "main", testutil.SeedUser(t, r.db, testutil.UniqueSuffix(t)))
	tip := branchHash(t, r.git, "main")

	refs := receivePack(t, r.api, r.raceRepo,
		&packp.Command{Name: mainRef, Old: tip, New: r.mainPushed},
		&packp.Command{Name: featureRef, Old: r.featureTip, New: r.featurePushed},
	)
	if got := refs[mainRef]; !strings.Contains(got, "not on the push allowlist") || !strings.Contains(got, `"main"`) {
		t.Errorf("main status = %q, want the allowlist refusal naming the rule", got)
	}
	if got := refs[featureRef]; got != "ok" {
		t.Errorf("feature status = %q, want ok", got)
	}
	assertRef(t, r.raceRepo, "main", tip)

	rr := send(t, r.api, http.MethodPost, r.owner.token, r.path+"/new/main", url.Values{"path": {"n.txt"}, "content": {"n\n"}}, false)
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "push allowlist") {
		t.Errorf("web commit = %d %.200s, want 422 naming the allowlist", rr.Code, rr.Body.String())
	}
}

func TestPushAllowlist_LetsAListedPusherThrough(t *testing.T) {
	r := seedEditRepo(t)
	r.allowPush(t, "main", r.owner.id)
	tip := branchHash(t, r.git, "main")

	refs := receivePack(t, r.api, r.raceRepo, &packp.Command{Name: mainRef, Old: tip, New: r.mainPushed})
	if got := refs[mainRef]; got != "ok" {
		t.Errorf("main status = %q, want ok for the listed pusher", got)
	}
}

func TestSignedCommits_BranchCreateFromAnUnsignedCommitIsRefused(t *testing.T) {
	r := seedEditRepo(t)
	testutil.Exec(t, r.db, `INSERT INTO branch_protections (repo_id, pattern, block_force_push, require_signed_commits) VALUES ($1, 'release*', FALSE, TRUE)`, r.id)
	branches := "/api/v1/repos/" + r.owner.name + "/" + r.name + "/branches"

	rr := send(t, r.api, http.MethodPost, r.owner.token, branches, url.Values{"name": {"release-1"}, "from": {"feature"}}, false)
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "not verified") {
		t.Fatalf("create from an unsigned commit = %d %.300s, want 422 naming the commit", rr.Code, rr.Body.String())
	}
	if h := r.code.RefHash(context.Background(), service.FullViewOf(r.owner.name, r.name), "refs/heads/release-1"); h != "" {
		t.Errorf("release-1 was created at %s", h)
	}
	rr = send(t, r.api, http.MethodPost, r.owner.token, branches, url.Values{"name": {"topic"}, "from": {"feature"}}, false)
	if rr.Code != http.StatusCreated {
		t.Errorf("unprotected branch = %d %.200s, want 201", rr.Code, rr.Body.String())
	}
}
