package handler_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type pushMirrorResponse struct {
	ID                int64  `json:"id"`
	RemoteURL         string `json:"remote_url"`
	HasToken          bool   `json:"has_token"`
	KeepDivergentRefs bool   `json:"keep_divergent_refs"`
	SyncOnPush        bool   `json:"sync_on_push"`
	Interval          string `json:"interval"`
}

func TestPushMirrorAPI_Lifecycle(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newMirrorAPIRouter(t, db, t.TempDir())
	repo := seedOwnedRepo(t, db, false)
	path := "/api/v1/repos" + repo.path + "/push-mirrors"

	rr := requestAPIBody(api, http.MethodPost, path, repo.owner.token,
		`{"remote_url":"https://example.com/backup.git","auth_username":"bot","auth_token":"ghp_s3cret","keep_divergent_refs":true,"interval":"2h"}`)
	if rr.Code != http.StatusCreated || strings.Contains(rr.Body.String(), "ghp_s3cret") {
		t.Fatalf("POST: %d %s", rr.Code, rr.Body.String())
	}
	var created pushMirrorResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created.RemoteURL != "https://example.com/backup.git" || !created.HasToken || !created.KeepDivergentRefs || !created.SyncOnPush || created.Interval != "2h0m0s" {
		t.Errorf("created = %+v, want sync_on_push on by default", created)
	}
	var sealed []byte
	_ = db.QueryRow(`SELECT auth_token_enc FROM push_mirrors WHERE id = $1`, created.ID).Scan(&sealed)
	if len(sealed) == 0 || strings.Contains(string(sealed), "ghp_s3cret") {
		t.Errorf("stored token = %q, want it sealed", sealed)
	}
	one := path + "/" + strconv.FormatInt(created.ID, 10)

	rr = requestAPIBody(api, http.MethodPatch, one, repo.owner.token, `{"sync_on_push":false}`)
	var updated pushMirrorResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &updated)
	if rr.Code != http.StatusOK || updated.SyncOnPush || !updated.HasToken || !updated.KeepDivergentRefs {
		t.Errorf("PATCH: %d %s", rr.Code, rr.Body.String())
	}

	if rr := requestAPI(api, http.MethodGet, path, repo.owner.token); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"id":`+strconv.FormatInt(created.ID, 10)) {
		t.Errorf("GET list: %d %s", rr.Code, rr.Body.String())
	}
	if rr := requestAPI(api, http.MethodPost, one+"/sync", repo.owner.token); rr.Code != http.StatusAccepted {
		t.Errorf("sync: %d %s", rr.Code, rr.Body.String())
	}
	if rr := requestAPI(api, http.MethodPost, path+"/999999/sync", repo.owner.token); rr.Code != http.StatusNotFound {
		t.Errorf("sync of a missing mirror: %d", rr.Code)
	}
	if rr := requestAPI(api, http.MethodDelete, one, repo.owner.token); rr.Code != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s", rr.Code, rr.Body.String())
	}
	if rr := requestAPI(api, http.MethodDelete, one, repo.owner.token); rr.Code != http.StatusNotFound {
		t.Errorf("second DELETE: %d", rr.Code)
	}

	var audits int
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		_ = db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE actor_id = $1 AND action LIKE 'repo.push_mirror.%'`, repo.owner.id).Scan(&audits)
		if audits >= 3 {
			break
		}
	}
	if audits != 3 {
		t.Errorf("push mirror audit entries = %d, want create, update and delete", audits)
	}
	var meta string
	_ = db.QueryRow(`SELECT COALESCE(string_agg(metadata::text, ' '), '') FROM audit_log WHERE actor_id = $1`, repo.owner.id).Scan(&meta)
	if strings.Contains(meta, "ghp_s3cret") {
		t.Error("the audit log holds the token")
	}
}

