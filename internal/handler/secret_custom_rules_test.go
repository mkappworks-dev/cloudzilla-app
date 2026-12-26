package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const acmePattern = `acme_[a-z0-9]{12}`

func acmeRule(mode string) url.Values {
	return url.Values{"name": {"Acme live key"}, "pattern": {acmePattern}, "mode": {mode}}
}

func with(form url.Values, key, value string) url.Values {
	out := url.Values{key: {value}}
	for k, v := range form {
		if k != key {
			out[k] = v
		}
	}
	return out
}

func (e *pushEnv) customRules(t *testing.T, scope int64) []service.SecretRule {
	t.Helper()
	s, err := e.svcs.SecretRule.Settings(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	return s.OwnRules(scope)
}

func TestSecretCustomRule_BlocksOnlyOnceTried(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)
	owner := e.r.owner.token
	post := func(path string, form url.Values, want int) string {
		t.Helper()
		rr := e.postSettings(path, owner, form)
		if rr.Code != want {
			t.Fatalf("POST %s %v = %d, want %d: %s", path, form, rr.Code, want, rr.Body)
		}
		return rr.Body.String()
	}
	secret := "acme_" + "a1b2c3d4e5f6"
	c := testutil.NewPushClient(t, e.r.git)
	push := func(branch, content string) string {
		ref := plumbing.NewBranchReferenceName(branch)
		return e.push(t, c, create(ref, c.Commit(e.r.mainTip, map[string]string{"app.env": content}, branch)))[ref]
	}

	post("rules", acmeRule("block"), http.StatusUnprocessableEntity)
	if n := len(e.customRules(t, e.r.id)); n != 0 {
		t.Fatalf("a refused rule left %d rows", n)
	}
	post("rules", acmeRule("alert"), http.StatusSeeOther)
	rule := e.customRules(t, e.r.id)[0]
	id := strconv.FormatInt(rule.Custom.ID, 10)
	awaitAudit(t, db, "secret_scan.rule_create", e.r.id)
	if got := push("alert-only", "K="+secret); got != "ok" {
		t.Fatalf("an alert rule answered %q", got)
	}
	e.waitPostReceive(t, 1)

	post("rules", with(acmeRule("block"), "rule_id", id), http.StatusUnprocessableEntity)
	post("rules/try", acmeRule("alert"), http.StatusOK)
	post("rules", with(acmeRule("block"), "rule_id", id), http.StatusSeeOther)
	got := push("blocked", "K="+secret+"9")
	if !strings.HasPrefix(got, "secret detected: Acme live key in app.env:1") {
		t.Errorf("refusal = %q, want it to name the rule", got)
	}

	edited := with(with(acmeRule("block"), "rule_id", id), "pattern", `acme_[a-z0-9]{13}`)
	post("rules", edited, http.StatusUnprocessableEntity)
	post("rules", with(edited, "mode", "alert"), http.StatusSeeOther)
	if m := e.customRules(t, e.r.id)[0].Mode; m != secretscan.Alert {
		t.Errorf("mode after an edit = %s, want alert", m)
	}

	post("rules/delete", url.Values{"rule_id": {id}}, http.StatusSeeOther)
	post("rules/delete", url.Values{"rule_id": {id}}, http.StatusNotFound)
	awaitAudit(t, db, "secret_scan.rule_delete", e.r.id)
	typeID := secretscan.CustomType(rule.Custom.ID)
	list := browserRequest(e.h, http.MethodGet, e.r.path+"/security/secrets?type="+url.QueryEscape(typeID), owner, nil, false).Body.String()
	assertContains(t, list, "Acme live key")
	assertContains(t, list, `value="`+typeID+`" selected`)
	page := browserRequest(e.h, http.MethodGet, e.r.path+"/security/secrets/1", owner, nil, false).Body.String()
	assertContains(t, page, "Acme live key")
	assertContains(t, page, secretscan.Mask(secret)[:4]+"…")
}

