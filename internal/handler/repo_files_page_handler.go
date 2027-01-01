package handler

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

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
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	ref, dir := h.Services.Code.SplitRefPath(r.Context(), refs, routeRefPath(r))
	maintainer, ok := h.editBranch(r, repo, ref, claims.UserID)
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	dir = strings.Trim(dir, "/")
	if ref == "" {
		ref = repo.DefaultBranch
	}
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
		CommitTarget: h.commitTarget(r, refs, repo, ref, claims.Username, maintainer),
		RefExists:    h.refExists(r.Context(), refs, repo, ref),
	}))
}

func (h *Handler) PageUpload(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	edit, ok := h.editableBranch(w, r, owner, repoName, claims.UserID, false)
	if !ok {
		return
	}
	repo, refs, ref, dir := edit.repo, edit.refs, edit.ref, edit.path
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
		CommitTarget: h.commitTarget(r, refs, repo, ref, claims.Username, edit.maintainer),
		RefExists:    h.refExists(r.Context(), refs, repo, ref),
		MaxBodyBytes: MaxUploadBodyBytes,
	}))
}

func (h *Handler) refExists(ctx context.Context, refs service.RefView, repo *model.Repository, ref string) bool {
	ok, err := h.Services.Code.BranchExists(ctx, refs, ref)
	if err != nil {
		slog.Warn("branch lookup failed", "owner", repo.OwnerName, "repo", repo.Name, "ref", ref, "error", err)
	}
	return ok
}

func (h *Handler) PageEditFile(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	edit, ok := h.editableBranch(w, r, owner, repoName, claims.UserID, false)
	if !ok {
		return
	}
	repo, refs, ref, path := edit.repo, edit.refs, edit.ref, edit.path
	file, ok := h.branchFile(w, r, refs, ref, path)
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

		CommitTarget: h.commitTarget(r, refs, repo, ref, claims.Username, edit.maintainer),
		PathRefusal:  h.pathRefusal(r.Context(), repo, path),
	}))
}

func (h *Handler) commitTarget(r *http.Request, refs service.RefView, repo *model.Repository, ref, username string, maintainer *service.MaintainerCommit) view.CommitTarget {
	suggested, err := h.Services.Code.FreeBranchName(r.Context(), refs, patchBranchPrefix(username))
	if err != nil {
		slog.Warn("suggest patch branch failed", "owner", repo.OwnerName, "repo", repo.Name, "error", err)
	}
	return view.CommitTarget{
		Target:          "direct",
		DirectRefusal:   h.directRefusal(r.Context(), repo.ID, ref),
		NewBranch:       suggested,
		SuggestedBranch: suggested,
		MessagePattern:  h.messagePattern(r.Context(), repo),
		DirectOnly:      maintainer != nil,
	}
}
