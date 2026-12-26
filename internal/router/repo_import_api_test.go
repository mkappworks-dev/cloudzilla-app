package router_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestImportAPI_StartRefusals(t *testing.T) {
	h, _, db := newImportRouter(t, false)
	_, _, jwt := importUser(t, db)
	for name, tc := range map[string]struct{ fields, want string }{
		"no token":                        {`"provider": "github", "include": ["issues"]`, service.ErrImportTokenRequired.Error()},
		"no provider":                     {`"auth_token": "` + secretImportToken + `", "include": ["pulls"]`, service.ErrImportProviderUnknown.Error()},
		"unknown kind":                    {`"provider": "github", "auth_token": "` + secretImportToken + `", "include": ["stars"]`, "include takes"},
		"discussions from GitLab":         {`"provider": "gitlab", "auth_token": "` + secretImportToken + `", "include": ["discussions"]`, service.ErrImportDiscussions.Error()},
		"packages from GitHub Enterprise": {`"provider": "github", "auth_token": "` + secretImportToken + `", "include": ["packages"]`, service.ErrImportPackages.Error()},
		"with mirror":                     {`"provider": "gitlab", "auth_token": "` + secretImportToken + `", "include": ["wiki", "releases"], "mirror": true`, service.ErrImportMirrorMetadata.Error()},
	} {
		rr := serve(h, importJSONRequest(http.MethodPost, "/api/v1/imports", jwt, `{"clone_url": "https://git.example.com/a/b.git", "name": "x", `+tc.fields+`}`))
		var body struct{ Error string }
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil || rr.Code != http.StatusUnprocessableEntity || !strings.Contains(body.Error, tc.want) {
			t.Errorf("%s = %d %s, want 422 saying %q", name, rr.Code, rr.Body, tc.want)
		}
	}
}

func TestImportAPI_ReportCancelAndRetry(t *testing.T) {
	h, _, db := newImportRouter(t, false)
	uid, uname, jwt := importUser(t, db)
	_, _, stranger := importUser(t, db)
	job := seedImport(t, db, uid, uname, `status = 'waiting', lease_until = NOW() + INTERVAL '1 hour', resume_at = '2030-01-02T03:04:05Z', totals = '{"issue": 7, "pull": 4}'`)
	testutil.Exec(t, db, `INSERT INTO import_items (repo_id, kind, source_key, state, reason, source_url) VALUES
		($1, 'issue', '1', 'done', '', ''), ($1, 'issue', '2', 'problem', 'Lost', 'https://github.com/a/b/issues/2'), ($1, 'comment', '3', 'left_out', 'Internal', '')`, job.repo)
	path := "/api/v1/imports/" + job.id

	rr := serve(h, importJSONRequest(http.MethodGet, path, jwt, ""))
	for _, want := range []string{
		`"status":"waiting"`, `"resume_at":"2030-01-02T0`, `{"kind":"issue","done":1,"problems":1,"left_out":0,"total":7}`,
		`{"kind":"comment","done":0,"problems":0,"left_out":1}`, `{"kind":"pull","done":0,"problems":0,"left_out":0,"total":4}`,
		`"problems":[{"kind":"issue","reason":"Lost","source_url":"https://github.com/a/b/issues/2"}]`, `"total_problems":1`,
		`"left_out":[{"kind":"comment","reason":"Internal","count":1}]`,
	} {
		if !strings.Contains(rr.Body.String(), want) {
			t.Errorf("GET = %d %s, want %s", rr.Code, rr.Body, want)
		}
	}
	for _, r := range []*http.Request{
		importJSONRequest(http.MethodGet, path, stranger, ""),
		importJSONRequest(http.MethodPost, path+"/cancel", stranger, ""),
		importJSONRequest(http.MethodPost, path+"/retry", stranger, `{"auth_token": "x"}`),
	} {
		if rr := serve(h, r); rr.Code != http.StatusNotFound {
			t.Errorf("a stranger's %s %s = %d, want 404", r.Method, r.URL.Path, rr.Code)
		}
	}

	if rr := serve(h, importJSONRequest(http.MethodPost, path+"/retry", jwt, `{"auth_token": "x"}`)); rr.Code != http.StatusConflict {
		t.Errorf("retry of an unfinished import = %d %s, want 409", rr.Code, rr.Body)
	}
	if rr := serve(h, importJSONRequest(http.MethodPost, path+"/cancel", jwt, "")); rr.Code != http.StatusNoContent {
		t.Errorf("cancel = %d %s", rr.Code, rr.Body)
	}
	var asked bool
	if err := db.QueryRow(`SELECT cancel_requested FROM imports WHERE id = $1`, job.id).Scan(&asked); err != nil || !asked {
		t.Errorf("cancel_requested = %v, %v", asked, err)
	}

	testutil.Exec(t, db, `UPDATE imports SET status = 'cancelled', lease_until = NULL WHERE id = $1`, job.id)
	if rr := serve(h, importJSONRequest(http.MethodPost, path+"/retry", jwt, "")); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("retry without a token = %d %s, want 422", rr.Code, rr.Body)
	}
	testutil.Exec(t, db, `UPDATE imports SET source_url = 'https://127.0.0.1:1/a/b.git' WHERE id = $1`, job.id)
	rr = serve(h, importJSONRequest(http.MethodPost, path+"/retry", jwt, `{"auth_token": "`+secretImportToken+`"}`))
	if rr.Code != http.StatusAccepted || !strings.Contains(rr.Body.String(), `"id":"`+job.id+`"`) || strings.Contains(rr.Body.String(), secretImportToken) {
		t.Errorf("retry = %d %s", rr.Code, rr.Body)
	}
}
