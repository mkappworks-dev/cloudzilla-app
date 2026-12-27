package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

const maxProfileReadmeBytes = 200 * 1024

func (h *Handler) UpdateProfileReadme(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	user, err := h.Services.User.GetByID(r.Context(), claims.UserID)
	if err != nil {
		http.Error(w, "user not found", http.StatusInternalServerError)
		return
	}

	repo, err := h.Services.Repo.Get(r.Context(), user.Username, user.Username)
	if err != nil || repo == nil {
		http.Redirect(w, r, "/repos/new?name="+url.QueryEscape(user.Username)+"&visibility=public&init_readme=1", http.StatusSeeOther)
		return
	}
	if repo.Private {
		redirectReadmeError(w, r, user.Username, "profile_repo_private")
		return
	}
	if err := service.CheckContentWritable(repo); err != nil {
		code := "profile_repo_archived"
		if errors.Is(err, service.ErrRepoMirror) {
			code = "profile_repo_mirror"
		}
		redirectReadmeError(w, r, user.Username, code)
		return
	}

	content := r.FormValue("content")
	if len(content) > maxProfileReadmeBytes {
		redirectReadmeError(w, r, user.Username, "too_large")
		return
	}

	switch status, _ := h.webCommitRefusal(r.Context(), repo.ID, repo.DefaultBranch); status {
	case 0:
	case http.StatusUnprocessableEntity:
		redirectReadmeError(w, r, user.Username, "branch_rule")
		return
	default:
		redirectReadmeError(w, r, user.Username, "save_failed")
		return
	}

	message := strings.TrimSpace(r.FormValue("message"))

	wording := service.ByPerson
	if message == "" {
		wording = service.ByServer
	}

	author, err := h.Services.User.CommitAuthor(r.Context(), user.ID)
	if err != nil {
		slog.Error("failed to resolve profile README author", "username", user.Username, "error", err)
		redirectReadmeError(w, r, user.Username, "save_failed")
		return
	}

	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	secrets := h.branchSecretScan(r.Context(), repo, repo.DefaultBranch, claims.UserID)
	upd, err := h.Services.Code.SaveProfileReadme(r.Context(), refs, repo.DefaultBranch, content, author, message, h.pushRuleCheck(r.Context(), repo, repo.DefaultBranch, claims.UserID, wording), secrets.Check)
	if err != nil {
		if errors.Is(err, service.ErrProfileRepoMissing) {
			http.Redirect(w, r, "/repos/new?name="+url.QueryEscape(user.Username)+"&visibility=public&init_readme=1", http.StatusSeeOther)
			return
		}
		if errors.Is(err, service.ErrRefMoved) {
			redirectReadmeError(w, r, user.Username, "branch_moved")
			return
		}
		var secret *service.SecretDetectedError
		if errors.As(err, &secret) {
			redirectReadmeError(w, r, user.Username, "secret")
			return
		}
		if service.IsRuleRefusal(err) {
			redirectReadmeError(w, r, user.Username, "push_rule")
			return
		}
		slog.Error("failed to save profile README", "username", user.Username, "error", err)
		redirectReadmeError(w, r, user.Username, "save_failed")
		return
	}
	h.Services.Push.AfterScannedCommit(r.Context(), repo, webCommitActor(claims), upd, secrets)

	http.Redirect(w, r, "/"+user.Username, http.StatusSeeOther)
}

func redirectReadmeError(w http.ResponseWriter, r *http.Request, username, code string) {
	http.Redirect(w, r, "/"+username+"?readme_error="+url.QueryEscape(code), http.StatusSeeOther)
}
