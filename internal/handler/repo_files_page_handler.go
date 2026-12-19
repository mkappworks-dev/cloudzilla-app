package handler

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// PageNewFile renders the Add a file page.
func (h *Handler) PageNewFile(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	repo, ok := h.readableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	if !h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	ref, dir := h.Services.Code.SplitRefPath(r.Context(), owner, repoName, routeRefPath(r))
	dir = strings.Trim(dir, "/")
	if ref == "" {
		ref = repo.DefaultBranch
	}
	// The path starts in the folder the page was opened from.
	path := ""
	if dir != "" {
		path = dir + "/"
	}
	if name := r.URL.Query().Get("filename"); name != "" && !strings.ContainsAny(name, "/\\") && name != "." && name != ".." {
		path += name
	}
	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	h.render(w, r, pages.NewFile(view.NewFileData{
		BasePage:     h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", canManage),
		Owner:        owner,
		RepoName:     repoName,
		Ref:          ref,
		Dir:          dir,
		Path:         path,
		CommitTarget: h.commitTarget(r, repo, ref, claims.Username),
		RefExists:    h.refExists(r.Context(), repo, ref),
	}))
}

// PageUpload renders the Upload files page; the path after the ref is the folder it starts in.
func (h *Handler) PageUpload(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	repo, ok := h.editableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	ref, dir := h.Services.Code.SplitRefPath(r.Context(), owner, repoName, routeRefPath(r))
	dir = strings.Trim(dir, "/")
	if ref == "" {
		ref = repo.DefaultBranch
	}
	if dir != "" {
		dir += "/"
	}
	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	h.render(w, r, pages.UploadFiles(view.UploadFilesData{
		BasePage:     h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", canManage),
		Owner:        owner,
		RepoName:     repoName,
		Ref:          ref,
		Folder:       dir,
		CommitTarget: h.commitTarget(r, repo, ref, claims.Username),
		RefExists:    h.refExists(r.Context(), repo, ref),
		MaxBodyBytes: MaxUploadBodyBytes,
	}))
}

func (h *Handler) refExists(ctx context.Context, repo *model.Repository, ref string) bool {
	ok, err := h.Services.Code.BranchExists(ctx, repo.OwnerName, repo.Name, ref)
	if err != nil {
		slog.Warn("branch lookup failed", "owner", repo.OwnerName, "repo", repo.Name, "ref", ref, "error", err)
	}
	return ok
}

// PageEditFile renders the editor for a text file on a branch.
func (h *Handler) PageEditFile(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	repo, ok := h.editableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	ref, path := h.Services.Code.SplitRefPath(r.Context(), owner, repoName, routeRefPath(r))
	file, ok := h.branchFile(w, r, owner, repoName, ref, path)
	if !ok {
		return
	}
	if file == nil {
		h.NotFound(w, r)
		return
	}
	if reason := editRefusal(file); reason != "" {
		http.Error(w, reason, http.StatusUnprocessableEntity)
		return
	}
	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	h.render(w, r, pages.EditFile(view.EditFileData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", canManage),
		Owner:    owner,
		RepoName: repoName,
		Ref:      ref,
		Path:     path,
		BlobSHA:  file.SHA,
		NewPath:  path,
		Content:  string(file.Content),

		CommitTarget: h.commitTarget(r, repo, ref, claims.Username),
	}))
}

// commitTarget is a fresh "Commit to" choice: direct unless ref refuses it, with a free patch branch prefilled.
func (h *Handler) commitTarget(r *http.Request, repo *model.Repository, ref, username string) view.CommitTarget {
	suggested, err := h.Services.Code.FreeBranchName(r.Context(), repo.OwnerName, repo.Name, patchBranchPrefix(username))
	if err != nil {
		slog.Warn("suggest patch branch failed", "owner", repo.OwnerName, "repo", repo.Name, "error", err)
	}
	return view.CommitTarget{
		Target:          "direct",
		DirectRefusal:   h.directRefusal(r.Context(), repo.ID, ref),
		NewBranch:       suggested,
		SuggestedBranch: suggested,
	}
}
