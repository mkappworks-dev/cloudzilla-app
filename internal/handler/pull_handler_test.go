package handler_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func newPullHandler(db *sql.DB) *handler.Handler {
	cfg := &config.Config{
		Auth: config.AuthConfig{
			JWTSecret:  testJWTSecret,
			JWTExpiry:  24 * time.Hour,
			CookieName: testCookieName,
		},
	}
	userSvc := service.NewUserService(store.NewUserStore(db), cfg.Auth)
	repoSvc := service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{})
	emailSvc := service.NewEmailService(config.SMTPConfig{})
	notifSvc := service.NewNotificationService(store.NewNotificationStore(db), store.NewWatchStore(db), repoSvc, emailSvc, userSvc)
	svc := &service.Services{
		Project:      service.NewProjectService(store.NewProjectStore(db), repoSvc),
		User:         userSvc,
		Repo:         repoSvc,
		RefAccess:    service.NewRefAccessService(store.NewInviteListStore(db), repoSvc, nil),
		Pull:         service.NewPullService(store.NewPullStore(db), store.NewRepoStore(db), repoSvc),
		Webhook:      service.NewWebhookService(store.NewWebhookStore(db), config.WebhookConfig{}),
		Event:        service.NewEventService(store.NewEventStore(db), store.NewUserStore(db), store.NewRepoStore(db)),
		Notification: notifSvc,
		Code:         service.NewCodeService(config.GitConfig{}),
		Assignee:     service.NewAssigneeService(store.NewAssigneeStore(db), store.NewRepoStore(db), store.NewIssueStore(db), store.NewPullStore(db), store.NewUserStore(db)),
		AuditLog:     service.NewAuditService(store.NewAuditLogStore(db)),
		SiteSetting:  service.NewSiteSettingService(store.NewSiteSettingStore(db), store.NewUserStore(db)),
	}
	svc.HeadGrant = service.NewHeadGrantService(store.NewPullStore(db), repoSvc, svc.RefAccess, svc.Code, service.NewPullEventService(store.NewPullEventStore(db)), svc.AuditLog)
	return handler.New(svc, cfg)
}

func pullRouter(h *handler.Handler) *chi.Mux {
	r := chi.NewRouter()
	r.Get("/api/v1/repos/{owner}/{repo}/pulls", h.ListPulls)
	r.Post("/api/v1/repos/{owner}/{repo}/pulls", h.CreatePull)
	r.Patch("/api/v1/repos/{owner}/{repo}/pulls/{number}", h.UpdatePull)
	return r
}

func pullRouterWithAuth(h *handler.Handler) http.Handler {
	return middleware.Auth(testJWTSecret, testCookieName, nil, nil, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "unauthorized", http.StatusUnauthorized) })(pullRouter(h))
}

func createPullBody(title, head, base string, draft bool) *bytes.Buffer {
	b, _ := json.Marshal(map[string]any{"title": title, "head_branch": head, "base_branch": base, "is_draft": draft})
	return bytes.NewBuffer(b)
}

func TestCreatePull_NoAuth_401(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newPullHandler(db)
	router := pullRouterWithAuth(h)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/repos/owner/repo/pulls",
		createPullBody("My PR", "feature", "main", false))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d", rr.Code)
	}
}

func TestUpdatePull_NoAuth_401(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newPullHandler(db)
	router := pullRouterWithAuth(h)

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/repos/owner/repo/pulls/1",
		strings.NewReader(`{"state":"closed"}`))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d", rr.Code)
	}
}
