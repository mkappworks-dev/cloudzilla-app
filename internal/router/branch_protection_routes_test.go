package router_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestBranchProtectionRoutes_CreateListUpdateDelete(t *testing.T) {
	e := newR2Env(t)
	tok := e.admin.token

	rr := e.form(t, http.MethodPost, e.api("/branches/protections/"), tok, url.Values{
		"pattern":               {"  release/*  "},
		"require_review_count":  {"2"},
		"require_status_checks": {"ci/build, , ci/test ,"},
		"block_force_push":      {"true"},
		"require_pull_request":  {"true"},
	}, false)
	wantStatus(t, rr, http.StatusCreated)
	created := r2DecodeJSON[model.BranchProtection](t, rr)
	if created.ID == 0 || created.Pattern != "release/*" || created.RequireReviewCount != 2 ||
		!created.BlockForcePush || !created.RequirePullRequest {
		t.Fatalf("created = %+v", created)
	}
	if len(created.RequireStatusChecks) != 2 || created.RequireStatusChecks[0] != "ci/build" || created.RequireStatusChecks[1] != "ci/test" {
		t.Errorf("status checks = %v, want trimmed non-empty names", created.RequireStatusChecks)
	}

	rr = e.form(t, http.MethodGet, e.api("/branches/protections/"), tok, nil, false)
	wantStatus(t, rr, http.StatusOK)
	if rules := r2DecodeJSON[[]model.BranchProtection](t, rr); len(rules) != 1 || rules[0].ID != created.ID {
		t.Errorf("list = %+v", rules)
	}

	id := strconv.FormatInt(created.ID, 10)
	rr = e.form(t, http.MethodPatch, e.api("/branches/protections/"+id), tok, url.Values{
		"require_review_count": {"-5"},
		"block_force_push":     {"false"},
	}, false)
	wantStatus(t, rr, http.StatusNoContent)
	got, err := e.svc.BranchProtection.List(t.Context(), e.repo.ID)
	if err != nil || len(got) != 1 {
		t.Fatalf("List = %v, %v", got, err)
	}
	if got[0].RequireReviewCount != 0 || got[0].BlockForcePush || got[0].RequirePullRequest || len(got[0].RequireStatusChecks) != 0 {
		t.Errorf("after update = %+v; negative review count clamps to 0 and unset fields clear", got[0])
	}

	wantStatus(t, e.form(t, http.MethodDelete, e.api("/branches/protections/"+id), tok, nil, false), http.StatusNoContent)
	if got, _ := e.svc.BranchProtection.List(t.Context(), e.repo.ID); len(got) != 0 {
		t.Errorf("rule survived delete: %+v", got)
	}
}

func TestBranchProtectionRoutes_OnlyAdminsManageRules(t *testing.T) {
	e := newR2Env(t)
	form := url.Values{"pattern": {"main"}}
	for _, tok := range []string{e.writer.token, e.outsider.token} {
		wantStatus(t, e.form(t, http.MethodPost, e.api("/branches/protections/"), tok, form, false), http.StatusForbidden)
		wantStatus(t, e.form(t, http.MethodGet, e.api("/branches/protections/"), tok, nil, false), http.StatusForbidden)
	}
	wantStatus(t, e.form(t, http.MethodPost, e.api("/branches/protections/"), "", form, false), http.StatusUnauthorized)
	wantStatus(t, e.form(t, http.MethodGet, e.api("/branches/protections/"), "", nil, false), http.StatusUnauthorized)
	if rules, _ := e.svc.BranchProtection.List(t.Context(), e.repo.ID); len(rules) != 0 {
		t.Errorf("refused requests created rules: %+v", rules)
	}
}

