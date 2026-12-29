package handler

import (
	"cmp"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

type itemKind struct {
	noun, list, listName, tab string
}

var itemKinds = map[string]itemKind{
	model.ThreadKindIssue:      {"issue", "issues", "issues", "issues"},
	model.ThreadKindPull:       {"pull request", "pulls", "pull requests", "pull_requests"},
	model.ThreadKindDiscussion: {"discussion", "discussions", "discussions", "discussions"},
}

type itemPath struct {
	owner, repo, kind string
	number            int
}

func itemOf(path string) (at itemPath, ok bool) {
	rest, ok := strings.CutPrefix(path, "/api/v1/repos/")
	if !ok {
		rest = strings.TrimPrefix(strings.TrimPrefix(path, "/fragments/"), "/")
	}
	segs := strings.SplitN(rest, "/", 5)
	if len(segs) < 4 {
		return at, false
	}
	number, err := strconv.Atoi(segs[3])
	if err != nil {
		return at, false
	}
	for kind, k := range itemKinds {
		if k.list != segs[2] {
			continue
		}
		owner, ownerErr := url.PathUnescape(segs[0])
		repo, repoErr := url.PathUnescape(segs[1])
		return itemPath{owner, repo, kind, number}, ownerErr == nil && repoErr == nil
	}
	return at, false
}

// DeletedConversations answers for every address of a deleted item before its handler runs, so that a new route can't
// answer differently. The viewer isn't known this early, so auth runs, and only for a number that has a record. An
// address without a route is left alone: there the refusal of a token would tell that number from one never used.
func (h *Handler) DeletedConversations(auth func(http.Handler) http.Handler, routes chi.Routes) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			at, ok := itemOf(r.URL.EscapedPath())
			if !ok || !routes.Match(chi.NewRouteContext(), r.Method, cmp.Or(r.URL.RawPath, r.URL.Path)) {
				next.ServeHTTP(w, r)
				return
			}
			deleted, err := h.Services.Deletion.HasRecord(r.Context(), at.owner, at.repo, at.kind, at.number)
			if err != nil {
				slog.Error("deleted item lookup failed", "kind", at.kind, "number", at.number, "error", err)
				h.ServerError(w, r)
				return
			}
			if !deleted {
				next.ServeHTTP(w, r)
				return
			}
			auth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !h.answerDeleted(w, r, at) {
					next.ServeHTTP(w, r)
				}
			})).ServeHTTP(w, r)
		})
	}
}

func (h *Handler) answerDeleted(w http.ResponseWriter, r *http.Request, at itemPath) bool {
	repo, err := h.Services.Repo.Get(r.Context(), at.owner, at.repo)
	if err != nil {
		return false
	}
	d, err := h.Services.Deletion.Deleted(r.Context(), repo, viewerOf(r), at.kind, at.number)
	if err != nil {
		slog.Error("deleted item lookup failed", "repo_id", repo.ID, "kind", at.kind, "number", at.number, "error", err)
		h.ServerError(w, r)
		return true
	}
	if d == nil {
		return false
	}
	kind := itemKinds[at.kind]
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case isAPIRequest(r):
		writeError(w, http.StatusGone, kind.noun+" was deleted")
	case r.Header.Get("HX-Request") == "true" && r.Method != http.MethodGet:
		// As JSON, which the layout shows as a toast.
		writeError(w, http.StatusGone, "This "+kind.noun+" was deleted")
	case strings.HasPrefix(r.URL.Path, "/fragments/"):
		http.Error(w, kind.noun+" was deleted", http.StatusGone)
	default:
		viewer := viewerOf(r)
		canManage := viewer != nil && h.Services.Repo.WouldManage(r.Context(), repo, *viewer)
		w.WriteHeader(http.StatusGone)
		h.render(w, r, pages.Deleted(view.DeletedPageData{
			BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, kind.tab, canManage),
			Owner:    repo.OwnerName, RepoName: repo.Name, Noun: kind.noun, Number: d.Number,
			ListURL: "/" + repo.OwnerName + "/" + repo.Name + "/" + kind.list, ListName: kind.listName,
			DeletedAt: d.DeletedAt, DeletedBy: d.DeletedBy, WasHidden: d.WasHidden, CanManage: canManage,
		}))
	}
	return true
}
