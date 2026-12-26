package router_test

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestTagProtectionRoutes_CreateListUpdateDelete(t *testing.T) {
	e := newR2Env(t)
	tok := e.admin.token

	rr := e.form(t, http.MethodPost, e.api("/tag-protections/"), tok, url.Values{
		"pattern": {" v* "}, "restrict_creation": {"true"}, "create_allowlist": {e.writer.name}, "allow_workflows": {"true"},
	}, false)
	wantStatus(t, rr, http.StatusCreated)
	created := r2DecodeJSON[model.TagProtection](t, rr)
	if created.ID == 0 || created.Pattern != "v*" || !created.RestrictCreation || !created.AllowWorkflows || created.AllowAdminBypass ||
		len(created.CreateAllowances) != 1 || created.CreateAllowances[0].Name != e.writer.name || len(created.MoveAllowances) != 0 {
		t.Fatalf("created = %+v", created)
	}

	path := e.api("/tag-protections/" + strconv.FormatInt(created.ID, 10))
	rr = e.form(t, http.MethodPatch, path, tok, url.Values{"move_allowlist": {e.admin.name}, "allow_admin_bypass": {"true"}}, false)
	wantStatus(t, rr, http.StatusOK)
	rr = e.form(t, http.MethodGet, e.api("/tag-protections/"), tok, nil, false)
	wantStatus(t, rr, http.StatusOK)
	rules := r2DecodeJSON[[]model.TagProtection](t, rr)
	if len(rules) != 1 || rules[0].Pattern != "v*" || !rules[0].RestrictCreation || !rules[0].AllowAdminBypass ||
		len(rules[0].CreateAllowances) != 1 || len(rules[0].MoveAllowances) != 1 {
		t.Fatalf("after a partial update = %+v, want the fields left out kept", rules)
	}
	wantStatus(t, e.form(t, http.MethodPatch, path, tok, url.Values{"allow_move": {"false"}, "move_allowlist": {e.admin.name}}, false), http.StatusOK)
	if got, _ := e.svc.TagProtection.Get(t.Context(), created.ID, e.repo.ID); len(got.MoveAllowances) != 0 {
		t.Errorf("Nobody kept a list: %+v", got.MoveAllowances)
	}

	wantStatus(t, e.form(t, http.MethodDelete, path, tok, nil, false), http.StatusNoContent)
	wantStatus(t, e.form(t, http.MethodDelete, path, tok, nil, false), http.StatusNotFound)
	for _, action := range []string{model.AuditActionTagProtectionCreate, model.AuditActionTagProtectionUpdate, model.AuditActionTagProtectionDelete} {
		var n int
		if err := e.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND target_id = $2`, action, e.repo.ID).Scan(&n); err != nil || n == 0 {
			t.Errorf("%s recorded %d times, %v", action, n, err)
		}
	}
}

func TestTagProtectionRoutes_OnlyAdminsManageRules(t *testing.T) {
	e := newR2Env(t)
	form := url.Values{"pattern": {"v*"}}
	for tok, want := range map[string]int{e.writer.token: http.StatusForbidden, e.outsider.token: http.StatusForbidden, "": http.StatusUnauthorized} {
		wantStatus(t, e.form(t, http.MethodPost, e.api("/tag-protections/"), tok, form, false), want)
		wantStatus(t, e.form(t, http.MethodGet, e.api("/tag-protections/"), tok, nil, false), want)
		wantStatus(t, e.form(t, http.MethodPatch, e.api("/tag-protections/1"), tok, form, false), want)
		wantStatus(t, e.form(t, http.MethodDelete, e.api("/tag-protections/1"), tok, nil, false), want)
	}
}

func TestTagProtectionRoutes_Refusals(t *testing.T) {
	e := newR2Env(t)
	tok := e.admin.token
	wantStatus(t, e.form(t, http.MethodPost, e.api("/tag-protections/"), tok, url.Values{"pattern": {"v*"}}, false), http.StatusCreated)
	for says, form := range map[string]url.Values{
		"pattern is required":        {"pattern": {"  "}},
		"not a valid glob":           {"pattern": {"v["}},
		"already exists":             {"pattern": {"v*"}},
		"unknown user or team":       {"pattern": {"x*"}, "create_allowlist": {"nobody-by-this-name"}},
		`"other/team" is not a team`: {"pattern": {"y*"}, "move_allowlist": {"other/team"}},
	} {
		says = strings.ReplaceAll(says, `"`, `\"`)
		rr := e.form(t, http.MethodPost, e.api("/tag-protections/"), tok, form, false)
		if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), says) {
			t.Errorf("%v = %d %s, want 422 %q", form, rr.Code, rr.Body, says)
		}
	}
	rr := e.form(t, http.MethodPost, e.api("/tag-protections/"), tok, url.Values{"pattern": {"v*"}}, true)
	if rr.Header().Get("HX-Retarget") != "#tag-rule-new-error" || !strings.Contains(rr.Body.String(), "already exists") {
		t.Errorf("dialog refusal = %v %s", rr.Header(), rr.Body)
	}
	if rules, _ := e.svc.TagProtection.List(t.Context(), e.repo.ID); len(rules) != 1 {
		t.Errorf("%d rules stored, want 1", len(rules))
	}
}