func TestBranchProtectionRoutes_ValidationAndDuplicates(t *testing.T) {
	e := newR2Env(t)
	tok := e.owner.token
	wantStatus(t, e.form(t, http.MethodPost, e.api("/branches/protections/"), tok, url.Values{"pattern": {"   "}}, false), http.StatusBadRequest)

	wantStatus(t, e.form(t, http.MethodPost, e.api("/branches/protections/"), tok, url.Values{"pattern": {"main"}}, false), http.StatusCreated)
	rr := e.form(t, http.MethodPost, e.api("/branches/protections/"), tok, url.Values{"pattern": {"main"}}, false)
	wantStatus(t, rr, http.StatusUnprocessableEntity)
	if r2ErrorMessage(t, rr) != "failed to create branch protection" {
		t.Errorf("error = %q", r2ErrorMessage(t, rr))
	}

	wantStatus(t, e.form(t, http.MethodPatch, e.api("/branches/protections/abc"), tok, url.Values{}, false), http.StatusBadRequest)
	wantStatus(t, e.form(t, http.MethodDelete, e.api("/branches/protections/abc"), tok, nil, false), http.StatusBadRequest)
	wantStatus(t, e.form(t, http.MethodPatch, e.api("/branches/protections/999999999"), tok, url.Values{}, false), http.StatusUnprocessableEntity)
}

