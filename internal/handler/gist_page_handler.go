package handler

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

const gistsPerPage = 50

// PageGists renders the public gist explore page.
func (h *Handler) PageGists(w http.ResponseWriter, r *http.Request) {
	page := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}
	tab := r.URL.Query().Get("tab")
	if tab != "private" {
		tab = "public"
	}
	sortBy := r.URL.Query().Get("sort")
	switch sortBy {
	case "created", "name":
	default:
		sortBy = "updated"
	}

	ctx := r.Context()
	claims, signedIn := middleware.ClaimsFromContext(ctx)

	if tab == "private" && !signedIn {
		tab = "public"
	}

	var rows []model.GistListRow
	if tab == "private" && signedIn {
		privateGists, err := h.Services.Gist.ListPrivateByOwner(ctx, claims.UserID, sortBy, page, gistsPerPage)
		if err != nil {
			slog.Error("gists: failed to load private gists", "user_id", claims.UserID, "page", page, "error", err)
			h.ServerError(w, r)
			return
		}
		for _, g := range privateGists {
			rows = append(rows, model.GistListRow{Gist: g})
		}
	} else {
		var err error
		rows, err = h.Services.Gist.ListWithCounts(ctx, "", sortBy, page, gistsPerPage)
		if err != nil {
			slog.Error("gists: failed to load public gists", "page", page, "error", err)
			h.ServerError(w, r)
			return
		}
	}
	hasNext := len(rows) == gistsPerPage
	if rows == nil {
		rows = []model.GistListRow{}
	}

	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	filenamesByGist, err := h.Services.Gist.LoadFilenames(ctx, ids)
	if err != nil {
		slog.Error("gists: failed to load gist filenames", "error", err)
		h.ServerError(w, r)
		return
	}

	items := make([]view.GistListItem, 0, len(rows))
	for _, row := range rows {
		files := filenamesByGist[row.ID]
		label, chipClass := gistLanguage(files)
		// Private tab path skips ListWithCounts, so derive FileCount here.
		if tab == "private" {
			row.FileCount = int64(len(files))
		}
		items = append(items, view.GistListItem{GistListRow: row, LanguageLabel: label, LanguageClass: chipClass})
	}

	data := view.GistsData{
		BasePage:            basePage(r, h.Services),
		Gists:               items,
		Page:                page,
		HasNext:             hasNext,
		Tab:                 tab,
		Sort:                sortBy,
		PrivateTabAvailable: signedIn,
	}
	if n, err := h.Services.Gist.CountPublic(ctx); err == nil {
		data.PublicCount = n
	} else {
		slog.Warn("gists: public count failed; hiding badge", "error", err)
		data.PublicCount = -1
	}
	if signedIn {
		if n, err := h.Services.Gist.CountPrivateByUser(ctx, claims.UserID); err == nil {
			data.PrivateCount = n
		} else {
			slog.Warn("gists: private count failed; hiding badge", "user_id", claims.UserID, "error", err)
			data.PrivateCount = -1
		}
		data.BasePage = withAccountSubnav(data.BasePage, "explore-gists", h.accountCounts(ctx, claims.UserID))
	}
	owners := make([]string, len(data.Gists))
	for i, g := range data.Gists {
		owners[i] = g.OwnerName
	}
	h.render(w, h.withAvatars(r, owners...), pages.Gists(data))
}

// PageGistNew renders the new gist form.
func (h *Handler) PageGistNew(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	data := view.GistNewData{BasePage: basePage(r, h.Services)}
	if claims, ok := middleware.ClaimsFromContext(ctx); ok {
		data.BasePage = withAccountSubnav(data.BasePage, "gists", h.accountCounts(ctx, claims.UserID))
	}
	h.render(w, r, pages.GistNew(data))
}

// PageGistDetail renders a gist's detail page.
func (h *Handler) PageGistDetail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, signedIn := middleware.ClaimsFromContext(ctx)
	var viewerID int64
	if signedIn {
		viewerID = claims.UserID
	}
	g, files, ok := h.readableGist(w, r, viewerID)
	if !ok {
		return
	}
	data := view.GistDetailData{
		BasePage: basePage(r, h.Services),
		Gist:     *g,
		Files:    files,
		IsOwner:  signedIn && viewerID == g.OwnerID,
	}
	var err error
	if data.Social, err = h.Services.Gist.Social(ctx, g.ID, viewerID); err != nil {
		slog.Error("gist: social counts failed", "gist_id", g.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	if g.ForkedFromID != nil {
		if src, _, err := h.Services.Gist.GetReadable(ctx, *g.ForkedFromID, viewerID); err == nil {
			data.ForkedFrom = src
		}
	}
	comments, err := h.Services.Gist.ListComments(ctx, g.ID)
	if err != nil {
		slog.Error("gist: comments failed", "gist_id", g.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	names := []string{g.OwnerName}
	for _, c := range comments {
		data.Comments = append(data.Comments, renderGistComment(r, c))
		names = append(names, c.AuthorName)
	}
	if signedIn {
		active := "explore-gists"
		if data.IsOwner {
			active = "gists"
		}
		data.BasePage = withAccountSubnav(data.BasePage, active, h.accountCounts(ctx, claims.UserID))
	}
	h.render(w, h.withAvatars(r, names...), pages.GistDetail(data))
}

// PageGistEdit renders the gist edit form.
func (h *Handler) PageGistEdit(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	claims, ok := middleware.ClaimsFromContext(ctx)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	g, files, err := h.Services.Gist.Get(ctx, id)
	if err != nil {
		http.Error(w, "gist not found", http.StatusNotFound)
		return
	}
	if g.OwnerID != claims.UserID {
		if !g.Public {
			http.Error(w, "gist not found", http.StatusNotFound)
			return
		}
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if files == nil {
		files = []model.GistFile{}
	}
	data := view.GistEditData{
		BasePage: basePage(r, h.Services),
		Gist:     *g,
		Files:    files,
	}
	data.BasePage = withAccountSubnav(data.BasePage, "gists", h.accountCounts(ctx, claims.UserID))
	h.render(w, r, pages.GistEdit(data))
}
