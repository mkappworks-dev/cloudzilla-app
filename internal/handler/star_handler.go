package handler

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) StarRepo(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}

	if err := h.Services.Star.Star(r.Context(), owner, repoName, claims.UserID); err != nil {
		slog.Error("operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	repoID := repo.ID
	go h.Services.Event.Record(context.Background(), claims.UserID, claims.Username, &repoID, repoName, owner, model.EventStar, map[string]any{})

	if r.Header.Get("HX-Request") == "true" {
		h.renderStarButtonFragment(w, r, owner, repoName, claims.UserID)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) UnstarRepo(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	if _, ok := h.readableRepoJSON(w, r, owner, repoName); !ok {
		return
	}

	if err := h.Services.Star.Unstar(r.Context(), owner, repoName, claims.UserID); err != nil {
		slog.Error("operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if back, ok := starsReturn(r); ok {
		data, err := h.accountStarsData(r, claims.UserID, back)
		if err != nil {
			slog.Error("unstar: failed to reload the stars list", "error", err)
			writeError(w, http.StatusInternalServerError, "Unstarred "+owner+"/"+repoName+", but couldn't reload the list. Refresh the page.")
			return
		}
		if shown, ok := starsPageMoved(back, data.Stars.Page); ok {
			w.Header().Set("HX-Replace-Url", shown)
		}
		toast(w, "success", "Unstarred "+owner+"/"+repoName)
		h.render(w, r, pages.StarsUnstarSwap(data))
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		h.renderStarButtonFragment(w, r, owner, repoName, claims.UserID)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) ListStargazers(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}

	stargazers, _ := h.Services.Star.ListStargazers(r.Context(), owner, repoName)
	if stargazers == nil {
		stargazers = []model.User{}
	}

	starCount, _ := h.Services.Star.GetStarCount(r.Context(), repo.ID)

	if r.Header.Get("HX-Request") == "true" {
		out := make([]publicUser, len(stargazers))
		for i, u := range stargazers {
			out[i] = newPublicUser(u, h.Cfg.Server.BaseURL)
		}
		writeJSON(w, http.StatusOK, out)
		return
	}

	h.render(w, withKnownAvatars(r, userAvatarKeys(stargazers)), pages.Stargazers(view.StargazersData{
		BasePage:   basePage(r, h.Services),
		Repo:       *repo,
		Owner:      owner,
		RepoName:   repoName,
		Stargazers: stargazers,
		StarCount:  starCount,
	}))
}

func (h *Handler) renderStarButtonFragment(w http.ResponseWriter, r *http.Request, owner, repoName string, userID int64) {
	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil {
		http.Error(w, "repo not found", http.StatusNotFound)
		return
	}
	count, _ := h.Services.Star.GetStarCount(r.Context(), repo.ID)
	isStarred, _ := h.Services.Star.IsStarred(r.Context(), repo.ID, userID)
	h.render(w, r, fragments.StarButton(view.StarButtonData{
		Owner:     owner,
		RepoName:  repoName,
		RepoID:    repo.ID,
		Count:     count,
		IsStarred: isStarred,
		LoggedIn:  true,
	}))
}

// starsPageMoved is the /stars address of page when it isn't the page back asked for, as when the unstar emptied the
// last page and the list clamped to the one before.
func starsPageMoved(back url.Values, page int) (string, bool) {
	asked, err := strconv.Atoi(back.Get("page"))
	if err != nil {
		asked = 1
	}
	if asked == page {
		return "", false
	}
	q := maps.Clone(back)
	if page > 1 {
		q.Set("page", strconv.Itoa(page))
	} else {
		q.Del("page")
	}
	if len(q) == 0 {
		return "/stars", true
	}
	return "/stars?" + q.Encode(), true
}

// starsReturn reads the /stars address an Unstar button on that page sends as return, and with it its filter and page.
func starsReturn(r *http.Request) (url.Values, bool) {
	if r.Header.Get("HX-Request") != "true" {
		return nil, false
	}
	u, err := url.Parse(r.URL.Query().Get("return"))
	if err != nil || u.Scheme != "" || u.Host != "" || u.Path != "/stars" {
		return nil, false
	}
	return u.Query(), true
}