func TestPushMirrorAPI_RefusesBadInputAndTheEleventh(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newMirrorAPIRouter(t, db, t.TempDir())
	repo := seedOwnedRepo(t, db, false)
	path := "/api/v1/repos" + repo.path + "/push-mirrors"

	for _, bad := range []struct{ body, want string }{
		{`{"remote_url":"https://127.0.0.1/backup.git"}`, "mirror.allow_local_networks"},
		{`{"remote_url":"git@example.com:a/b.git"}`, "URL"},
		{`{"remote_url":"https://example.com/a.git","interval":"1m"}`, "between 10 minutes and 30 days"},
		{`{"remote_url":"https://example.com/a.git","auth_token":"tok"}`, "username"},
		{`{}`, "remote_url"},
	} {
		rr := requestAPIBody(api, http.MethodPost, path, repo.owner.token, bad.body)
		if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), bad.want) {
			t.Errorf("POST %s: %d %s, want 422 mentioning %q", bad.body, rr.Code, rr.Body.String(), bad.want)
		}
	}

	for i := range service.MaxPushMirrorsPerRepo {
		body := `{"remote_url":"https://example.com/` + strconv.Itoa(i) + `.git"}`
		if rr := requestAPIBody(api, http.MethodPost, path, repo.owner.token, body); rr.Code != http.StatusCreated {
			t.Fatalf("POST #%d: %d %s", i+1, rr.Code, rr.Body.String())
		}
	}
	rr := requestAPIBody(api, http.MethodPost, path, repo.owner.token, `{"remote_url":"https://example.com/eleven.git"}`)
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "at most 10") {
		t.Errorf("11th POST: %d %s, want 422 naming the cap", rr.Code, rr.Body.String())
	}
}

func TestPushMirrorAPI_NeedsManage(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newMirrorAPIRouter(t, db, t.TempDir())
	repo := seedOwnedRepo(t, db, false)
	writer := seedSignedInUser(t, db)
	testutil.Exec(t, db, `INSERT INTO permissions (user_id, repo_id, role) VALUES ($1, $2, 'writer')`, writer.id, repo.id)
	path := "/api/v1/repos" + repo.path + "/push-mirrors"
	rr := requestAPIBody(api, http.MethodPost, path, repo.owner.token, `{"remote_url":"https://example.com/a.git"}`)
	var created pushMirrorResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &created)
	one := path + "/" + strconv.FormatInt(created.ID, 10)

	for _, c := range []struct{ method, path string }{
		{http.MethodGet, path}, {http.MethodPost, path}, {http.MethodPatch, one}, {http.MethodDelete, one}, {http.MethodPost, one + "/sync"},
	} {
		if rr := requestAPIBody(api, c.method, c.path, writer.token, `{"remote_url":"https://example.com/b.git"}`); rr.Code != http.StatusForbidden {
			t.Errorf("writer %s %s: want 403, got %d", c.method, c.path, rr.Code)
		}
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM push_mirrors WHERE repo_id = $1`, repo.id).Scan(&n)
	if n != 1 {
		t.Errorf("push mirrors = %d after the writer's attempts, want the owner's one", n)
	}

	if strings.Contains(requestAPI(api, http.MethodGet, repo.path+"/settings", writer.token).Body.String(), `id="push-mirrors"`) {
		t.Error("a writer's settings page shows the push mirrors card")
	}
}

func TestPushMirrorSettings_Card(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newMirrorAPIRouter(t, db, t.TempDir())
	repo := seedOwnedRepo(t, db, false)
	path := "/api/v1/repos" + repo.path + "/push-mirrors"
	if rr := requestAPIBody(api, http.MethodPost, path, repo.owner.token,
		`{"remote_url":"https://example.com/backup.git","auth_username":"bot","auth_token":"ghp_s3cret"}`); rr.Code != http.StatusCreated {
		t.Fatalf("seed: %d %s", rr.Code, rr.Body.String())
	}

	body := requestAPI(api, http.MethodGet, repo.path+"/settings", repo.owner.token).Body.String()
	for _, want := range []string{`id="push-mirrors"`, "Push mirrors", "example.com/backup", `value="bot"`, "Stored · enter a new one to replace it",
		"Waiting for the first sync", "Keep diverged refs", `href="#push-mirrors"`, "Add push mirror"} {
		if !strings.Contains(body, want) {
			t.Errorf("settings page lacks %q", want)
		}
	}
	if strings.Contains(body, "ghp_s3cret") {
		t.Error("the settings page shows the token")
	}
}

func TestPushMirrorSettings_FormSave(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newMirrorAPIRouter(t, db, t.TempDir())
	repo := seedOwnedRepo(t, db, false)
	path := "/api/v1/repos" + repo.path + "/push-mirrors"

	rr := postForm(t, api, repo.owner.token, path, url.Values{"remote_url": {"https://example.com/a.git"}, "interval": {"1h"}})
	if rr.Code != http.StatusCreated {
		t.Fatalf("form POST: %d %s", rr.Code, rr.Body.String())
	}
	var created pushMirrorResponse
	_ = json.Unmarshal(rr.Body.Bytes(), &created)
	if created.SyncOnPush || created.KeepDivergentRefs {
		t.Errorf("an unticked form stored %+v, want both options off", created)
	}
}