func TestBranchProtectionRoutes_CreateRejectsMalformedGlob(t *testing.T) {
	e := newR2Env(t)
	for _, pattern := range []string{"[", "a[", `\`} {
		rr := e.form(t, http.MethodPost, e.api("/branches/protections/"), e.owner.token, url.Values{"pattern": {pattern}}, false)
		wantStatus(t, rr, http.StatusUnprocessableEntity)
		if msg := r2ErrorMessage(t, rr); !strings.Contains(msg, "pattern") {
			t.Errorf("pattern %q: error = %q, want it to name the pattern", pattern, msg)
		}
	}
	if rules, _ := e.svc.BranchProtection.List(t.Context(), e.repo.ID); len(rules) != 0 {
		t.Errorf("refused requests stored rules: %+v", rules)
	}

	wantStatus(t, e.form(t, http.MethodPost, e.api("/branches/protections/"), e.owner.token, url.Values{"pattern": {"release/*"}}, false), http.StatusCreated)
}

func TestBranchProtectionRoutes_RulesOfOtherReposAreUntouchable(t *testing.T) {
	e := newR2Env(t)
	other := newR2Env(t)
	rr := other.form(t, http.MethodPost, other.api("/branches/protections/"), other.owner.token, url.Values{"pattern": {"main"}, "require_review_count": {"3"}}, false)
	wantStatus(t, rr, http.StatusCreated)
	foreign := strconv.FormatInt(r2DecodeJSON[model.BranchProtection](t, rr).ID, 10)

	wantStatus(t, e.form(t, http.MethodPatch, e.api("/branches/protections/"+foreign), e.owner.token, url.Values{"require_review_count": {"0"}}, false), http.StatusUnprocessableEntity)
	wantStatus(t, e.form(t, http.MethodDelete, e.api("/branches/protections/"+foreign), e.owner.token, nil, false), http.StatusNoContent)

	rules, _ := other.svc.BranchProtection.List(t.Context(), other.repo.ID)
	if len(rules) != 1 || rules[0].RequireReviewCount != 3 {
		t.Errorf("other repo's rule was changed through this repo's URL: %+v", rules)
	}
}

func TestBranchProtectionRoutes_HTMXRendersRuleList(t *testing.T) {
	e := newR2Env(t)
	tok := e.owner.token
	rr := e.form(t, http.MethodPost, e.api("/branches/protections/"), tok, url.Values{"pattern": {"hx-pattern"}}, true)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "hx-pattern")

	rules, _ := e.svc.BranchProtection.List(t.Context(), e.repo.ID)
	id := strconv.FormatInt(rules[0].ID, 10)
	rr = e.form(t, http.MethodPatch, e.api("/branches/protections/"+id), tok, url.Values{"require_review_count": {"1"}}, true)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "hx-pattern")

	rr = e.form(t, http.MethodDelete, e.api("/branches/protections/"+id), tok, nil, true)
	wantStatus(t, rr, http.StatusOK)
}

func TestBranchProtectionRoutes_IgnoreStaleApprovalsDefaults(t *testing.T) {
	e := newR2Env(t)
	tok := e.admin.token
	create := func(pattern string, flag []string) model.BranchProtection {
		t.Helper()
		form := url.Values{"pattern": {pattern}}
		if flag != nil {
			form["ignore_stale_approvals"] = flag
		}
		rr := e.form(t, http.MethodPost, e.api("/branches/protections/"), tok, form, false)
		wantStatus(t, rr, http.StatusCreated)
		return r2DecodeJSON[model.BranchProtection](t, rr)
	}
	if bp := create("a", nil); !bp.IgnoreStaleApprovals {
		t.Error("a rule created without the field should ignore stale approvals")
	}
	if bp := create("b", []string{"false", "true"}); !bp.IgnoreStaleApprovals {
		t.Error("the form's ticked checkbox (hidden false, then true) should turn it on")
	}
	off := create("c", []string{"false"})
	if off.IgnoreStaleApprovals {
		t.Error("the form's unticked checkbox (hidden false only) should turn it off")
	}

	id := strconv.FormatInt(off.ID, 10)
	wantStatus(t, e.form(t, http.MethodPatch, e.api("/branches/protections/"+id), tok, url.Values{"require_review_count": {"1"}}, false), http.StatusNoContent)
	if bp, err := e.svc.BranchProtection.Get(t.Context(), off.ID, e.repo.ID); err != nil || bp.IgnoreStaleApprovals {
		t.Errorf("an update without the field should keep it off; got %+v, %v", bp, err)
	}
}

func TestBranchProtectionRoutes_NewRulesAndAllowlists(t *testing.T) {
	e := newR2Env(t)
	tok := e.owner.token

	rr := e.form(t, http.MethodPost, e.api("/branches/protections/"), tok, url.Values{
		"pattern":                   {"main"},
		"require_resolved_threads":  {"true"},
		"require_signed_commits":    {"true"},
		"require_code_owner_review": {"true"},
		"allow_admin_bypass":        {"true"},
		"push_allowlist":            {e.writer.name + ",\n @" + e.admin.name},
		"merge_allowlist":           {e.writer.name},
	}, false)
	wantStatus(t, rr, http.StatusCreated)
	created := r2DecodeJSON[model.BranchProtection](t, rr)
	if !created.RequireResolvedThreads || !created.RequireSignedCommits || !created.RequireCodeOwnerReview || !created.AllowAdminBypass {
		t.Errorf("created = %+v, want the four new rules on", created)
	}
	rules, _ := e.svc.BranchProtection.List(t.Context(), e.repo.ID)
	if len(rules) != 1 || len(rules[0].PushAllowances) != 2 || len(rules[0].MergeAllowances) != 1 ||
		rules[0].PushAllowances[0].Name != e.writer.name || rules[0].MergeAllowances[0].Name != e.writer.name {
		t.Fatalf("stored allowlists = %+v", rules)
	}
	id := strconv.FormatInt(created.ID, 10)

	wantStatus(t, e.form(t, http.MethodPatch, e.api("/branches/protections/"+id), tok, url.Values{"require_review_count": {"1"}}, false), http.StatusNoContent)
	rules, _ = e.svc.BranchProtection.List(t.Context(), e.repo.ID)
	if !rules[0].RequireSignedCommits || !rules[0].AllowAdminBypass || len(rules[0].PushAllowances) != 2 {
		t.Errorf("an update that omits the fields lost them: %+v", rules[0])
	}

	wantStatus(t, e.form(t, http.MethodPatch, e.api("/branches/protections/"+id), tok, url.Values{
		"require_signed_commits": {"false"}, "allow_admin_bypass": {"false"}, "push_allowlist": {""},
	}, false), http.StatusNoContent)
	rules, _ = e.svc.BranchProtection.List(t.Context(), e.repo.ID)
	if rules[0].RequireSignedCommits || rules[0].AllowAdminBypass || len(rules[0].PushAllowances) != 0 || len(rules[0].MergeAllowances) != 1 {
		t.Errorf("after update = %+v; the flags clear, the push list empties, the merge list stays", rules[0])
	}

	rr = e.form(t, http.MethodPatch, e.api("/branches/protections/"+id), tok, url.Values{"merge_allowlist": {"no-such-user"}}, false)
	wantStatus(t, rr, http.StatusUnprocessableEntity)
	if msg := r2ErrorMessage(t, rr); !strings.Contains(msg, "no-such-user") {
		t.Errorf("error = %q, want it to name the unknown user", msg)
	}
	wantStatus(t, e.form(t, http.MethodPost, e.api("/branches/protections/"), tok, url.Values{"pattern": {"dev"}, "push_allowlist": {"org/ghost-team"}}, false), http.StatusUnprocessableEntity)
}

func TestBranchProtectionRoutes_MergeQueue(t *testing.T) {
	e := newR2Env(t)
	tok := e.owner.token
	post := func(form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		return e.form(t, http.MethodPost, e.api("/branches/protections/"), tok, form, false)
	}
	for name, form := range map[string]url.Values{
		"without a check":    {"pattern": {"x"}, "merge_queue": {"true"}},
		"no builds":          {"pattern": {"x"}, "merge_queue_builds": {"0"}},
		"too many builds":    {"pattern": {"x"}, "merge_queue_builds": {"11"}},
		"too little time":    {"pattern": {"x"}, "merge_queue_timeout_minutes": {"4"}},
		"too much time":      {"pattern": {"x"}, "merge_queue_timeout_minutes": {"1441"}},
		"not a number":       {"pattern": {"x"}, "merge_queue_builds": {"many"}},
		"both numbers are 0": {"pattern": {"x"}, "merge_queue": {"true"}, "require_status_checks": {"ci"}, "merge_queue_builds": {"0"}, "merge_queue_timeout_minutes": {"0"}},
	} {
		if rr := post(form); rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "merge") {
			t.Errorf("%s = %d %s", name, rr.Code, rr.Body)
		}
	}

	rr := post(url.Values{"pattern": {"main"}, "require_status_checks": {"ci"}, "merge_queue": {"false", "true"}})
	wantStatus(t, rr, http.StatusCreated)
	rule := r2DecodeJSON[model.BranchProtection](t, rr)
	if !rule.MergeQueue || rule.MergeQueueBuilds != 3 || rule.MergeQueueTimeoutMinutes != 60 {
		t.Errorf("created = %+v, want the queue with 3 builds and 60 minutes", rule)
	}
	at := e.api("/branches/protections/" + strconv.FormatInt(rule.ID, 10))
	wantStatus(t, e.form(t, http.MethodPatch, at, tok, url.Values{"require_status_checks": {""}}, false), http.StatusUnprocessableEntity)
	wantStatus(t, e.form(t, http.MethodPatch, at, tok, url.Values{"require_status_checks": {"ci"}, "merge_queue_builds": {"5"}}, false), http.StatusNoContent)
	got, err := e.svc.BranchProtection.Get(t.Context(), rule.ID, e.repo.ID)
	if err != nil || !got.MergeQueue || got.MergeQueueBuilds != 5 || got.MergeQueueTimeoutMinutes != 60 {
		t.Errorf("after an update that names one number = %+v, %v", got, err)
	}
}

func TestBranchProtectionRoutes_EditForm(t *testing.T) {
	e := newR2Env(t)
	tok := e.owner.token
	rr := e.form(t, http.MethodPost, e.api("/branches/protections/"), tok, url.Values{"pattern": {"main"}, "require_status_checks": {"ci"}, "merge_queue": {"true"}, "block_force_push": {"true"}}, false)
	wantStatus(t, rr, http.StatusCreated)
	id := r2DecodeJSON[model.BranchProtection](t, rr).ID
	at := e.api("/branches/protections/" + strconv.FormatInt(id, 10))
	testutil.Exec(t, e.db, `UPDATE branch_protections SET restrict_merges = TRUE WHERE id = $1`, id)
	get := func() *model.BranchProtection {
		t.Helper()
		rule, err := e.svc.BranchProtection.Get(t.Context(), id, e.repo.ID)
		if err != nil {
			t.Fatal(err)
		}
		return rule
	}

	rr = e.form(t, http.MethodPatch, at, tok, url.Values{"pattern": {"release"}, "block_force_push": {"false", "true"}, "require_pull_request": {"false", "true"}, "merge_queue": {"false"}}, true)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "Merge: nobody")
	if r := get(); r.Pattern != "release" || !r.BlockForcePush || !r.RequirePullRequest || r.MergeQueue || !r.RestrictMerges {
		t.Errorf("after an edit = %+v", r)
	}
	wantStatus(t, e.form(t, http.MethodPatch, at, tok, url.Values{"pattern": {"["}}, false), http.StatusUnprocessableEntity)
	wantStatus(t, e.form(t, http.MethodPost, e.api("/branches/protections/"), tok, url.Values{"pattern": {"main"}}, false), http.StatusCreated)
	if rr := e.form(t, http.MethodPatch, at, tok, url.Values{"pattern": {"main"}}, false); rr.Code < 400 || rr.Code >= 500 {
		t.Errorf("the pattern of another rule = %d %s", rr.Code, rr.Body)
	}
}
