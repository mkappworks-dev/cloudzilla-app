package handler

import (
	"errors"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

// readableForkParent is the repository fork was made from, or nil when it isn't a fork, the parent is deleted, or
// viewerID can't read it.
func (h *Handler) readableForkParent(r *http.Request, fork *model.Repository, viewerID *int64) *model.Repository {
	if !fork.IsFork || fork.ForkOfID == nil {
		return nil
	}
	parent, err := h.Services.Repo.GetByID(r.Context(), *fork.ForkOfID)
	if err != nil || !h.Services.Repo.CanRead(r.Context(), parent, viewerID) {
		return nil
	}
	return parent
}

// forkSyncStrip is nil when there is nothing to compare: no readable parent, or either default branch is missing or
// they share no history.
func (h *Handler) forkSyncStrip(r *http.Request, fork *model.Repository, viewerID *int64, canWrite bool) *view.ForkSyncStrip {
	parent := h.readableForkParent(r, fork, viewerID)
	if parent == nil {
		return nil
	}
	div, err := h.Services.Code.ForkDivergence(r.Context(), fork.OwnerName, fork.Name, fork.DefaultBranch, parent.OwnerName, parent.Name, parent.DefaultBranch)
	if err != nil {
		if !errors.Is(err, service.ErrNoCommonAncestor) && !errors.Is(err, service.ErrEmptyRepo) && !errors.Is(err, service.ErrRefNotFound) {
			slog.Warn("fork sync: compare with parent failed", "repo_id", fork.ID, "parent_id", parent.ID, "error", err)
		}
		return nil
	}
	strip := &view.ForkSyncStrip{
		ParentPath:   parent.OwnerName + "/" + parent.Name,
		ParentURL:    "/" + parent.OwnerName + "/" + parent.Name,
		ParentBranch: parent.DefaultBranch,
		Branch:       fork.DefaultBranch,
		Ahead:        div.Ahead,
		Behind:       div.Behind,
	}
	if div.Ahead > 0 {
		strip.CompareURL = "/" + parent.OwnerName + "/" + parent.Name + "/compare/" + escapeRefPath(parent.DefaultBranch) + "..." +
			fork.OwnerName + "/" + fork.Name + ":" + escapeRefPath(fork.DefaultBranch)
	}
	if canWrite && div.Behind > 0 && !fork.ContentReadOnly() {
		strip.SyncURL = "/" + fork.OwnerName + "/" + fork.Name + "/sync-fork"
	}
	return strip
}

// SyncFork brings the parent's default branch into the fork's: a fast-forward, or a merge commit when the fork has
// commits of its own.
func (h *Handler) SyncFork(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	fork, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	parent := h.readableForkParent(r, fork, &claims.UserID)
	if parent == nil {
		writeError(w, http.StatusUnprocessableEntity, "this repository has no parent to sync with")
		return
	}
	if status, msg := h.storageRefusal(r, fork); status != 0 {
		writeError(w, status, msg)
		return
	}
	author, err := h.Services.User.CommitAuthor(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}
	upd, err := h.Services.Code.SyncFork(r.Context(), fork.OwnerName, fork.Name, fork.DefaultBranch, parent.OwnerName, parent.Name, parent.DefaultBranch, author, h.pushCheck(r, fork.ID, fork.DefaultBranch, claims.UserID))
	switch {
	case service.IsRuleRefusal(err):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	case errors.Is(err, service.ErrRefMoved):
		writeError(w, http.StatusConflict, branchMovedMsg)
		return
	case errors.Is(err, service.ErrForkUpToDate):
		writeError(w, http.StatusConflict, err.Error())
		return
	case errors.Is(err, service.ErrForkSyncConflict):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	case err != nil:
		slog.Error("sync fork failed", "repo_id", fork.ID, "parent_id", parent.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to sync the fork")
		return
	}
	h.Services.Push.AfterWebCommit(r.Context(), fork, webCommitActor(claims), upd)
	redirectAfterSave(w, r, "/"+fork.OwnerName+"/"+fork.Name)
}

// pushCheck judges a web write to branch as the push of its result, so push lists, required pull requests and required
// signatures apply to the commits it brings in.
func (h *Handler) pushCheck(r *http.Request, repoID int64, branch string, userID int64) service.RefCheck {
	return func(gitRepo *gogit.Repository, old, newTip plumbing.Hash) error {
		cmd := &packp.Command{Name: plumbing.NewBranchReferenceName(branch), Old: old, New: newTip}
		return h.Services.BranchProtection.CheckPushCommand(r.Context(), repoID, userID, gitRepo, cmd)
	}
}
