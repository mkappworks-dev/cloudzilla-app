package handler_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const (
	tagV1 = plumbing.ReferenceName("refs/tags/v1")
	tagV2 = plumbing.ReferenceName("refs/tags/v2")

	tagCreateRefusal = `tag protected by rule "v*": you may not create it`
	tagFrozenRefusal = `tag protected by rule "v*": it can't be moved or deleted`
	tagMoveRefusal   = `tag protected by rule "v*": you may not move or delete it`
)

func (r editRepo) protectTags(t *testing.T, pattern, set string) (ruleID int64) {
	t.Helper()
	if err := r.db.QueryRow(`INSERT INTO tag_protections (repo_id, pattern) VALUES ($1, $2) RETURNING id`, r.id, pattern).Scan(&ruleID); err != nil {
		t.Fatal(err)
	}
	if set != "" {
		testutil.Exec(t, r.db, `UPDATE tag_protections SET `+set+` WHERE id = $1`, ruleID)
	}
	return ruleID
}

func (r editRepo) allowTag(t *testing.T, ruleID int64, kind string, userID int64) {
	t.Helper()
	testutil.Exec(t, r.db, `INSERT INTO tag_protection_allowances (protection_id, kind, user_id) VALUES ($1, $2, $3)`, ruleID, kind, userID)
}

func (r editRepo) tag(t *testing.T, name plumbing.ReferenceName) plumbing.Hash {
	t.Helper()
	ref, err := r.git.Reference(name, true)
	if err != nil {
		return plumbing.ZeroHash
	}
	return ref.Hash()
}

func (r editRepo) apiPath() string { return "/api/v1/repos/" + r.owner.name + "/" + r.name }

func (r editRepo) sendJSON(t *testing.T, method, token, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, r.apiPath()+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	r.api.ServeHTTP(rr, req)
	return rr
}

