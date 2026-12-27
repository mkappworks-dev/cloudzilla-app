package handler_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/handler"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func newRepoHandler(t *testing.T, db *sql.DB) *handler.Handler {
	t.Helper()
	cfg := &config.Config{
		Auth: config.AuthConfig{
			JWTSecret:  testJWTSecret,
			JWTExpiry:  24 * time.Hour,
			CookieName: testCookieName,
		},
		Git: config.GitConfig{ReposRoot: t.TempDir()},
	}
	userSvc := service.NewUserService(store.NewUserStore(db), cfg.Auth)
	repoSvc := service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, cfg.Git)
	svc := &service.Services{
		User:        userSvc,
		Repo:        repoSvc,
		RefAccess:   service.NewRefAccessService(store.NewInviteListStore(db), repoSvc, nil),
		AuditLog:    service.NewAuditService(store.NewAuditLogStore(db)),
		SiteSetting: service.NewSiteSettingService(store.NewSiteSettingStore(db), store.NewUserStore(db)),
	}
	return handler.New(svc, cfg)
}

func repoAPIRouter(h *handler.Handler) *chi.Mux {
	r := chi.NewRouter()
	r.Get("/api/v1/repos", h.ListRepos)
	r.Post("/api/v1/repos", h.CreateRepo)
	r.Get("/api/v1/repos/{owner}/{repo}", h.GetRepo)
	r.Get("/api/v1/users/{username}/repos", h.ListUserRepos)
	return r
}

func repoAPIRouterWithAuth(h *handler.Handler) http.Handler {
	return middleware.Auth(testJWTSecret, testCookieName, nil, nil, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "unauthorized", http.StatusUnauthorized) })(repoAPIRouter(h))
}

func repoCreateBody(name, description string, private bool) *bytes.Buffer {
	b, _ := json.Marshal(map[string]any{"name": name, "description": description, "private": private})
	return bytes.NewBuffer(b)
}

func TestCreateRepo_NoAuth_401(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newRepoHandler(t, db)
	router := repoAPIRouterWithAuth(h)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/repos",
		repoCreateBody("myrepo", "desc", false))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d", rr.Code)
	}
}

func TestCreateRepo_ValidAuth_201(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix

	h := newRepoHandler(t, db)
	router := repoAPIRouterWithAuth(h)
	token := makeIssueJWT(t, ownerID, ownerName)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/repos",
		repoCreateBody("newrepo_"+suffix, "Test repo", false))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var body map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if id, _ := body["id"].(float64); id == 0 {
		t.Error("created repo must have non-zero ID")
	}
}

func TestCreateRepo_InvalidName_422(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	token := makeIssueJWT(t, ownerID, "testuser_"+suffix)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/repos", repoCreateBody("bad name "+suffix, "", false))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	repoAPIRouterWithAuth(newRepoHandler(t, db)).ServeHTTP(rr, req)

	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("an invalid name is a client error; want 422, got %d: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "Repository names can use letters") {
		t.Errorf("want the repository name rule; body: %s", rr.Body.String())
	}
}

func TestCreateRepo_LegacyUnsafeOwner_422AndWarns(t *testing.T) {
	db := testutil.OpenTestDB(t)
	legacyName := "*_" + testutil.UniqueSuffix(t)
	var legacyID int64
	if err := db.QueryRow(`INSERT INTO users (username, email, password_hash) VALUES ($1, $2, 'x') RETURNING id`,
		legacyName, "legacy_"+testutil.UniqueSuffix(t)+"@test.invalid").Scan(&legacyID); err != nil {
		t.Fatalf("seed legacy user: %v", err)
	}
	t.Cleanup(func() { testutil.DeleteUsers(t, db, legacyID) })
	logs := captureLogs(t)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/repos", repoCreateBody("copy", "", false))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+makeIssueJWT(t, legacyID, legacyName))
	rr := httptest.NewRecorder()
	repoAPIRouterWithAuth(newRepoHandler(t, db)).ServeHTTP(rr, req)

	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "can't be created") {
		t.Errorf("want 422 with the unsafe path message, got %d %s", rr.Code, rr.Body)
	}
	if level := loggedLevel(t, logs, "create repo: unsafe repository path"); level != "WARN" {
		t.Errorf("want a WARN log, got %s", level)
	}
}

