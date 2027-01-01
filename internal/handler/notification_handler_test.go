package handler_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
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

func newNotifHandler(db *sql.DB) *handler.Handler {
	cfg := &config.Config{
		Auth: config.AuthConfig{
			JWTSecret:  testJWTSecret,
			JWTExpiry:  24 * time.Hour,
			CookieName: testCookieName,
		},
	}
	userSvc := service.NewUserService(store.NewUserStore(db), cfg.Auth)
	svc := &service.Services{
		Notification: service.NewNotificationService(
			store.NewNotificationStore(db),
			store.NewWatchStore(db),
			service.NewRepoService(store.NewRepoStore(db), store.NewUserStore(db), store.NewOrgStore(db), nil, nil, config.GitConfig{}),
			service.NewEmailService(config.SMTPConfig{}),
			userSvc,
		),
		SiteSetting: service.NewSiteSettingService(store.NewSiteSettingStore(db), store.NewUserStore(db)),
		AuditLog:    service.NewAuditService(store.NewAuditLogStore(db)),
	}
	return handler.New(svc, cfg)
}

func notifRouter(h *handler.Handler) *chi.Mux {
	r := chi.NewRouter()
	r.Patch("/api/v1/notifications/{id}/read", h.MarkNotificationRead)
	r.Post("/api/v1/notifications/read-all", h.MarkAllNotificationsRead)
	r.Get("/api/v1/notifications/unread-count", h.GetUnreadCount)
	return r
}

func notifRouterWithAuth(h *handler.Handler) http.Handler {
	return middleware.Auth(testJWTSecret, testCookieName, nil, nil, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "unauthorized", http.StatusUnauthorized) })(notifRouter(h))
}

func TestGetUnreadCount_NoAuth_401(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newNotifHandler(db)
	router := notifRouterWithAuth(h)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/notifications/unread-count", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d", rr.Code)
	}
}

func TestMarkAllNotificationsRead_NoAuth_401(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newNotifHandler(db)
	router := notifRouterWithAuth(h)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/notifications/read-all", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Errorf("want 401, got %d", rr.Code)
	}
}
