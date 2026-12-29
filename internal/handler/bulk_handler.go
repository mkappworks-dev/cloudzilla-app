package handler

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

func bulkSelect(canTriage bool, r *http.Request, action, noun, stateAction string, labels []model.Label, milestones []model.Milestone, people []string) *components.BulkSelectData {
	if !canTriage {
		return nil
	}
	d := &components.BulkSelectData{Action: action, ReturnURL: r.URL.RequestURI(), Noun: noun, StateAction: stateAction, People: people}
	for _, l := range labels {
		d.Labels = append(d.Labels, components.BulkOption{Value: strconv.FormatInt(l.ID, 10), Label: l.Name, Color: l.Color})
	}
	for _, m := range milestones {
		if m.State == "open" {
			d.Milestones = append(d.Milestones, components.BulkOption{Value: strconv.FormatInt(m.ID, 10), Label: m.Title})
		}
	}
	return d
}

func (h *Handler) BulkIssues(w http.ResponseWriter, r *http.Request) {
	h.bulk(w, r, service.BulkIssues, "issues", h.PageIssues)
}

func (h *Handler) BulkPulls(w http.ResponseWriter, r *http.Request) {
	h.bulk(w, r, service.BulkPulls, "pulls", h.PagePulls)
}

func (h *Handler) bulk(w http.ResponseWriter, r *http.Request, kind service.BulkKind, listSegment string, page http.HandlerFunc) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	repo, ok := h.writableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req := service.BulkRequest{
		Kind:     kind,
		Action:   service.BulkAction(r.PostForm.Get("action")),
		Username: r.PostForm.Get("username"),
	}
	req.IDs = formIDs(r.PostForm)
	if s := r.PostForm.Get("label_id"); s != "" {
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid label id")
			return
		}
		req.LabelID = id
	}
	if s := r.PostForm.Get("milestone_id"); s != "" {
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid milestone id")
			return
		}
		req.MilestoneID = &id
	}

	res, err := h.Services.Bulk.Apply(r.Context(), repo, service.BulkActor{
		UserID: claims.UserID, Username: claims.Username,
		MayPush: middleware.AllowsRepoWrite(claims) && h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID),
	}, req)
	switch {
	case errors.Is(err, service.ErrBulkForbidden):
		writeError(w, http.StatusForbidden, err.Error())
		return
	case errors.Is(err, service.ErrBulkNoItems), errors.Is(err, service.ErrBulkTooMany), errors.Is(err, service.ErrBulkInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		slog.Error("bulk action failed", "owner", owner, "repo", repoName, "kind", kind, "action", req.Action, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	listPath := "/" + owner + "/" + repoName + "/" + listSegment
	back := bulkReturnURL(r.PostForm.Get("return"), listPath)
	if r.Header.Get("HX-Request") != "true" {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}

	toastType := "success"
	if res.Updated == 0 {
		toastType = "error"
	}
	toast(w, toastType, fmt.Sprintf("%d updated, %d skipped", res.Updated, res.Skipped))
	// The list redraws from a GET of the page the user was on, so filters and the page number survive.
	u, _ := url.Parse(back)
	get := r.Clone(r.Context())
	get.Method, get.URL, get.Body, get.PostForm, get.Form = http.MethodGet, u, http.NoBody, nil, nil
	get.Header = get.Header.Clone()
	get.Header.Del("Content-Type")
	page(w, get)
}

func formIDs(form url.Values) []int64 {
	var ids []int64
	for _, v := range form["ids"] {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

func bulkReturnURL(raw, listPath string) string {
	u, err := url.Parse(raw)
	if err != nil || u.IsAbs() || u.Host != "" || u.Path != listPath {
		return listPath
	}
	return u.RequestURI()
}