func TestCreateRepo_TakenName_422(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	cfg := &config.Config{
		Auth: config.AuthConfig{JWTSecret: testJWTSecret, JWTExpiry: 24 * time.Hour, CookieName: testCookieName},
		Git:  config.GitConfig{ReposRoot: t.TempDir()},
	}
	router := repoAPIRouterWithAuth(handler.New(service.New(store.New(db), cfg), cfg))
	token := makeIssueJWT(t, ownerID, "testuser_"+suffix)
	post := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/repos", repoCreateBody("taken", "", false))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}

	if rr := post(); rr.Code != http.StatusCreated {
		t.Fatalf("first create: want 201, got %d: %s", rr.Code, rr.Body.String())
	}
	rr := post()
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "already exists") {
		t.Errorf("second create: want 422 naming the conflict, got %d: %s", rr.Code, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), `"field":"name"`) {
		t.Errorf("the conflict must name the name field so the form can mark it; body: %s", rr.Body.String())
	}
}

// A JWT outlives its account, and the freed username can be registered again.
func TestCreateRepo_DeletedAccountsTokenCannotCreateForTheNameHolder(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	name := "testuser_" + suffix
	goneID := testutil.SeedUser(t, db, suffix)
	token := makeIssueJWT(t, goneID, name)
	testutil.DeleteUsers(t, db, goneID)
	var heirID int64
	if err := db.QueryRow(
		`INSERT INTO users (username, email, password_hash) VALUES ($1, $2, 'x') RETURNING id`,
		name, "heir_"+suffix+"@test.invalid",
	).Scan(&heirID); err != nil {
		t.Fatalf("register the freed name: %v", err)
	}
	t.Cleanup(func() { testutil.DeleteUsers(t, db, heirID) })
	cfg := &config.Config{
		Auth: config.AuthConfig{JWTSecret: testJWTSecret, JWTExpiry: 24 * time.Hour, CookieName: testCookieName},
		Git:  config.GitConfig{ReposRoot: t.TempDir()},
	}
	router := repoAPIRouterWithAuth(handler.New(service.New(store.New(db), cfg), cfg))

	req := httptest.NewRequest(http.MethodPost, "/api/v1/repos", repoCreateBody("planted", "", false))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code == http.StatusCreated {
		t.Errorf("deleted account's token created a repo: %s", rr.Body.String())
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM repositories WHERE owner_id = $1`, heirID).Scan(&n); err != nil {
		t.Fatalf("count repos: %v", err)
	}
	if n != 0 {
		t.Errorf("the name's new holder owns %d repos it never created", n)
	}
}

func TestGetRepo_ExistingRepo_200(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoName := "testrepo_" + suffix
	testutil.SeedRepo(t, db, ownerID, ownerName, suffix)

	h := newRepoHandler(t, db)
	router := repoAPIRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/repos/"+ownerName+"/"+repoName, nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var body map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["name"] != repoName {
		t.Errorf("want repo name %q, got %v", repoName, body["name"])
	}
}

func TestGetRepo_UnknownRepo_404(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newRepoHandler(t, db)
	router := repoAPIRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/repos/nobody/nonexistent", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Errorf("want 404, got %d", rr.Code)
	}
}

func TestListUserRepos_ReturnsRepos(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	testutil.SeedRepo(t, db, ownerID, ownerName, suffix)

	h := newRepoHandler(t, db)
	router := repoAPIRouter(h)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/users/"+ownerName+"/repos", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rr.Code, rr.Body.String())
	}
	body := strings.TrimSpace(rr.Body.String())
	if !strings.HasPrefix(body, "[") {
		t.Errorf("want JSON array, got: %s", body)
	}
}

func TestRestoreRepo_NameTaken_422(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	owner := "testuser_" + suffix
	root := t.TempDir()
	cfg := &config.Config{
		Auth: config.AuthConfig{JWTSecret: testJWTSecret, JWTExpiry: 24 * time.Hour, CookieName: testCookieName},
		Git:  config.GitConfig{ReposRoot: root},
	}
	services := service.New(store.New(db), cfg)
	repo, err := services.Repo.Create(ctx, ownerID, owner, "back", "", false, service.RepoInitOptions{})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := services.Repo.Delete(ctx, repo.ID, ownerID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := os.Mkdir(filepath.Join(root, owner, "back.git"), 0o755); err != nil {
		t.Fatalf("occupy the name: %v", err)
	}

	r := chi.NewRouter()
	r.Post("/api/v1/repos/{owner}/{repo}/restore", handler.New(services, cfg).RestoreRepo)
	router := middleware.Auth(testJWTSecret, testCookieName, nil, nil, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "unauthorized", http.StatusUnauthorized) })(r)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/repos/"+owner+"/back/restore", nil)
	req.Header.Set("Authorization", "Bearer "+makeIssueJWT(t, ownerID, owner))
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "already exists") {
		t.Errorf("want 422 naming the conflict, got %d: %s", rr.Code, rr.Body.String())
	}
}
