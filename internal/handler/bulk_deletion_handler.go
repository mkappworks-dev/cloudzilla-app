package handler

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

func (h *Handler) bulkDeletion(w http.ResponseWriter, r *http.Request, repo *model.Repository, kind string, form url.Values) (data view.BulkDeletionData, asked int, ok bool) {
	ids := formIDs(form)
	items, err := h.Services.Deletion.Selection(r.Context(), repo, kind, ids)
	switch {
	case errors.Is(err, service.ErrBulkNoItems), errors.Is(err, service.ErrBulkTooMany):
		writeError(w, http.StatusBadRequest, err.Error())
		return data, 0, false
	case err != nil:
		slog.Error("bulk deletion: lookup failed", "repo_id", repo.ID, "kind", kind, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load the "+itemKinds[kind].listName)
		return data, 0, false
	}
	list := "/" + repo.OwnerName + "/" + repo.Name + "/" + itemKinds[kind].list
	return view.BulkDeletionData{
		URL: list + "/delete", Return: bulkReturnURL(form.Get("return"), list), Kind: kind, Noun: itemKinds[kind].noun, Items: items,
	}, len(ids), true
}

func (h *Handler) BulkDeletionDialog(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		repo, _, ok := h.deletingRepo(w, r)
		if !ok {
			return
		}
		data, _, ok := h.bulkDeletion(w, r, repo, kind, r.URL.Query())
		if !ok {
			return
		}
		if len(data.Items) == 0 {
			writeError(w, http.StatusNotFound, "these "+itemKinds[kind].listName+" are already gone; reload the page")
			return
		}
		if kind == model.ThreadKindPull {
			var err error
			if data.Pulls, err = h.Services.Deletion.PullsDetails(r.Context(), repo, data.Items); err != nil {
				slog.Error("bulk deletion: pull request lookup failed", "repo_id", repo.ID, "error", err)
				writeError(w, http.StatusInternalServerError, "failed to load the pull requests")
				return
			}
		}
		h.render(w, r, fragments.BulkDeletionDialog(data))
	}
}

func (h *Handler) DeleteSeveral(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		repo, claims, ok := h.deletingRepo(w, r)
		if !ok {
			return
		}
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		data, asked, ok := h.bulkDeletion(w, r, repo, kind, r.PostForm)
		if !ok {
			return
		}
		// Against what the dialog listed, some of which another administrator may have deleted since.
		if !typedNumber(r.PostForm.Get("confirm_count"), asked) {
			refuseTypedNumber(w, r, asked)
			return
		}
		if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), deletionFormError) {
			return
		}
		liftDeadlines(w)
		var left []model.DeletableConversation
		for _, item := range data.Items {
			deleted, err := h.Services.Deletion.Delete(r.Context(), repo, webCommitActor(claims), kind, item.Number)
			switch {
			case errors.Is(err, service.ErrItemNotFound):
			case err != nil:
				slog.Error("deletion failed", "repo_id", repo.ID, "kind", kind, "number", item.Number, "error", err)
				left = append(left, item)
			default:
				h.auditItem(r, claims, repo, deleted, deletionAudits[kind].action)
				data.Deleted++
			}
		}
		if len(left) == 0 {
			redirectAfterSave(w, r, data.Return)
			return
		}
		data.Items = left
		if r.Header.Get("HX-Request") == "true" {
			renderFormErrorComponent(w, r, "#deletion-slot", fragments.BulkDeletionFailures(data))
			return
		}
		numbers := make([]string, len(left))
		for i, item := range left {
			numbers[i] = "#" + strconv.Itoa(item.Number)
		}
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("%s deleted; failed to delete %s", data.Count(data.Deleted), strings.Join(numbers, ", ")))
	}
}
