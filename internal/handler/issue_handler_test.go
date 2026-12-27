package handler_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/handler"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func newIssueHandler(db *sql.DB) *handler.Handler {
	cfg := &config.Config{
		Auth: config.AuthConfig{
			JWTSecret:  testJWTSecret,
			JWTExpiry:  24 * time.Hour,
			CookieName: testCookieName,
		},
	}
	stores := &store.Stores{
		User:         store.NewUserStore(db),
		Repo:         store.NewRepoStore(db),
		Issue:        store.NewIssueStore(db),
		Webhook:      store.NewWebhookStore(db),
		Notification: store.NewNotificationStore(db),
		Watch:        store.NewWatchStore(db),
		Event:        store.NewEventStore(db),
		Org:          store.NewOrgStore(db),
		SiteSetting:  store.NewSiteSettingStore(db),
		AuditLog:     store.NewAuditLogStore(db),
	}
	userSvc := service.NewUserService(stores.User, cfg.Auth)
	repoSvc := service.NewRepoService(stores.Repo, stores.User, stores.Org, nil, nil, config.GitConfig{})
	emailSvc := service.NewEmailService(config.SMTPConfig{})
	svc := &service.Services{
		Project:      service.NewProjectService(store.NewProjectStore(db), repoSvc),
		User:         userSvc,
		Repo:         repoSvc,
		RefAccess:    service.NewRefAccessService(store.NewInviteListStore(db), repoSvc, nil),
		Issue:        service.NewIssueService(stores.Issue, stores.Repo, store.NewPullStore(db), repoSvc).WithEventStore(store.NewIssueEventStore(db)),
		Webhook:      service.NewWebhookService(stores.Webhook, config.WebhookConfig{}),
		Notification: service.NewNotificationService(stores.Notification, stores.Watch, repoSvc, emailSvc, userSvc),
		Event:        service.NewEventService(stores.Event, stores.User, stores.Repo),
		SiteSetting:  service.NewSiteSettingService(stores.SiteSetting, stores.User),
		AuditLog:     service.NewAuditService(stores.AuditLog),
	}
	return handler.New(svc, cfg)
}

func makeIssueJWT(t *testing.T, userID int64, username string) string {
	t.Helper()
	claims := jwt.MapClaims{
		"sub":      float64(userID),
		"username": username,
		"exp":      float64(time.Now().Add(time.Hour).Unix()),
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	s, err := tok.SignedString([]byte(testJWTSecret))
	if err != nil {
		t.Fatalf("makeIssueJWT: %v", err)
	}
	return s
}

func issueRouter(h *handler.Handler) *chi.Mux {
	r := chi.NewRouter()
	r.Get("/api/v1/repos/{owner}/{repo}/issues", h.ListIssues)
	r.Post("/api/v1/repos/{owner}/{repo}/issues", h.CreateIssue)
	r.Get("/api/v1/repos/{owner}/{repo}/issues/{number}", h.GetIssue)
	r.Patch("/api/v1/repos/{owner}/{repo}/issues/{number}", h.UpdateIssue)
	return r
}

func issueRouterWithAuth(h *handler.Handler) http.Handler {
	r := issueRouter(h)
	authMW := middleware.Auth(testJWTSecret, testCookieName, nil, nil, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "unauthorized", http.StatusUnauthorized) })
	return authMW(r)
}

func createIssueBody(title, body, visibility string) *bytes.Buffer {
	b, _ := json.Marshal(map[string]string{"title": title, "body": body, "visibility": visibility})
	return bytes.NewBuffer(b)
}

func TestCreateIssue_NoAuth_401(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newIssueHandler(db)
	router := issueRouterWithAuth(h)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/repos/owner/repo/issues",
		createIssueBody("title", "body", "public"))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d", rr.Code)
	}
}

func TestCreateIssue_ValidAuth_201(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoName := "testrepo_" + suffix
	testutil.SeedRepo(t, db, ownerID, ownerName, suffix)

	h := newIssueHandler(db)
	router := issueRouterWithAuth(h)

	token := makeIssueJWT(t, ownerID, ownerName)
	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/repos/"+ownerName+"/"+repoName+"/issues",
		createIssueBody("Test Issue", "Issue body", "public"))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d: %s", rr.Code, rr.Body.String())
	}

	var body map[string]any
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if id, _ := body["id"].(float64); id == 0 {
		t.Error("created issue must have non-zero ID")
	}
	if body["state"] != "open" {
		t.Errorf("want state open, got %v", body["state"])
	}
}