func TestSecretCustomRule_RefusedInput(t *testing.T) {
	e := newPushEnv(t, testutil.OpenTestDB(t), nil)
	owner := e.r.owner.token
	base := acmeRule("alert")
	if rr := e.postSettings("rules", owner, base); rr.Code != http.StatusSeeOther {
		t.Fatalf("create = %d", rr.Code)
	}
	for _, tt := range []struct {
		name string
		form url.Values
		slot string
		want string
	}{
		{"does not compile", with(base, "pattern", "acme_[a-z"), "#secret-rule-results", "Missing closing ]: [a-z."},
		{"matches nothing at all", with(base, "pattern", "a*"), "#secret-rule-results", "The pattern matches an empty string."},
		{"too long", with(base, "pattern", strings.Repeat("a", 501)), "#secret-rule-results", "longer than 500 characters"},
		{"control character", with(base, "pattern", "acme\x00key"), "#secret-rule-results", "escapes"},
		{"not UTF-8", with(base, "description", "\xff"), "#secret-rule-error", "one line of text"},
		{"name for a terminal", with(base, "name", "\x1b[31mAcme"), "#secret-rule-error", "letters, digits"},
		{"name taken", with(base, "name", "ACME live key"), "#secret-rule-error", "Another rule has this name."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if rr := e.postSettings("rules", owner, tt.form); rr.Code != http.StatusUnprocessableEntity {
				t.Errorf("status = %d, want 422", rr.Code)
			}
			rr := browserRequest(e.h, http.MethodPost, e.r.path+"/settings/secret-scanning/rules", owner, tt.form, true)
			if slot := rr.Header().Get("HX-Retarget"); slot != tt.slot || !strings.Contains(rr.Body.String(), tt.want) {
				t.Errorf("slot %q, body %q", slot, rr.Body)
			}
		})
	}
	if rr := e.postSettings("rules", owner, with(base, "mode", "off")); rr.Code != http.StatusBadRequest {
		t.Errorf("mode off = %d, want 400", rr.Code)
	}
	for i := 1; i < service.MaxRepoSecretRules; i++ {
		if rr := e.postSettings("rules", owner, with(base, "name", fmt.Sprint("rule ", i))); rr.Code != http.StatusSeeOther {
			t.Fatalf("rule %d = %d", i, rr.Code)
		}
	}
	if rr := e.postSettings("rules", owner, with(base, "name", "one more")); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("a rule past the limit = %d, want 422", rr.Code)
	}
}

func TestSecretCustomRule_AnotherRepositorysRule(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)
	if rr := e.postSettings("rules", e.r.owner.token, acmeRule("alert")); rr.Code != http.StatusSeeOther {
		t.Fatalf("create = %d", rr.Code)
	}
	id := strconv.FormatInt(e.customRules(t, e.r.id)[0].Custom.ID, 10)
	other := seedOwnedRepo(t, db, false)
	for path, form := range map[string]url.Values{"rules": with(acmeRule("alert"), "rule_id", id), "rules/delete": {"rule_id": {id}}} {
		rr := browserRequest(e.h, http.MethodPost, other.path+"/settings/secret-scanning/"+path, other.owner.token, form, false)
		if rr.Code != http.StatusNotFound {
			t.Errorf("%s on another repository's rule = %d, want 404", path, rr.Code)
		}
	}
	writer := seedSignedInUser(t, db)
	grantRepoRole(t, db, e.r.id, writer.id, "writer")
	for _, path := range []string{"rules", "rules/try", "rules/delete"} {
		if rr := e.postSettings(path, writer.token, with(acmeRule("alert"), "rule_id", id)); rr.Code != http.StatusForbidden {
			t.Errorf("writer: %s = %d, want 403", path, rr.Code)
		}
	}
}

