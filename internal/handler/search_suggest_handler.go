package handler

import (
	"log/slog"
	"net/http"
	"regexp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

// Prefixes the option ids, so two lists on one page (topnav and results page) never share an id.
var suggestListID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,40}$`)

func (h *Handler) SearchSuggest(w http.ResponseWriter, r *http.Request) {
	var userID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		userID = &claims.UserID
	}

	listID := r.URL.Query().Get("list")
	if !suggestListID.MatchString(listID) {
		listID = "topnav-suggest"
	}

	s, _ := h.Services.Search.Suggest(r.Context(), r.URL.Query().Get("q"), userID)

	// Users and orgs share a namespace, so one map serves both avatars.
	keys := userAvatarKeys(s.Users)
	for _, o := range s.Orgs {
		keys[o.Name] = o.AvatarKey
	}

	// The same URL answers differently per viewer; a shared cache must not replay it.
	w.Header().Set("Cache-Control", "private, no-store")
	h.render(w, withKnownAvatars(r, keys), fragments.SearchSuggestions(view.SearchSuggestionsData{Suggestions: s, ListID: listID}))
}

const nameSuggestLimit = 8

type nameSuggestion struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

func suggestPerson(u model.User) nameSuggestion {
	return nameSuggestion{Name: u.Username, Kind: "user", AvatarURL: components.AvatarURL(u.AvatarKey)}
}

// SuggestNames completes the fields that take a username. orgs=1 adds organizations; owner and repo add the teams of that
// repository's organization which the caller may see.
func (h *Handler) SuggestNames(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ctx := r.Context()
	out := []nameSuggestion{}

	users, err := h.Services.Search.SuggestUsernames(ctx, q.Get("q"), nameSuggestLimit)
	if err != nil {
		slog.Warn("suggest names: users", "error", err)
	}
	for _, u := range users {
		out = append(out, suggestPerson(u))
	}
	if q.Get("orgs") == "1" {
		orgs, err := h.Services.Search.SuggestOrgNames(ctx, q.Get("q"), nameSuggestLimit)
		if err != nil {
			slog.Warn("suggest names: organizations", "error", err)
		}
		for _, o := range orgs {
			out = append(out, nameSuggestion{Name: o.Name, Kind: "org", AvatarURL: components.AvatarURL(o.AvatarKey)})
		}
	}
	if q.Get("repo") != "" {
		if query, ok := service.SuggestQuery(q.Get("q")); ok {
			for _, t := range h.editorTeams(r, service.PaletteScope{Owner: q.Get("owner"), Repo: q.Get("repo")}, query) {
				out = append(out, nameSuggestion{Name: t.Name, Kind: "team"})
			}
		}
	}

	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, out)
}