func TestListIssues_PublicRepo_NoAuth_200(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoName := "testrepo_" + suffix
	testutil.SeedRepo(t, db, ownerID, ownerName, suffix)

	h := newIssueHandler(db)
	router := issueRouter(h)

	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/repos/"+ownerName+"/"+repoName+"/issues", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.HasPrefix(strings.TrimSpace(body), "[") {
		t.Errorf("want JSON array, got: %s", body)
	}
}

func TestUpdateIssue_NoAuth_401(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newIssueHandler(db)
	router := issueRouterWithAuth(h)

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/repos/owner/repo/issues/1",
		strings.NewReader(`{"state":"closed"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d", rr.Code)
	}
}

func TestUpdateIssue_InvalidState_400(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoName := "testrepo_" + suffix
	testutil.SeedRepo(t, db, ownerID, ownerName, suffix)

	h := newIssueHandler(db)
	router := issueRouterWithAuth(h)

	token := makeIssueJWT(t, ownerID, ownerName)
	req := httptest.NewRequest(http.MethodPatch,
		"/api/v1/repos/"+ownerName+"/"+repoName+"/issues/1",
		strings.NewReader(`{"state":"merged"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadRequest {
		t.Errorf("want 400, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestUpdateIssue_CloseIssue_200(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoName := "testrepo_" + suffix
	testutil.SeedRepo(t, db, ownerID, ownerName, suffix)

	h := newIssueHandler(db)
	router := issueRouterWithAuth(h)
	token := makeIssueJWT(t, ownerID, ownerName)

	createReq := httptest.NewRequest(http.MethodPost,
		"/api/v1/repos/"+ownerName+"/"+repoName+"/issues",
		createIssueBody("Closeable Issue", "body", "public"))
	createReq.Header.Set("Content-Type", "application/json")
	createReq.Header.Set("Authorization", "Bearer "+token)
	createRR := httptest.NewRecorder()
	router.ServeHTTP(createRR, createReq)

	if createRR.Code != http.StatusCreated {
		t.Fatalf("create issue: want 201, got %d: %s", createRR.Code, createRR.Body.String())
	}
	var created map[string]any
	if err := json.NewDecoder(createRR.Body).Decode(&created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	number := int(created["number"].(float64))

	closeReq := httptest.NewRequest(http.MethodPatch,
		"/api/v1/repos/"+ownerName+"/"+repoName+"/issues/"+itoa(number),
		strings.NewReader(`{"state":"closed"}`))
	closeReq.Header.Set("Content-Type", "application/json")
	closeReq.Header.Set("Authorization", "Bearer "+token)
	closeRR := httptest.NewRecorder()
	router.ServeHTTP(closeRR, closeReq)

	if closeRR.Code != http.StatusOK {
		t.Fatalf("close issue: want 200, got %d: %s", closeRR.Code, closeRR.Body.String())
	}
	var updated map[string]any
	if err := json.NewDecoder(closeRR.Body).Decode(&updated); err != nil {
		t.Fatalf("decode close response: %v", err)
	}
	if updated["state"] != "closed" {
		t.Errorf("want state closed, got %v", updated["state"])
	}
}

func TestUpdateIssue_CloseReasonIsReturned(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoName := "testrepo_" + suffix
	testutil.SeedRepo(t, db, ownerID, ownerName, suffix)
	router := issueRouterWithAuth(newIssueHandler(db))
	token := makeIssueJWT(t, ownerID, ownerName)
	base := "/api/v1/repos/" + ownerName + "/" + repoName + "/issues"

	send := func(method, path, body string) map[string]any {
		t.Helper()
		var rd io.Reader
		if body != "" {
			rd = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rd)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK && rr.Code != http.StatusCreated {
			t.Fatalf("%s %s: %d %s", method, path, rr.Code, rr.Body.String())
		}
		var out map[string]any
		if err := json.NewDecoder(rr.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	created := send(http.MethodPost, base, createIssueBody("t", "b", "public").String())
	path := base + "/" + itoa(int(created["number"].(float64)))

	if got := send(http.MethodPatch, path, `{"state":"closed","reason":"not_planned"}`)["close_reason"]; got != "not_planned" {
		t.Errorf("PATCH close_reason = %v, want not_planned", got)
	}
	if got := send(http.MethodGet, path, "")["close_reason"]; got != "not_planned" {
		t.Errorf("GET close_reason = %v, want not_planned", got)
	}
	if got, ok := send(http.MethodPatch, path, `{"state":"open"}`)["close_reason"]; ok {
		t.Errorf("reopened issue still has close_reason %v", got)
	}
	if got := send(http.MethodPatch, path, `{"state":"closed"}`)["close_reason"]; got != "completed" {
		t.Errorf("close without reason = %v, want completed", got)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	digits := make([]byte, 0, 10)
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	if neg {
		digits = append([]byte{'-'}, digits...)
	}
	return string(digits)
}
