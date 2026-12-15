package handler

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PageSearch(w http.ResponseWriter, r *http.Request) {
	params := service.SearchParams{
		Query: r.URL.Query().Get("q"),
		Type:  r.URL.Query().Get("type"),
		Sort:  r.URL.Query().Get("sort"),
	}
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil {
		params.Page = p
	}
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		params.Viewer = &claims.UserID
	}

	data := view.SearchData{
		BasePage: basePage(r, h.Services),
		Query:    params.Query,
		Type:     params.Type,
		Sort:     params.Sort,
	}

	if params.Query != "" {
		results, err := h.Services.Search.Search(r.Context(), params)
		if err != nil {
			slog.Error("search failed", "type", params.Type, "error", err)
			data.Failed = true
		}
		data.Results = results
		data.Sort = results.Sort
		data.Type = results.Type
	}

	var avatars map[string]string
	if data.Results != nil {
		avatars = userAvatarKeys(data.Results.Users)
		for _, o := range data.Results.Orgs {
			avatars[o.Name] = o.AvatarKey
		}
	}
	h.render(w, withKnownAvatars(r, avatars), pages.Search(data))
}
