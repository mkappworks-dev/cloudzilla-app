package handler

import (
	"context"
	"errors"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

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

func (h *Handler) forkSyncStrip(r *http.Request, refs service.RefView, fork *model.Repository, viewerID *int64, canWrite bool) *view.ForkSyncStrip {
	parent := h.readableForkParent(r, fork, viewerID)
	if parent == nil {
		return nil
	}
	div, err := h.Services.Code.ForkDivergence(r.Context(), refs, fork.DefaultBranch, h.embeddedRefs(r.Context(), parent, viewerID), parent.DefaultBranch)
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
	// The secrets are in the parent already, and refusing them would leave the fork unable to sync.
	secrets := h.branchSecretScan(r.Context(), fork, fork.DefaultBranch, claims.UserID).AlertOnly()
	forkRefs, ok := h.refView(w, r, fork)
	if !ok {
		return
	}
	parentRefs, ok := h.refView(w, r, parent)
	if !ok {
		return
	}
	upd, err := h.Services.Code.SyncFork(r.Context(), forkRefs, fork.DefaultBranch, parentRefs, parent.DefaultBranch, author, h.pushCheck(r, fork, fork.DefaultBranch, claims.UserID, service.ByPerson, secrets))
	var tooMuch *gittransport.PackLimitError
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
	case errors.Is(err, service.ErrQuotaReached):
		writeError(w, http.StatusForbidden, err.Error())
		return
	case errors.As(err, &tooMuch):
		writeError(w, http.StatusUnprocessableEntity, "the parent has more new objects than this server copies at once; fetch them and push to the fork in smaller parts")
		return
	case errors.Is(err, service.ErrForkSyncConflict), errors.Is(err, service.ErrTreeTooLarge):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	case err != nil:
		slog.Error("sync fork failed", "repo_id", fork.ID, "parent_id", parent.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to sync the fork")
		return
	}
	h.Services.Push.AfterScannedCommit(r.Context(), fork, webCommitActor(claims), upd, secrets)
	redirectAfterSave(w, r, "/"+fork.OwnerName+"/"+fork.Name)
}

// pushCheck judges a web write to branch as the push of its result, so push lists, required pull requests and required
// signatures apply to the commits it brings in, then the push rules and the secret scan.
func (h *Handler) pushCheck(r *http.Request, repo *model.Repository, branch string, userID int64, wording service.Wording, secrets *service.RefScan) service.RefCheck {
	return func(gitRepo *gogit.Repository, old, newTip plumbing.Hash) error {
		cmd := &packp.Command{Name: plumbing.NewBranchReferenceName(branch), Old: old, New: newTip}
		if err := h.Services.BranchProtection.CheckPushCommand(r.Context(), repo.ID, userID, gitRepo, cmd); err != nil {
			return err
		}
		if err := h.pushRuleCheck(r.Context(), repo, branch, userID, wording)(gitRepo, old, newTip); err != nil {
			return err
		}
		return secrets.Check(gitRepo, old, newTip)
	}
}

func (h *Handler) branchSecretScan(ctx context.Context, repo *model.Repository, branch string, userID int64) *service.RefScan {
	return h.Services.PushScan.ForRef(ctx, repo, userID, plumbing.NewBranchReferenceName(branch))
}

func (h *Handler) pushRuleCheck(ctx context.Context, repo *model.Repository, branch string, userID int64, wording service.Wording) service.RefCheck {
	return h.Services.PushRule.RefCheck(ctx, repo, userID, plumbing.NewBranchReferenceName(branch), wording)
}
