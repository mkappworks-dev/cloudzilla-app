package handler

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func newBrokenGitHandler() *Handler {
	db, _ := sql.Open("pgx", "postgres://localhost:1/nonexistent?connect_timeout=1")
	stores := &store.Stores{
		Repo:        store.NewRepoStore(db),
		User:        store.NewUserStore(db),
		Org:         store.NewOrgStore(db),
		AccessToken: store.NewAccessTokenStore(db),
	}
	cfg := &config.Config{}
	svc := &service.Services{
		Repo:        service.NewRepoService(stores.Repo, stores.User, stores.Org, nil, nil, cfg.Git),
		AccessToken: service.NewAccessTokenService(stores.AccessToken, stores.User),
	}
	return New(svc, cfg)
}

func newRealGitHandler(t *testing.T) (*Handler, *sql.DB) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN not set; skipping integration test")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := db.Ping(); err != nil {
		t.Fatalf("ping test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	authCfg := config.AuthConfig{
		JWTSecret:  "test-git-secret-32bytes-minimum!",
		JWTExpiry:  24 * time.Hour,
		CookieName: "cz_token_test",
	}
	cfg := &config.Config{Auth: authCfg}
	stores := &store.Stores{
		Repo:        store.NewRepoStore(db),
		User:        store.NewUserStore(db),
		Org:         store.NewOrgStore(db),
		AccessToken: store.NewAccessTokenStore(db),
		SiteSetting: store.NewSiteSettingStore(db),
		AuditLog:    store.NewAuditLogStore(db),
	}
	svc := &service.Services{
		Repo:        service.NewRepoService(stores.Repo, stores.User, stores.Org, nil, nil, cfg.Git),
		AccessToken: service.NewAccessTokenService(stores.AccessToken, stores.User),
		User:        service.NewUserService(stores.User, authCfg),
		SiteSetting: service.NewSiteSettingService(stores.SiteSetting, stores.User),
		AuditLog:    service.NewAuditService(stores.AuditLog),
	}
	return New(svc, cfg), db
}

func gitInfoRefsRouter(h *Handler) *chi.Mux {
	r := chi.NewRouter()
	r.Get("/{owner}/{repo}/info/refs", h.GitInfoRefs)
	return r
}

func seedGitUser(t *testing.T, db *sql.DB, suffix string) (int64, string) {
	t.Helper()
	username := "gitu_" + suffix
	var id int64
	err := db.QueryRowContext(context.Background(),
		`INSERT INTO users (username, email, password_hash, is_superadmin)
		 VALUES ($1, $2, 'x', false) RETURNING id`,
		username, username+"@test.invalid",
	).Scan(&id)
	if err != nil {
		t.Fatalf("seedGitUser: %v", err)
	}
	t.Cleanup(func() {
		testutil.Exec(t, db, `DELETE FROM users WHERE id = $1`, id)
	})
	return id, username
}

func seedGitRepo(t *testing.T, db *sql.DB, ownerID int64, ownerName, suffix string, private bool) (int64, string) {
	t.Helper()
	repoName := "gitr_" + suffix
	var repoID int64
	err := db.QueryRowContext(context.Background(),
		`INSERT INTO repositories (owner_id, owner_name, name, description, private)
		 VALUES ($1, $2, $3, '', $4) RETURNING id`,
		ownerID, ownerName, repoName, private,
	).Scan(&repoID)
	if err != nil {
		t.Fatalf("seedGitRepo: %v", err)
	}
	t.Cleanup(func() {
		testutil.Exec(t, db, `DELETE FROM repositories WHERE id = $1`, repoID)
	})
	return repoID, repoName
}

func TestResolveGitUser_NoAuth_ReturnsNil(t *testing.T) {
	h := newBrokenGitHandler()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if gu, err := h.resolveGitUser(req); gu != nil || err != nil {
		t.Errorf("expected nil without any auth, got %+v, %v", gu, err)
	}
}

func TestResolveGitUser_BasicAuth_NoCZPPrefix_ReturnsNil(t *testing.T) {
	h := newBrokenGitHandler()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("alice", "plainpassword")
	if gu, err := h.resolveGitUser(req); gu != nil || err != nil {
		t.Errorf("expected nil for non-czp_ password, got %+v, %v", gu, err)
	}
}

