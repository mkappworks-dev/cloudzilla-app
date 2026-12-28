package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func headBranchRefusal(err error) error {
	if errors.Is(err, service.ErrForcePushBlocked) {
		return &mergeRefusal{http.StatusUnprocessableEntity, "cannot delete a branch whose protection rule blocks force pushes"}
	}
	if service.IsRuleRefusal(err) {
		return &mergeRefusal{http.StatusUnprocessableEntity, err.Error()}
	}
	return err
}

// at, when non-zero, is the commit the branch must still point at, so commits pushed since the merge survive.
func (h *Handler) deletePullHead(ctx context.Context, repo *model.Repository, pr *model.PullRequest, actor service.CloseActor, at plumbing.Hash) error {
	name := pr.HeadBranch
	switch {
	case pr.CrossRepo:
		return &mergeRefusal{http.StatusUnprocessableEntity, "the head branch is in another repository"}
	case repo.ContentReadOnly():
		return &mergeRefusal{http.StatusUnprocessableEntity, "this repository is read-only"}
	case name == repo.DefaultBranch || name == pr.BaseBranch:
		return &mergeRefusal{http.StatusUnprocessableEntity, "cannot delete the default or base branch"}
	}
	// The actor's view, because the name may since have gone to a private branch that they can't see.
	refs, err := h.Services.RefAccess.View(ctx, repo, &actor.UserID)
	if err != nil {
		return fmt.Errorf("ref view: %w", err)
	}
	tip := plumbing.NewHash(h.Services.Code.RefHash(ctx, refs, plumbing.NewBranchReferenceName(name)))
	if tip.IsZero() {
		return &mergeRefusal{http.StatusUnprocessableEntity, "the head branch no longer exists"}
	}
	if at.IsZero() {
		at = tip
	}
	if err := h.Services.BranchProtection.CheckDelete(ctx, repo.ID, actor.UserID, name); err != nil {
		return headBranchRefusal(err)
	}
	others, err := h.Services.Repo.OpenPullsFromHead(ctx, repo, name)
	if err != nil {
		return fmt.Errorf("list pull requests from head: %w", err)
	}
	if len(others) > 0 {
		return &mergeRefusal{http.StatusUnprocessableEntity, "another open pull request uses this branch as its head"}
	}
	stacked, err := h.Services.Stack.IsMemberBase(ctx, repo.ID, name)
	if err != nil {
		return fmt.Errorf("check stacks on branch: %w", err)
	}
	if stacked {
		return &mergeRefusal{http.StatusUnprocessableEntity, stackedBaseMessage}
	}
	wasPrivate, err := h.Services.Code.DeleteBranchAt(ctx, refs, name, at)
	if err != nil {
		if errors.Is(err, service.ErrRefMoved) {
			return &mergeRefusal{http.StatusConflict, branchMovedMsg}
		}
		return err
	}
	h.recordPullEvent(ctx, repo.OwnerName, repo.Name, pr, actor.UserID, actor.Username, model.PullEventHeadDeleted, name)
	if !wasPrivate {
		h.dispatchRefEvent(ctx, repo, actor.Username, "delete", plumbing.NewBranchReferenceName(name), at.String())
	}
	return nil
}

func (h *Handler) pullHeadRequest(w http.ResponseWriter, r *http.Request) (*model.Repository, *model.PullRequest, service.CloseActor, bool) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return nil, nil, service.CloseActor{}, false
	}
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull request number")
		return nil, nil, service.CloseActor{}, false
	}
	repo, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return nil, nil, service.CloseActor{}, false
	}
	pr, err := h.Services.Pull.Get(r.Context(), owner, repoName, number, viewerOf(r))
	if err != nil {
		writeError(w, http.StatusNotFound, "pull request not found")
		return nil, nil, service.CloseActor{}, false
	}
	if pr.State != model.PRStateMerged {
		writeError(w, http.StatusUnprocessableEntity, "only a merged pull request's head branch can be deleted or restored here")
		return nil, nil, service.CloseActor{}, false
	}
	return repo, pr, service.CloseActor{UserID: claims.UserID, Username: claims.Username, Targets: claims.Targets}, true
}

func headBranchDone(w http.ResponseWriter, r *http.Request, status int, body any) {
	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, status, body)
}

func writeHeadBranchError(w http.ResponseWriter, err error, what string) {
	var refusal *mergeRefusal
	if errors.As(err, &refusal) {
		writeError(w, refusal.status, refusal.msg)
		return
	}
	slog.Error(what, "error", err)
	writeError(w, http.StatusInternalServerError, "internal server error")
}

func (h *Handler) DeletePullHeadBranch(w http.ResponseWriter, r *http.Request) {
	repo, pr, actor, ok := h.pullHeadRequest(w, r)
	if !ok {
		return
	}
	if err := h.deletePullHead(r.Context(), repo, pr, actor, plumbing.ZeroHash); err != nil {
		writeHeadBranchError(w, err, "delete pull head branch failed")
		return
	}
	headBranchDone(w, r, http.StatusOK, map[string]string{"deleted": pr.HeadBranch})
}

func (h *Handler) RestorePullHeadBranch(w http.ResponseWriter, r *http.Request) {
	repo, pr, actor, ok := h.pullHeadRequest(w, r)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	name := pr.HeadBranch
	switch {
	case pr.CrossRepo:
		writeError(w, http.StatusUnprocessableEntity, "the head branch is in another repository")
		return
	case pr.MergedHeadSHA == "":
		writeError(w, http.StatusUnprocessableEntity, "the commit this pull request merged was not recorded")
		return
	}
	at, err := h.Services.BranchProtection.CheckCreate(r.Context(), refs, repo, actor.UserID, name, pr.MergedHeadSHA)
	if err != nil {
		writeHeadBranchError(w, headBranchRefusal(err), "check branch protection failed")
		return
	}
	if at.IsZero() {
		at = plumbing.NewHash(pr.MergedHeadSHA)
	}
	var checks []service.RefCheck
	secrets := h.branchSecretScan(r.Context(), repo, name, actor.UserID)
	// A branch's commits were judged and scanned when they were pushed. A head that named a commit or refs/pull/* never
	// was a branch, and a squash looked only at its net change.
	if plumbing.IsHash(name) || strings.HasPrefix(name, "refs/") {
		checks = append(checks, h.pushRuleCheck(r.Context(), repo, name, actor.UserID, service.ByPerson), secrets.Check)
	}
	if pr.Lists != nil && pr.Lists.Head != nil {
		refs = refs.CreatingPrivate(*pr.Lists.Head)
	}
	if err := h.Services.Code.CreateBranchAt(r.Context(), refs, name, at, checks...); err != nil {
		writeError(w, createRefStatus(err), err.Error())
		return
	}
	secrets.Moved()
	h.recordPullEvent(r.Context(), repo.OwnerName, repo.Name, pr, actor.UserID, actor.Username, model.PullEventHeadRestored, name)
	h.dispatchRefEvent(r.Context(), repo, actor.Username, "create", plumbing.NewBranchReferenceName(name), at.String())
	headBranchDone(w, r, http.StatusCreated, map[string]string{"restored": name})
}
