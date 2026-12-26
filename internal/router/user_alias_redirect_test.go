package router_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e *aliasEnv) renameOwner(t *testing.T) (oldName, newName string) {
	t.Helper()
	oldName, newName = e.owner.name, "renamed_"+testutil.UniqueSuffix(t)
	if _, err := e.svc.User.Rename(t.Context(), e.owner.id, newName, service.RenameOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.Exec(t, e.db, `DELETE FROM user_aliases WHERE name = $1`, oldName) })
	return oldName, newName
}

func TestUserRename_OldLinksRedirect(t *testing.T) {
	e := newAliasEnv(t)
	o, n := e.renameOwner(t)
	for _, tc := range []struct {
		name, method, from, to string
		status                 int
	}{
		{"profile with query", http.MethodGet, "/" + o + "?tab=stars", "/" + n + "?tab=stars", http.StatusMovedPermanently},
		{"profile in another case", http.MethodGet, "/" + strings.ToUpper(o), "/" + n, http.StatusMovedPermanently},
		{"repository page", http.MethodGet, "/" + o + "/proj/issues?state=closed", "/" + n + "/proj/issues?state=closed", http.StatusMovedPermanently},
		{"repository renamed earlier", http.MethodGet, "/" + o + "/oldproj/issues", "/" + n + "/proj/issues", http.StatusMovedPermanently},
		{"repository api", http.MethodGet, "/api/v1/repos/" + o + "/proj", "/api/v1/repos/" + n + "/proj", http.StatusMovedPermanently},
		{"user api", http.MethodGet, "/api/v1/users/" + o, "/api/v1/users/" + n, http.StatusMovedPermanently},
		{"user api below", http.MethodGet, "/api/v1/users/" + o + "/repos?page=2", "/api/v1/users/" + n + "/repos?page=2", http.StatusMovedPermanently},
		{"git", http.MethodGet, "/" + o + "/proj.git/info/refs?service=git-upload-pack", "/" + n + "/proj.git/info/refs?service=git-upload-pack", http.StatusMovedPermanently},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := e.get(tc.method, tc.from, "")
			wantStatus(t, rr, tc.status)
			if got := strings.TrimPrefix(rr.Header().Get("Location"), "http://localhost"); got != tc.to {
				t.Errorf("Location = %q, want %q", got, tc.to)
			}
			wantStatus(t, e.get(tc.method, tc.to, ""), http.StatusOK)
		})
	}

	rr := e.form(t, http.MethodPost, "/api/v1/users/"+o+"/follow", e.outsider.token, url.Values{}, false)
	wantStatus(t, rr, http.StatusPermanentRedirect)
	if got := rr.Header().Get("Location"); got != "/api/v1/users/"+n+"/follow" {
		t.Errorf("write Location = %q", got)
	}
}

func TestUserRename_PrivateRepositoryUnderTheOldNameLooksMissing(t *testing.T) {
	e := newAliasEnv(t)
	o, n := e.renameOwner(t)
	missing := e.get(http.MethodGet, "/"+o+"/nosuchrepo/issues", e.outsider.token)
	wantStatus(t, missing, http.StatusNotFound)
	sameReply(t, "outsider", e.get(http.MethodGet, "/"+o+"/secret/issues", e.outsider.token), missing)
	sameReply(t, "outsider, repository renamed earlier", e.get(http.MethodGet, "/"+o+"/hidden/issues", e.outsider.token), missing)

	rr := e.get(http.MethodGet, "/"+o+"/hidden/issues", e.owner.token)
	wantStatus(t, rr, http.StatusMovedPermanently)
	if got := rr.Header().Get("Location"); got != "/"+n+"/secret/issues" {
		t.Errorf("owner Location = %q", got)
	}
}

func TestUserRename_StoppedRedirectsAreMissing(t *testing.T) {
	e := newAliasEnv(t)
	o, _ := e.renameOwner(t)
	if err := e.svc.User.StopNameRedirect(t.Context(), e.owner.id, o); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/" + o, "/" + o + "/proj/issues", "/" + o + "/oldproj/issues", "/api/v1/users/" + o, "/api/v1/repos/" + o + "/proj"} {
		wantStatus(t, e.get(http.MethodGet, p, e.owner.token), http.StatusNotFound)
	}
}