func TestSecretRuleTrial(t *testing.T) {
	logs := captureSlog(t)
	e := newPushEnv(t, testutil.OpenTestDB(t), func(c *config.SecretScanningConfig) { c.MaxBlobs = 6 })
	c := testutil.NewPushClient(t, e.r.git)
	files := map[string]string{"b.env": "K=acme_" + "zzzzzzzzzzz9\n"}
	for i := range 25 {
		files["a.env"] += fmt.Sprintf("K=acme_%012d\n", i)
	}
	main := plumbing.NewBranchReferenceName("main")
	pushMain := func(from plumbing.Hash, posts int32) plumbing.Hash {
		t.Helper()
		to := c.Commit(from, files, "add")
		if got := e.push(t, c, &packp.Command{Name: main, Old: from, New: to})[main]; got != "ok" {
			t.Fatalf("push = %q", got)
		}
		e.waitPostReceive(t, posts)
		return to
	}
	tip := pushMain(e.r.mainTip, 1)

	body := e.postSettings("rules/try", e.r.owner.token, acmeRule("alert")).Body.String()
	for _, want := range []string{"26 matches in 2 files", "Here are the first 20.", "a.env:1<", "acme…0000"} {
		assertContains(t, body, want)
	}
	if strings.Contains(body, "stopped at its limit") {
		t.Error("a complete trial says it stopped")
	}
	if n := len(e.alerts(t)); n != 0 {
		t.Errorf("the trial filed %d alerts", n)
	}
	if out := body + logs.String(); strings.Contains(out, "acme_000000000000") || strings.Contains(out, "acme_zzzz") {
		t.Error("the trial shows or logs an unmasked value")
	}

	for i := range 8 {
		files[fmt.Sprintf("more/%d.txt", i)] = fmt.Sprint(i)
	}
	pushMain(tip, 2)
	assertContains(t, e.postSettings("rules/try", e.r.owner.token, acmeRule("alert")).Body.String(), "stopped at its limit")
}

func TestAdminSecretRule(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	e := newPushEnv(t, db, nil)
	suffix := testutil.UniqueSuffix(t)
	admin := makeSuperadminJWT(t, testutil.SeedSuperadmin(t, db, suffix), "testadmin_"+suffix)
	post := func(path string, form url.Values, want int) string {
		t.Helper()
		rr := browserRequest(e.h, http.MethodPost, "/admin/secret-scanning/"+path, admin, form, false)
		if rr.Code != want {
			t.Fatalf("POST %s = %d, want %d: %s", path, rr.Code, want, rr.Body)
		}
		return rr.Body.String()
	}
	private := seedOwnedRepo(t, db, true)
	for _, repo := range []string{"", "nobody", strings.TrimPrefix(private.path, "/")} {
		post("rules/try", with(acmeRule("alert"), "repository", repo), http.StatusUnprocessableEntity)
	}
	post("rules/try", with(acmeRule("alert"), "repository", strings.TrimPrefix(e.r.path, "/")), http.StatusOK)
	post("rules", acmeRule("block"), http.StatusSeeOther)
	rule := e.customRules(t, service.InstanceSecretRules)[0]

	key := secretscan.CustomType(rule.Custom.ID)
	block := url.Values{"mode_" + key: {"block"}}
	if rr := e.postSettings("modes", e.r.owner.token, block); rr.Code != http.StatusSeeOther {
		t.Fatalf("the repository blocks with it = %d", rr.Code)
	}
	id := strconv.FormatInt(rule.Custom.ID, 10)
	edited := with(with(acmeRule("require_alert"), "rule_id", id), "pattern", `acme_[a-z]{20}`)
	post("rules", edited, http.StatusSeeOther)
	s, err := e.svcs.SecretRule.Settings(context.Background(), e.r.id)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := s.Rule(key); r.Mode != secretscan.Alert || r.Floor != secretscan.Alert {
		t.Errorf("the repository's mode after the edit = %+v, want a required alert", r.Setting)
	}
	if rr := e.postSettings("modes", e.r.owner.token, block); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("blocking with an untried pattern = %d, want 422", rr.Code)
	}
	body := browserRequest(e.h, http.MethodGet, e.r.path+"/settings", e.r.owner.token, nil, false).Body.String()
	_, sel, _ := strings.Cut(body, `name="mode_`+key+`"`)
	sel, _, _ = strings.Cut(sel, "</select>")
	if strings.Contains(sel, `value="block"`) || !strings.Contains(sel, `value="alert"`) {
		t.Errorf("options for an untried instance rule = %s", sel)
	}
	if rr := e.postSettings("rules/delete", e.r.owner.token, url.Values{"rule_id": {id}}); rr.Code != http.StatusNotFound {
		t.Errorf("a repository deletes the instance's rule = %d, want 404", rr.Code)
	}
	post("rules/delete", url.Values{"rule_id": {id}}, http.StatusSeeOther)
}