// The broken DB makes AccessToken.Validate return an error, simulating an unknown token.
func TestResolveGitUser_BasicAuth_CZPPrefix_InvalidToken_ReturnsNil(t *testing.T) {
	h := newBrokenGitHandler()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("alice", "czp_invalidtoken0000000000000000000000000000000000000000000000000")
	if gu, err := h.resolveGitUser(req); gu != nil || err != nil {
		t.Errorf("expected nil for invalid PAT with broken DB, got %+v, %v", gu, err)
	}
}

// An unknown repository gets the same 401 challenge a private one gets.
func TestGitInfoRefs_UnknownRepo_NoAuth_401(t *testing.T) {
	h, _ := newRealGitHandler(t)
	router := gitInfoRefsRouter(h)

	req := httptest.NewRequest(http.MethodGet,
		"/nobody/nonexistentrepo/info/refs?service=git-upload-pack", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d: %s", rr.Code, rr.Body.String())
	}
}

// The challenge prompts the git CLI to ask for credentials.
func TestGitInfoRefs_PrivateRepo_UploadPack_NoAuth_401(t *testing.T) {
	h, db := newRealGitHandler(t)
	suffix := testutil.UniqueSuffix(t) + "_priv"
	ownerID, ownerName := seedGitUser(t, db, suffix)
	_, repoName := seedGitRepo(t, db, ownerID, ownerName, suffix, true)

	router := gitInfoRefsRouter(h)
	url := fmt.Sprintf("/%s/%s/info/refs?service=git-upload-pack", ownerName, repoName)
	req := httptest.NewRequest(http.MethodGet, url, nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401 for private repo without auth, got %d: %s", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("WWW-Authenticate") == "" {
		t.Error("expected WWW-Authenticate header on 401 response")
	}
}

func TestGitInfoRefs_PublicRepo_ReceivePack_NoAuth_401(t *testing.T) {
	h, db := newRealGitHandler(t)
	suffix := testutil.UniqueSuffix(t) + "_pub"
	ownerID, ownerName := seedGitUser(t, db, suffix)
	_, repoName := seedGitRepo(t, db, ownerID, ownerName, suffix, false)

	router := gitInfoRefsRouter(h)
	url := fmt.Sprintf("/%s/%s/info/refs?service=git-receive-pack", ownerName, repoName)
	req := httptest.NewRequest(http.MethodGet, url, nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401 for receive-pack without auth, got %d: %s", rr.Code, rr.Body.String())
	}
}

// A public repo is used so the request can reach the service-param check.
func TestGitInfoRefs_InvalidService_400(t *testing.T) {
	h, db := newRealGitHandler(t)
	suffix := testutil.UniqueSuffix(t) + "_svc"
	ownerID, ownerName := seedGitUser(t, db, suffix)
	_, repoName := seedGitRepo(t, db, ownerID, ownerName, suffix, false)

	router := gitInfoRefsRouter(h)
	url := fmt.Sprintf("/%s/%s/info/refs?service=git-fake-pack", ownerName, repoName)
	req := httptest.NewRequest(http.MethodGet, url, nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("want 400 for invalid service, got %d: %s", rr.Code, rr.Body.String())
	}
}

// A 401 would make git drop the stored credential; a 403 keeps it for after unsuspension.
func TestGitInfoRefs_SuspendedUsersPAT_Forbidden(t *testing.T) {
	h, db := newRealGitHandler(t)
	sfx := testutil.UniqueSuffix(t)
	userID, username := seedGitUser(t, db, "susp_"+sfx)
	_, repoName := seedGitRepo(t, db, userID, username, "susp_"+sfx, true)
	raw, _, err := h.Services.AccessToken.Generate(context.Background(), userID, "git", []string{model.ScopeRepoRead}, nil)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	testutil.Exec(t, db, `UPDATE users SET suspended_at = NOW() WHERE id = $1`, userID)

	req := httptest.NewRequest(http.MethodGet, "/"+username+"/"+repoName+"/info/refs?service=git-upload-pack", nil)
	req.SetBasicAuth(username, raw)
	rr := httptest.NewRecorder()
	gitInfoRefsRouter(h).ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Errorf("want 403, got %d: %s", rr.Code, rr.Body.String())
	}
}
