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

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

const deletionFormError = "#delete-item-error"

type deletionAudit struct{ action, target string }

var deletionAudits = map[string]deletionAudit{
	model.ThreadKindIssue:      {model.AuditActionIssueDelete, model.AuditTargetIssue},
	model.ThreadKindPull:       {model.AuditActionPullDelete, model.AuditTargetPull},
	model.ThreadKindDiscussion: {model.AuditActionDiscussionDelete, model.AuditTargetDiscussion},
}

// browserRepo lets in a browser session of somebody who can read the repository. No token deletes or asks for it.
func (h *Handler) browserRepo(w http.ResponseWriter, r *http.Request) (*model.Repository, middleware.Claims, bool) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return nil, claims, false
	}
	repo, ok := h.readableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return nil, claims, false
	}
	if claims.Scoped || !middleware.CameByCookie(r, h.Cfg.Auth.CookieName) {
		writeError(w, http.StatusForbidden, "deleting is only possible in the browser")
		return nil, claims, false
	}
	return repo, claims, true
}

// deletingRepo is browserRepo for somebody who manages the repository. It refuses before it looks at the number, so the
// refusal says nothing about which numbers exist.
func (h *Handler) deletingRepo(w http.ResponseWriter, r *http.Request) (*model.Repository, middleware.Claims, bool) {
	repo, claims, ok := h.browserRepo(w, r)
	if !ok {
		return nil, claims, false
	}
	if !h.Services.Repo.CanManage(r.Context(), repo, claims.UserID) {
		writeError(w, http.StatusForbidden, "only administrators of this repository can delete")
		return nil, claims, false
	}
	return repo, claims, true
}

func (h *Handler) deletableItem(w http.ResponseWriter, r *http.Request, repo *model.Repository, kind string) (*model.DeletableConversation, bool) {
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return nil, false
	}
	item, err := h.Services.Deletion.Item(r.Context(), repo, kind, number)
	switch {
	case errors.Is(err, service.ErrItemNotFound):
		writeError(w, http.StatusNotFound, "not found")
		return nil, false
	case err != nil:
		slog.Error("deletion: item lookup failed", "repo_id", repo.ID, "kind", kind, "number", number, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load the "+itemKinds[kind].noun)
		return nil, false
	}
	return item, true
}

func (h *Handler) DeletionDialog(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		repo, _, ok := h.deletingRepo(w, r)
		if !ok {
			return
		}
		item, ok := h.deletableItem(w, r, repo, kind)
		if !ok {
			return
		}
		data := view.DeletionDialogData{
			URL: itemURL(repo, kind, item.Number) + "/delete", From: r.URL.Query().Get("from"),
			Kind: kind, Noun: itemKinds[kind].noun, Number: item.Number, Title: item.Title,
		}
		if kind == model.ThreadKindPull {
			pr, err := h.Services.Pull.Get(r.Context(), repo.OwnerName, repo.Name, item.Number, viewerOf(r))
			if err == nil {
				h.hidePullHead(r, pr)
				data.Branch = view.PullHeadLabel(pr)
				data.Pull, err = h.Services.Deletion.PullDetails(r.Context(), repo, pr)
			}
			if err != nil {
				slog.Error("deletion: pull request lookup failed", "repo_id", repo.ID, "number", item.Number, "error", err)
				writeError(w, http.StatusInternalServerError, "failed to load the pull request")
				return
			}
		}
		h.render(w, r, fragments.DeletionDialog(data))
	}
}

func (h *Handler) DeleteConversation(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		repo, claims, ok := h.deletingRepo(w, r)
		if !ok {
			return
		}
		item, ok := h.deletableItem(w, r, repo, kind)
		if !ok {
			return
		}
		if !typedNumber(r.FormValue("confirm_number"), item.Number) {
			refuseTypedNumber(w, r, item.Number)
			return
		}
		if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), deletionFormError) {
			return
		}
		liftDeadlines(w)
		deleted, err := h.Services.Deletion.Delete(r.Context(), repo, webCommitActor(claims), kind, item.Number)
		if errors.Is(err, service.ErrItemNotFound) {
			// Another administrator was faster.
			writeError(w, http.StatusGone, itemKinds[kind].noun+" was deleted")
			return
		}
		if err != nil {
			slog.Error("deletion failed", "repo_id", repo.ID, "kind", kind, "number", item.Number, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to delete the "+itemKinds[kind].noun)
			return
		}
		h.auditItem(r, claims, repo, deleted, deletionAudits[kind].action)
		redirectAfterSave(w, r, afterDeletionForm(r, repo, "/"+repo.OwnerName+"/"+repo.Name+"/"+itemKinds[kind].list))
	}
}

func typedNumber(typed string, want int) bool {
	return strings.TrimPrefix(strings.TrimSpace(typed), "#") == strconv.Itoa(want)
}

func refuseTypedNumber(w http.ResponseWriter, r *http.Request, want int) {
	msg := fmt.Sprintf("Type %d to confirm.", want)
	if r.Header.Get("HX-Request") == "true" {
		renderFormRefusal(w, r, http.StatusUnprocessableEntity, deletionFormError, msg)
	} else {
		writeError(w, http.StatusUnprocessableEntity, msg)
	}
}

// auditItem writes the entry even when the browser has gone. It leaves the number and the author of a hidden item out: people who couldn't see it may read the log.
func (h *Handler) auditItem(r *http.Request, claims middleware.Claims, repo *model.Repository, item *model.DeletableConversation, action string) {
	fullName := repo.OwnerName + "/" + repo.Name
	id, name := item.ID, fmt.Sprintf("%s#%d", fullName, item.Number)
	meta := map[string]any{"repo": fullName, "number": item.Number, "author": item.AuthorName}
	if item.Pull != nil && item.Pull.Merged {
		meta["merge_commit"], meta["approved_by"] = item.Pull.MergeCommit, item.Pull.Approvers
	}
	if item.Hidden {
		id, name, meta = 0, fullName, map[string]any{"repo": fullName, "number": "(private " + itemKinds[item.Kind].noun + ")"}
	}
	if err := h.Services.AuditLog.RecordNow(context.WithoutCancel(r.Context()), r, claims.UserID, claims.Username, action, deletionAudits[item.Kind].target, id, name, meta); err != nil {
		slog.Error("audit log write failed", "action", action, "repo_id", repo.ID, "error", err)
	}
}
