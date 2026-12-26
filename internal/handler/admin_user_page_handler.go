package handler

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

const adminUsersPerPage = 50

// maxAdminUsersPage keeps the offset from overflowing into a negative one, which Postgres rejects.
const maxAdminUsersPage = 1 << 20

func (h *Handler) PageAdminUsers(w http.ResponseWriter, r *http.Request) {
	page := 1
	if n, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && n > 0 {
		page = min(n, maxAdminUsersPage)
	}
	f := model.AdminUserFilter{
		Query:     strings.TrimSpace(r.URL.Query().Get("q")),
		Role:      r.URL.Query().Get("role"),
		Status:    r.URL.Query().Get("status"),
		TwoFactor: r.URL.Query().Get("twofactor"),
	}
	f.Sort, f.Desc = model.AdminUserSort.Resolve(r.URL.Query().Get("sort"), r.URL.Query().Get("dir"))
	users, total, err := h.Services.AdminUser.List(r.Context(), f, page, adminUsersPerPage)
	if err != nil {
		slog.Error("list users for admin", "error", err)
		h.ServerError(w, r)
		return
	}
	pending, err := h.Services.Invitation.CountPending(r.Context())
	if err != nil {
		slog.Error("count pending invitations", "error", err)
	}
	orgNames, err := h.Services.Org.ListNames(r.Context())
	if err != nil {
		slog.Error("list org names", "error", err)
	}
	orphaned, err := h.Services.AdminUser.OrphanedNames(r.Context())
	if err != nil {
		slog.Error("list usernames of deleted accounts", "error", err)
	}
	claims, _ := middleware.ClaimsFromContext(r.Context())
	h.render(w, r, pages.AdminUsers(view.AdminUsersData{
		BasePage:           basePage(r, h.Services),
		RecoveryGap:        h.recoveryGap(r.Context()),
		Users:              users,
		Filter:             f,
		TotalCount:         total,
		Page:               page,
		PerPage:            adminUsersPerPage,
		PendingInvitations: pending,
		OrgNames:           orgNames,
		OrphanedNames:      orphaned,
		Confirm:            h.confirmFactors(r, claims.UserID),
	}))
}

func (h *Handler) PageAdminUser(w http.ResponseWriter, r *http.Request) {
	claims, _ := middleware.ClaimsFromContext(r.Context())
	detail, err := h.Services.AdminUser.Get(r.Context(), chi.URLParam(r, "username"))
	if errors.Is(err, sql.ErrNoRows) {
		h.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("load user for admin", "error", err)
		h.ServerError(w, r)
		return
	}
	// A reset link swapped into this page must not come back from the back-forward cache.
	w.Header().Set("Cache-Control", "no-store")
	h.render(w, r, pages.AdminUser(view.AdminUserData{
		BasePage:     basePage(r, h.Services),
		Detail:       *detail,
		Self:         detail.User.ID == claims.UserID,
		Confirm:      h.confirmFactors(r, claims.UserID),
		EmailEnabled: h.Services.Email.Enabled(),
		UsernameHold: h.Services.User.UsernameHold(),
		HasPackages:  h.hasPackages(r.Context(), detail.User.ID),
	}))
}
