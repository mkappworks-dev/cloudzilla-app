package router_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestPushRuleRoutes_ReadAndSave(t *testing.T) {
	e := newR2Env(t)
	tok, path := e.admin.token, e.api("/push-rules")

	rr := e.form(t, http.MethodGet, path, tok, nil, false)
	wantStatus(t, rr, http.StatusOK)
	if got := r2DecodeJSON[model.PushRules](t, rr); got.MaxFileBytes != 0 || got.ProtectedPaths == nil || got.Allowances == nil || got.UpdatedAt != nil {
		t.Errorf("rules never set = %+v", got)
	}

	rr = e.form(t, http.MethodPut, path, tok, url.Values{
		"max_file_mb": {"0.5"}, "protected_paths": {" .cloudzilla/** \r\n\r\ndeploy/**"}, "allowlist": {e.writer.name},
		"commit_message_pattern": {"^fix: "}, "allow_admin_bypass": {"false", "true"},
	}, false)
	wantStatus(t, rr, http.StatusOK)
	wantStatus(t, e.form(t, http.MethodPut, path, tok, url.Values{"max_file_mb": {""}}, false), http.StatusOK)

	got := r2DecodeJSON[model.PushRules](t, e.form(t, http.MethodGet, path, tok, nil, false))
	if got.MaxFileBytes != 0 || strings.Join(got.ProtectedPaths, " ") != ".cloudzilla/** deploy/**" || got.CommitMessagePattern != "^fix: " ||
		!got.AllowAdminBypass || len(got.Allowances) != 1 || got.Allowances[0].Name != e.writer.name || got.UpdatedAt == nil {
		t.Errorf("after a partial update = %+v, want the fields left out kept", got)
	}

	var meta string
	if err := e.db.QueryRow(`SELECT metadata FROM audit_log WHERE action = $1 AND target_id = $2 ORDER BY id DESC LIMIT 1`,
		model.AuditActionPushRulesUpdate, e.repo.ID).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	var change struct{ Old, New map[string]any }
	if err := json.Unmarshal([]byte(meta), &change); err != nil {
		t.Fatal(err)
	}
	if change.Old["max_file_bytes"] != float64(1<<19) || change.New["max_file_bytes"] != float64(0) || change.New["commit_message_pattern"] != "^fix: " {
		t.Errorf("audited %s", meta)
	}
}

func TestPushRuleRoutes_OnlyAdminsManageRules(t *testing.T) {
	e := newR2Env(t)
	for tok, want := range map[string]int{e.writer.token: http.StatusForbidden, e.outsider.token: http.StatusForbidden, "": http.StatusUnauthorized} {
		wantStatus(t, e.form(t, http.MethodGet, e.api("/push-rules"), tok, nil, false), want)
		wantStatus(t, e.form(t, http.MethodPut, e.api("/push-rules"), tok, url.Values{"max_file_mb": {"1"}}, false), want)
	}
}

func TestPushRuleRoutes_RefusalsLandNextToTheirField(t *testing.T) {
	e := newR2Env(t)
	page := e.form(t, http.MethodGet, "/"+e.repo.OwnerName+"/"+e.repo.Name+"/settings", e.admin.token, nil, false).Body.String()
	for _, tc := range []struct{ field, value, slot, says string }{
		{"max_file_mb", "2049", "max_file_bytes", "at most 2048"},
		{"max_file_mb", "-1", "max_file_bytes", "at most 2048"},
		{"max_file_mb", "NaN", "max_file_bytes", "at most 2048"},
		{"protected_paths", "/deploy", "protected_paths", "/deploy "},
		{"allowlist", "nobody-by-this-name", "allowlist", "unknown user or team"},
		{"commit_message_pattern", "(", "commit_message_pattern", "regular expression"},
	} {
		form := url.Values{tc.field: {tc.value}}
		rr := e.form(t, http.MethodPut, e.api("/push-rules"), e.admin.token, form, false)
		if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), tc.says) {
			t.Errorf("%v = %d %s, want 422 %q", form, rr.Code, rr.Body, tc.says)
		}
		rr = e.form(t, http.MethodPut, e.api("/push-rules"), e.admin.token, form, true)
		slot := view.PushRuleErrorID(tc.slot)
		if rr.Header().Get("HX-Retarget") != "#"+slot || !strings.Contains(rr.Body.String(), tc.says) {
			t.Errorf("form refusal of %v = %v %s", form, rr.Header(), rr.Body)
		}
		if !strings.Contains(page, `id="`+slot+`"`) {
			t.Errorf("the settings page has no #%s", slot)
		}
	}
	if got, _ := e.svc.PushRule.Get(t.Context(), e.repo.ID); got.UpdatedAt != nil {
		t.Error("a refused change was saved")
	}
}

func TestRepoRuleRoutes_RefuseOAuthTokens(t *testing.T) {
	e := newR2Env(t)
	tok := grantOAuthToken(t, e.svc, e.admin.id, model.ScopeRepoRead, model.ScopeRepoWrite, model.ScopeIssuesWrite, model.ScopePullsWrite)
	for path, method := range map[string]string{"/push-rules": http.MethodPut, "/tag-protections/": http.MethodPost} {
		for _, m := range []string{http.MethodGet, method} {
			rr := e.form(t, m, e.api(path), tok, url.Values{"max_file_mb": {"1"}, "pattern": {"v*"}}, false)
			if rr.Code != http.StatusForbidden || !strings.Contains(rr.Header().Get("WWW-Authenticate"), "insufficient_scope") {
				t.Errorf("%s %s = %d %s, want 403 insufficient_scope", m, path, rr.Code, rr.Body)
			}
		}
	}
}
