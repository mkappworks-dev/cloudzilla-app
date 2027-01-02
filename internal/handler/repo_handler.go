package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

type createRepoRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Private     bool   `json:"private"`
	AddReadme   bool   `json:"add_readme"`
	Gitignore   string `json:"gitignore"`
	License     string `json:"license"`
}

func (h *Handler) ListRepos(w http.ResponseWriter, r *http.Request) {
	var viewerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		viewerID = &claims.UserID
	}
	repos, err := h.Services.Repo.ListVisibleTo(r.Context(), viewerID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list repos")
		return
	}
	if repos == nil {
		repos = make([]model.Repository, 0)
	}
	writeJSON(w, http.StatusOK, repos)
}

func (h *Handler) GetRepo(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	name := chi.URLParam(r, "repo")
	repo, ok := h.readableRepoJSON(w, r, owner, name)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, repo)
}

func (h *Handler) CreateRepo(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req createRepoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	repo, err := h.Services.Repo.Create(r.Context(), claims.UserID, claims.Username, req.Name, req.Description, req.Private, service.RepoInitOptions{
		AddREADME: req.AddReadme,
		Gitignore: req.Gitignore,
		License:   req.License,
	})
	switch {
	case errors.Is(err, service.ErrQuotaReached):
		writeError(w, http.StatusForbidden, err.Error())
		return
	case errors.Is(err, service.ErrRepoNameTaken) || errors.Is(err, service.ErrRepoNameReserved):
		writeFieldError(w, http.StatusUnprocessableEntity, "name", err.Error())
		return
	case errors.Is(err, service.ErrInvalidRepoName):
		writeFieldError(w, http.StatusUnprocessableEntity, "name", invalidRepoNameMessage)
		return
	case errors.Is(err, service.ErrInvalidRepoPath):
		slog.Warn("create repo: unsafe repository path", "owner", claims.Username, "error", err)
		writeError(w, http.StatusUnprocessableEntity, unsafeRepoPathMessage)
		return
	case errors.Is(err, service.ErrUserRenamed):
		writeError(w, http.StatusConflict, accountRenamedMessage)
		return
	case err != nil:
		slog.Error("failed to create repo", "error", err)
		writeError(w, http.StatusUnprocessableEntity, "failed to create repository")
		return
	}

	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionRepoCreate, "repo", repo.ID, repo.Name, nil)

	writeJSON(w, http.StatusCreated, repo)
}

func (h *Handler) ListUserRepos(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "username")
	var viewerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		viewerID = &claims.UserID
	}
	repos, err := h.Services.Repo.ListByOwnerVisibleTo(r.Context(), owner, viewerID)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if len(repos) == 0 {
		// The 404 is what lets middleware.UserAlias redirect a former username.
		if _, err := h.Services.User.ResolveAlias(r.Context(), owner); err == nil {
			writeError(w, http.StatusNotFound, "user not found")
			return
		}
		repos = make([]model.Repository, 0)
	}
	writeJSON(w, http.StatusOK, repos)
}

func (h *Handler) ListCollaborators(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.manageableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}

	collabs, err := h.Services.Repo.ListCollaborators(r.Context(), repo.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list collaborators")
		return
	}
	writeJSON(w, http.StatusOK, collabs)
}