func (r editRepo) bypasses(t *testing.T) (n int) {
	t.Helper()
	if err := r.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'tag_protection.bypass' AND target_id = $1`, r.id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTagRule_RefusesMoveAndDeleteEverywhere(t *testing.T) {
	r := seedEditRepo(t)
	r.protectTags(t, "v*", "")
	v1 := r.tag(t, tagV1)

	for name, to := range map[string]plumbing.Hash{"move": r.featureTip, "delete": plumbing.ZeroHash} {
		if got := receivePack(t, r.api, r.raceRepo, &packp.Command{Name: tagV1, Old: v1, New: to})[tagV1]; got != tagFrozenRefusal {
			t.Errorf("push %s = %q", name, got)
		}
	}
	rr := send(t, r.api, http.MethodDelete, r.owner.token, r.apiPath()+"/tags?name=v1", nil, false)
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "moved or deleted") {
		t.Errorf("API delete = %d %s", rr.Code, rr.Body)
	}
	if got := r.tag(t, tagV1); got != v1 {
		t.Errorf("v1 = %s, want it kept at %s", got, v1)
	}
	if got := receivePack(t, r.api, r.raceRepo, &packp.Command{Name: tagV2, New: r.featureTip})[tagV2]; got != "ok" {
		t.Errorf("creating while creation is open = %q", got)
	}
}

func TestTagRule_MoveListAdmitsItsMembersOnly(t *testing.T) {
	r := seedEditRepo(t)
	rule := r.protectTags(t, "v*", "")
	r.allowTag(t, rule, "move", testutil.SeedUser(t, r.db, testutil.UniqueSuffix(t)))
	v1 := r.tag(t, tagV1)
	move := &packp.Command{Name: tagV1, Old: v1, New: r.featureTip}

	if got := receivePack(t, r.api, r.raceRepo, move)[tagV1]; got != tagMoveRefusal {
		t.Errorf("unlisted = %q", got)
	}
	r.allowTag(t, rule, "move", r.owner.id)
	if got := receivePack(t, r.api, r.raceRepo, move)[tagV1]; got != "ok" {
		t.Errorf("listed = %q", got)
	}
}

func TestTagRule_RestrictedCreation(t *testing.T) {
	r := seedEditRepo(t)
	rule := r.protectTags(t, "v*", "restrict_creation = TRUE")
	create := func() string {
		return receivePack(t, r.api, r.raceRepo, &packp.Command{Name: tagV2, New: r.featureTip})[tagV2]
	}
	release := func(tag string) (int, string) {
		rr := r.sendJSON(t, http.MethodPost, r.owner.token, "/releases", `{"tag_name":"`+tag+`","target":"main"}`)
		return rr.Code, rr.Body.String()
	}

	if got := create(); got != tagCreateRefusal {
		t.Errorf("push = %q", got)
	}
	for hx, status := range map[bool]int{false: http.StatusUnprocessableEntity, true: http.StatusOK} {
		rr := send(t, r.api, http.MethodPost, r.owner.token, r.apiPath()+"/tags", url.Values{"name": {"v2"}, "from": {"main"}}, hx)
		if rr.Code != status || !strings.Contains(rr.Body.String(), "you may not create it") {
			t.Errorf("new tag form (htmx %v) = %d %s", hx, rr.Code, rr.Body)
		}
	}
	if code, body := release("v2"); code != http.StatusUnprocessableEntity || !strings.Contains(body, "you may not create it") {
		t.Errorf("release on a new tag = %d %s", code, body)
	}
	if got := r.tag(t, tagV2); !got.IsZero() {
		t.Errorf("v2 was created at %s", got)
	}
	if code, body := release("v1"); code != http.StatusCreated {
		t.Errorf("release on an existing tag = %d %s", code, body)
	}

	r.allowTag(t, rule, "create", r.owner.id)
	if got := create(); got != "ok" {
		t.Errorf("listed = %q", got)
	}
	testutil.Exec(t, r.db, `DELETE FROM tag_protection_allowances WHERE protection_id = $1`, rule)
	if got := receivePack(t, r.api, r.raceRepo, &packp.Command{Name: "refs/tags/v3", New: r.featureTip})["refs/tags/v3"]; got != tagCreateRefusal {
		t.Errorf("after the list emptied = %q", got)
	}
	if got := receivePack(t, r.api, r.raceRepo, &packp.Command{Name: "refs/tags/nightly", New: r.featureTip})["refs/tags/nightly"]; got != "ok" {
		t.Errorf("unmatched tag = %q", got)
	}
}

func TestTagRule_AdminBypassIsAuditedOnlyAfterARefusal(t *testing.T) {
	r := seedEditRepo(t)
	rule := r.protectTags(t, "v*", "restrict_creation = TRUE, allow_admin_bypass = TRUE")
	r.allowTag(t, rule, "create", r.owner.id)

	if got := receivePack(t, r.api, r.raceRepo, &packp.Command{Name: tagV2, New: r.featureTip})[tagV2]; got != "ok" {
		t.Fatalf("listed create = %q", got)
	}
	if n := r.bypasses(t); n != 0 {
		t.Errorf("%d bypasses recorded for a permitted create", n)
	}
	if got := receivePack(t, r.api, r.raceRepo, &packp.Command{Name: tagV2, Old: r.featureTip})[tagV2]; got != "ok" {
		t.Fatalf("admin delete = %q", got)
	}
	if n := r.bypasses(t); n != 1 {
		t.Errorf("%d bypasses recorded, want 1", n)
	}
}

func TestTagList_OffersDeleteOnlyWhereTheRuleAllowsIt(t *testing.T) {
	r := seedEditRepo(t)
	rule := r.protectTags(t, "v*", "")
	receivePack(t, r.api, r.raceRepo, &packp.Command{Name: "refs/tags/nightly", New: r.featureTip})
	page := func() string {
		return send(t, r.api, http.MethodGet, r.owner.token, r.path+"/refs/tags", nil, false).Body.String()
	}

	if out := page(); strings.Contains(out, "Delete tag v1") || !strings.Contains(out, "Delete tag nightly") {
		t.Error("want Delete on nightly only")
	}
	testutil.Exec(t, r.db, `UPDATE tag_protections SET allow_admin_bypass = TRUE WHERE id = $1`, rule)
	if !strings.Contains(page(), "Delete tag v1") {
		t.Error("an admin who may bypass is offered no Delete")
	}
	if n := r.bypasses(t); n != 0 {
		t.Errorf("reading the page recorded %d bypasses", n)
	}
}

func TestTagRule_WorkflowToken(t *testing.T) {
	r := seedEditRepo(t)
	rule := r.protectTags(t, "v*", "restrict_creation = TRUE, allow_admin_bypass = TRUE")
	tip := branchHash(t, r.git, "main")
	bot := r.raceRepo
	bot.owner.token, _ = testutil.SeedWorkflowToken(t, r.db, testutil.WorkflowJobSeed{
		RepoID: r.id, SHA: tip.String(), Permissions: map[string]string{"contents": "write"},
	})
	create := func() string {
		return receivePack(t, r.api, bot, &packp.Command{Name: tagV2, New: tip})[tagV2]
	}

	if got := create(); got != tagCreateRefusal {
		t.Errorf("without the checkbox = %q", got)
	}
	testutil.Exec(t, r.db, `UPDATE tag_protections SET allow_workflows = TRUE WHERE id = $1`, rule)
	if got := create(); got != "ok" {
		t.Errorf("with the checkbox = %q", got)
	}
	if got := receivePack(t, r.api, bot, &packp.Command{Name: tagV2, Old: tip})[tagV2]; got != tagFrozenRefusal {
		t.Errorf("deleting = %q, want the checkbox to cover creation only", got)
	}
}