func TestUserRename_ASessionFromBeforeItActsUnderTheNewName(t *testing.T) {
	e := newAliasEnv(t)
	_, n := e.renameOwner(t)
	rr := e.get(http.MethodGet, "/api/v1/user", e.owner.token)
	wantStatus(t, rr, http.StatusOK)
	if got := r2DecodeJSON[struct{ Username string }](t, rr); got.Username != n {
		t.Errorf("username = %q, want %q", got.Username, n)
	}
	wantStatus(t, e.get(http.MethodGet, "/"+n+"/secret/issues", e.owner.token), http.StatusOK)
}

func TestRegistry_AnswersUnderAFormerUsernameUntilItIsTaken(t *testing.T) {
	e := newRegistryEnv(t, nil)
	oldName, newName := e.owner, "renamed_"+testutil.UniqueSuffix(t)
	scope := "repository:" + strings.ToLower(e.privImage) + ":pull"
	if _, err := e.svc.User.Rename(t.Context(), e.ownerID, newName, service.RenameOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.Exec(t, e.db, `DELETE FROM user_aliases WHERE name = $1`, oldName) })

	if got := grantedAccess(t, tokenFrom(t, e.token(e.ownerPAT, scope))); len(got) != 1 {
		t.Errorf("owner under the old name: access = %+v, want pull", got)
	}
	if got := grantedAccess(t, tokenFrom(t, e.token(e.strangerPAT, scope))); len(got) != 0 {
		t.Errorf("stranger under the old name: access = %+v, want none", got)
	}
	// The fixture holds names for no time, so another account may take this one.
	testutil.Exec(t, e.db, `UPDATE users SET username = $1 WHERE id = $2`, oldName, e.strangerID)
	if got := grantedAccess(t, tokenFrom(t, e.token(e.ownerPAT, scope))); len(got) != 0 {
		t.Errorf("after the name was taken: access = %+v, want none", got)
	}
}

func TestUserRename_ScopedTokensCannotChangeUsernames(t *testing.T) {
	e := newRegistryEnv(t, nil)
	pat := e.pat(t, e.ownerID, model.ScopeRepoRead, model.ScopeRepoWrite, model.ScopeIssuesWrite, model.ScopePullsWrite)
	for _, p := range []string{"/api/v1/user/rename", "/api/v1/user/held-names/x/stop-redirect", "/api/v1/user/held-names/x/release"} {
		if rr := e.do(http.MethodPost, p, "Bearer "+pat); rr.Code != http.StatusForbidden {
			t.Errorf("POST %s with a token = %d, want 403", p, rr.Code)
		}
	}
}

func TestUserRename_CaseOnlyChangeRedirectsWithoutALoop(t *testing.T) {
	e := newAliasEnv(t)
	o, n := e.owner.name, strings.ToUpper(e.owner.name)
	if _, err := e.svc.User.Rename(t.Context(), e.owner.id, n, service.RenameOptions{}); err != nil {
		t.Fatal(err)
	}
	for from, to := range map[string]string{
		"/" + o:                        "/" + n,
		"/" + o + "/proj/issues":       "/" + n + "/proj/issues",
		"/api/v1/users/" + o:           "/api/v1/users/" + n,
		"/api/v1/repos/" + o + "/proj": "/api/v1/repos/" + n + "/proj",
	} {
		rr := e.get(http.MethodGet, from, "")
		wantStatus(t, rr, http.StatusMovedPermanently)
		if got := rr.Header().Get("Location"); got != to {
			t.Errorf("%s: Location = %q, want %q", from, got, to)
		}
		wantStatus(t, e.get(http.MethodGet, to, ""), http.StatusOK)
	}
	for _, p := range []string{"/" + n + "/proj/issues/999999", "/" + n + "/nosuchrepo", "/api/v1/users/" + n + "/nosuch"} {
		wantStatus(t, e.get(http.MethodGet, p, ""), http.StatusNotFound)
	}
}