func (h *Handler) AddCollaborator(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	repo, ok := h.manageableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}

	username := r.FormValue("username")
	role := r.FormValue("role")
	if username == "" || role == "" {
		writeError(w, http.StatusBadRequest, "username and role are required")
		return
	}
	if !h.confirmGrant(w, r, claims.UserID, confirmationFrom(r), collaboratorFormError) {
		return
	}

	isNew := !h.isCollaborator(r.Context(), repo.ID, username)
	if err := h.Services.Repo.AddCollaborator(r.Context(), repo, claims.UserID, username, role); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, service.ErrAdminRoleOwnerOnly) {
			status = http.StatusForbidden
		}
		writeError(w, status, err.Error())
		return
	}

	if isNew {
		repoID := repo.ID
		h.Services.Event.RecordAsync(context.Background(), claims.UserID, claims.Username, &repoID, repoName, owner, model.EventMemberAdded, map[string]any{"username": username})
	}

	lifted := false
	if r.FormValue("lift_ban") == "1" {
		if err := h.liftBanOf(r.Context(), repo, claims, username); err != nil {
			slog.Error("collaborator added but ban not lifted", "repo_id", repo.ID, "username", username, "error", err)
			toast(w, "error", "They are a collaborator now, but the ban wasn't lifted. Lift it under Contributions.")
		} else {
			lifted = true
		}
	}

	if r.Header.Get("HX-Request") == "true" {
		if lifted {
			redirectToRepoSettings(w, r, owner, repoName)
			return
		}
		h.renderRepoCollaborators(w, r, owner, repoName, repo, claims.UserID)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]string{"status": "ok"})
}

func (h *Handler) liftBanOf(ctx context.Context, repo *model.Repository, claims middleware.Claims, username string) error {
	user, err := h.Services.User.GetByUsername(ctx, username)
	if err != nil {
		return err
	}
	return h.Services.Contribution.Unban(ctx, repo, claims.UserID, claims.Username, user.ID)
}

func (h *Handler) isCollaborator(ctx context.Context, repoID int64, username string) bool {
	collabs, err := h.Services.Repo.ListCollaborators(ctx, repoID)
	return err == nil && slices.ContainsFunc(collabs, func(p model.Permission) bool {
		return strings.EqualFold(p.Username, username)
	})
}

func (h *Handler) TransferRepo(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}

	if !h.Services.Repo.IsOwner(r.Context(), repo, claims.UserID) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}

	newOwner := r.FormValue("new_owner")
	if newOwner == "" {
		writeError(w, http.StatusBadRequest, "new_owner is required")
		return
	}
	if !tokenMayPlaceRepoIn(claims, newOwner) {
		writeError(w, http.StatusForbidden, middleware.TargetRefusal)
		return
	}
	if !h.confirmGrant(w, r, claims.UserID, confirmationFrom(r), transferRepoFormError) {
		return
	}

	transfer, err := h.Services.Repo.TransferRepo(r.Context(), repo, claims.UserID, newOwner)
	if err != nil {
		status, msg := transferRefusal(err, claims.IsSuperadmin)
		if r.Header.Get("HX-Request") == "true" {
			renderFormRefusal(w, r, status, transferRepoFormError, msg)
			return
		}
		writeError(w, status, msg)
		return
	}

	if transfer != nil {
		h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionRepoTransferRequest, model.AuditTargetRepo, repo.ID, repo.Name, map[string]any{"to": transfer.RecipientName})
		ctx, asked := context.WithoutCancel(r.Context()), *transfer
		concurrency.Go("notify.repo_transfer", func() { h.Services.Notification.NotifyRepoTransfer(ctx, asked) })
		if r.Header.Get("HX-Request") == "true" {
			w.Header().Set("HX-Refresh", "true")
		}
		writeJSON(w, http.StatusAccepted, transfer)
		return
	}

	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionRepoTransfer, model.AuditTargetRepo, repo.ID, repo.Name, map[string]any{"from": owner + "/" + repo.Name, "to": newOwner})

	redirectAfterAction(w, r, adminReturn(r, "/"+newOwner+"/"+repoName))
}

// Whether an account is suspended is for superadmins only.
func transferRefusal(err error, superadmin bool) (int, string) {
	switch {
	case errors.Is(err, service.ErrQuotaReached):
		return http.StatusForbidden, err.Error()
	case errors.Is(err, service.ErrRepoNameTaken):
		return http.StatusUnprocessableEntity, service.ErrRepoNameTaken.Error()
	case superadmin && errors.Is(err, service.ErrUserSuspended):
		return http.StatusUnprocessableEntity, "That account is suspended."
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, service.ErrUserSuspended):
		return http.StatusUnprocessableEntity, "No user or organization by that name can receive this repository."
	}
	return http.StatusUnprocessableEntity, "transfer failed"
}

