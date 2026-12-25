package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/handler"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestFileViewed_PutAndDeleteNeedSignIn(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	seedOpenPull(t, db, repo)
	base := "/api/v1/repos" + repo.path + "/pulls/1/viewed_files"
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		rr := requestAPIBody(api, method, base, "not-a-session", `{"path":"a.go","blob":"`+strings.Repeat("a", 40)+`"}`)
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("%s without a session: want 401, got %d %s", method, rr.Code, rr.Body.String())
		}
	}
}

func TestFileViewed_HandlerAnswers401WithoutClaims(t *testing.T) {
	for name, serve := range map[string]http.HandlerFunc{"PUT": (&handler.Handler{}).MarkFileViewed, "DELETE": (&handler.Handler{}).UnmarkFileViewed} {
		rr := httptest.NewRecorder()
		serve(rr, httptest.NewRequest(http.MethodPut, "/", nil))
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("%s handler without claims: want 401, got %d", name, rr.Code)
		}
	}
}

func TestFileViewed_AnyReaderMarksInAnyStateIncludingArchived(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	pullID := seedOpenPull(t, db, repo)
	testutil.Exec(t, db, `UPDATE pull_requests SET state = 'merged' WHERE id = $1`, pullID)
	testutil.Exec(t, db, `UPDATE repositories SET is_archived = true WHERE id = $1`, repo.id)
	reader := seedSignedInUser(t, db)
	base := "/api/v1/repos" + repo.path + "/pulls/1/viewed_files"
	blob := strings.Repeat("a", 40)

	rr := requestAPIBody(api, http.MethodPut, base, reader.token, `{"path":"a.go","blob":"`+blob+`"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("PUT as a reader on a merged pull request in an archived repo: want 200, got %d %s", rr.Code, rr.Body.String())
	}
	var stored string
	if err := db.QueryRow(`SELECT blob_sha FROM pull_file_views WHERE pull_id = $1 AND user_id = $2 AND path = 'a.go'`, pullID, reader.id).Scan(&stored); err != nil || stored != blob {
		t.Fatalf("stored blob = %q, %v; want the one sent", stored, err)
	}

	rr = requestAPIBody(api, http.MethodDelete, base, reader.token, `{"path":"a.go"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("DELETE: want 200, got %d %s", rr.Code, rr.Body.String())
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pull_file_views WHERE pull_id = $1`, pullID).Scan(&n); err != nil || n != 0 {
		t.Errorf("marks after DELETE = %d, %v; want 0", n, err)
	}
}

func TestFileViewed_HTMXFormReturnsNoContent(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	pullID := seedOpenPull(t, db, repo)
	reader := seedSignedInUser(t, db)
	blob := strings.Repeat("c", 40)

	rr := hxRequest(api, http.MethodPut, "/api/v1/repos"+repo.path+"/pulls/1/viewed_files?path=dir%2Fa.go&blob="+blob, reader.token)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("HTMX PUT: want 204, got %d %s", rr.Code, rr.Body.String())
	}
	var stored string
	if err := db.QueryRow(`SELECT blob_sha FROM pull_file_views WHERE pull_id = $1 AND path = 'dir/a.go'`, pullID).Scan(&stored); err != nil || stored != blob {
		t.Fatalf("stored = %q, %v", stored, err)
	}
	rr = hxRequest(api, http.MethodDelete, "/api/v1/repos"+repo.path+"/pulls/1/viewed_files?path=dir%2Fa.go", reader.token)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("HTMX DELETE: want 204, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestFileViewed_RefusesBadInputAndUnreadableRepos(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, true)
	seedOpenPull(t, db, repo)
	stranger := seedSignedInUser(t, db)
	base := "/api/v1/repos" + repo.path + "/pulls/1/viewed_files"

	if rr := requestAPIBody(api, http.MethodPut, base, stranger.token, `{"path":"a.go","blob":"`+strings.Repeat("a", 40)+`"}`); rr.Code != http.StatusNotFound {
		t.Errorf("a private repo the user cannot read: want 404, got %d", rr.Code)
	}
	if rr := requestAPIBody(api, http.MethodPut, base, repo.owner.token, `{"path":"a.go","blob":"nope"}`); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("bad blob: want 422, got %d %s", rr.Code, rr.Body.String())
	}
	if rr := requestAPIBody(api, http.MethodPut, base, repo.owner.token, `{"blob":"`+strings.Repeat("a", 40)+`"}`); rr.Code != http.StatusBadRequest {
		t.Errorf("missing path: want 400, got %d %s", rr.Code, rr.Body.String())
	}
	if rr := requestAPIBody(api, http.MethodPut, "/api/v1/repos"+repo.path+"/pulls/99/viewed_files", repo.owner.token, `{"path":"a.go","blob":"`+strings.Repeat("a", 40)+`"}`); rr.Code != http.StatusNotFound {
		t.Errorf("missing pull request: want 404, got %d", rr.Code)
	}
}

func hxRequest(h http.Handler, method, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("HX-Request", "true")
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}
