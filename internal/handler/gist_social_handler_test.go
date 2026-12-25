package handler_test

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestGistReuseAndComments(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newPageHandler(t, db)
	r := chi.NewRouter()
	r.Get("/gists/{id}/raw/*", h.RawGistFile)
	r.Get("/gists/{id}/archive.zip", h.GistArchive)
	r.Post("/api/v1/gists/{id}/fork", h.ForkGist)
	r.Post("/api/v1/gists/{id}/star", h.StarGist)
	r.Post("/api/v1/gists/{id}/comments", h.CreateGistComment)
	router := middleware.OptionalAuth(testJWTSecret, testCookieName, nil, nil)(r)

	owner, other := seedSignedInUser(t, db), seedSignedInUser(t, db)
	gists := service.NewGistService(store.NewGistStore(db))
	create := func(public bool) *model.Gist {
		t.Helper()
		g, err := gists.Create(context.Background(), owner.id, owner.name, "d", public,
			[]model.GistFile{{Filename: "../../etc/evil.sh", Content: "<script>"}})
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	public, private := create(true), create(false)

	get := func(path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}

	for _, path := range []string{"/raw/..%2F..%2Fetc%2Fevil.sh", "/archive.zip"} {
		if rr := get("/gists/"+private.ID+path, other.token); rr.Code != http.StatusNotFound {
			t.Errorf("private %s as another user = %d, want 404", path, rr.Code)
		}
	}
	for _, path := range []string{"/fork", "/star", "/comments"} {
		rr := postForm(t, router, other.token, "/api/v1/gists/"+private.ID+path, url.Values{"body": {"hi"}})
		if rr.Code != http.StatusNotFound {
			t.Errorf("private %s as another user = %d, want 404", path, rr.Code)
		}
	}

	rr := get("/gists/"+public.ID+"/raw/..%2F..%2Fetc%2Fevil.sh", "")
	if rr.Code != http.StatusOK || rr.Body.String() != "<script>" || !strings.HasPrefix(rr.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("raw = %d %q %q", rr.Code, rr.Header().Get("Content-Type"), rr.Body.String())
	}

	zipped := get("/gists/"+public.ID+"/archive.zip", "").Body.Bytes()
	zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil {
		t.Fatal(err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != "etc/evil.sh" {
		t.Errorf("zip entries = %v, want etc/evil.sh", zr.File)
	}

	if rr := postForm(t, router, owner.token, "/api/v1/gists/"+public.ID+"/fork", nil); rr.Code != http.StatusBadRequest {
		t.Errorf("fork own gist = %d, want 400", rr.Code)
	}
	if rr := postForm(t, router, other.token, "/api/v1/gists/"+public.ID+"/fork", nil); rr.Code != http.StatusCreated {
		t.Errorf("fork = %d: %s", rr.Code, rr.Body)
	}
	if rr := postForm(t, router, other.token, "/api/v1/gists/"+public.ID+"/comments", url.Values{"body": {"  "}}); rr.Code != http.StatusBadRequest {
		t.Errorf("empty comment = %d, want 400", rr.Code)
	}
	postForm(t, router, other.token, "/api/v1/gists/"+public.ID+"/star", nil)
	postForm(t, router, other.token, "/api/v1/gists/"+public.ID+"/star", nil)
	got, err := gists.Social(context.Background(), public.ID, other.id)
	if err != nil || got != (model.GistSocial{Stars: 1, Forks: 1, Starred: true}) {
		t.Errorf("social = %+v, %v", got, err)
	}
}

func TestGistPages_NameTheFileAndTheOwner(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newPageHandler(t, db)
	r := chi.NewRouter()
	r.Get("/gists", h.PageGists)
	r.Get("/gists/{id}", h.PageGistDetail)
	router := middleware.OptionalAuth(testJWTSecret, testCookieName, nil, nil)(r)
	owner, other := seedSignedInUser(t, db), seedSignedInUser(t, db)
	gists := service.NewGistService(store.NewGistStore(db))
	var id string
	for _, file := range []string{"flush.go", "flush.py"} {
		g, err := gists.Create(context.Background(), owner.id, owner.name, "Quick flush helper", true, []model.GistFile{{Filename: file, Content: "x"}})
		if err != nil {
			t.Fatal(err)
		}
		id = g.ID
	}

	list := requestAPI(router, http.MethodGet, "/gists", other.token).Body.String()
	for _, file := range []string{">flush.go<", ">flush.py<"} {
		if !strings.Contains(list, file) {
			t.Errorf("gist list lacks %s", file)
		}
	}
	detail := requestAPI(router, http.MethodGet, "/gists/"+id, other.token).Body.String()
	header, _, _ := strings.Cut(detail, `id="main-content"`)
	if !strings.Contains(header, ">"+owner.name+"<") {
		t.Error("the header of another person's gist doesn't name its owner")
	}
}