func (h *Handler) RemoveCollaborator(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	repo, ok := h.manageableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}

	var userID int64
	if v := r.URL.Query().Get("user_id"); v != "" {
		var parseErr error
		userID, parseErr = strconv.ParseInt(v, 10, 64)
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "invalid user_id")
			return
		}
	} else {
		var body struct {
			UserID int64 `json:"user_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
			userID = body.UserID
		}
	}

	if userID == 0 {
		writeError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	if err := h.Services.Repo.RemoveCollaborator(r.Context(), repo, claims.UserID, userID); err != nil {
		if errors.Is(err, service.ErrAdminRoleOwnerOnly) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		slog.Error("operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		h.renderRepoCollaborators(w, r, owner, repoName, repo, claims.UserID)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) renderRepoCollaborators(w http.ResponseWriter, r *http.Request, owner, repoName string, repo *model.Repository, viewerID int64) {
	collabs, _ := h.Services.Repo.ListCollaborators(r.Context(), repo.ID)
	if collabs == nil {
		collabs = []model.Permission{}
	}
	bans, err := h.Services.Contribution.Bans(r.Context(), repo.ID)
	if err != nil {
		slog.Error("collaborators: list bans failed", "repo_id", repo.ID, "error", err)
	}
	h.render(w, r, fragments.RepoCollaborators(view.RepoCollaboratorsFragData{
		Owner:      owner,
		RepoName:   repoName,
		RepoID:     repo.ID,
		Collabs:    collabs,
		TeamGrants: h.teamGrantsOf(r.Context(), repo),
		CanManage:  true,
		IsOwner:    h.Services.Repo.IsOwner(r.Context(), repo, viewerID),
		Banned:     view.BannedIDs(bans),
	}))
}

const (
	repoRenameFormError   = "#repo-rename-form-error"
	collaboratorFormError = "#collab-form-error"
	transferRepoFormError = "#transfer-repo-form-error"
)

func (h *Handler) RenameRepoSettings(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		settingsError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepo(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), claims.UserID)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		settingsError(w, r, http.StatusBadRequest, "bad request")
		return
	}
	if !h.Services.Repo.CanManage(r.Context(), repo, claims.UserID) {
		settingsError(w, r, http.StatusForbidden, "you do not have permission to rename this repository")
		return
	}
	if !h.confirmGrant(w, r, claims.UserID, confirmationFrom(r), repoRenameFormError) {
		return
	}
	oldName, newName := repo.Name, r.FormValue("name")
	err := h.Services.Repo.RenameRepo(r.Context(), repo, claims.UserID, newName)
	switch {
	case err == nil:
	case errors.Is(err, service.ErrForbidden):
		settingsError(w, r, http.StatusForbidden, "you do not have permission to rename this repository")
		return
	case errors.Is(err, service.ErrRepoNameTaken), errors.Is(err, service.ErrRepoSyncing), errors.Is(err, service.ErrRepoChanged):
		renameFormError(w, r, http.StatusConflict, err.Error())
		return
	case errors.Is(err, service.ErrRepoNameReserved), errors.Is(err, service.ErrRepoNameUnchanged):
		renameFormError(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	case errors.Is(err, service.ErrInvalidRepoName):
		renameFormError(w, r, http.StatusUnprocessableEntity, invalidRepoNameMessage)
		return
	default:
		slog.Error("settings: rename repo failed", "owner", repo.OwnerName, "repo", oldName, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "failed to rename repository")
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionRepoRename, model.AuditTargetRepo, repo.ID, newName, map[string]any{"from": oldName, "to": newName})
	redirectAfterSave(w, r, "/"+repo.OwnerName+"/"+newName+"/settings")
}

func renameFormError(w http.ResponseWriter, r *http.Request, status int, msg string) {
	if r.Header.Get("HX-Request") == "true" {
		renderFormError(w, repoRenameFormError, msg)
		return
	}
	http.Error(w, msg, status)
}
