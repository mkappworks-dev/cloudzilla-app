package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// PageWikiHome searches the wiki when the query has a q parameter, and otherwise redirects to the Home page.
func (h *Handler) PageWikiHome(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	if !r.URL.Query().Has("q") {
		http.Redirect(w, r, view.WikiPageURL(owner, repoName, "Home"), http.StatusFound)
		return
	}
	access, ok := h.readableWiki(w, r, owner, repoName)
	if !ok {
		return
	}

	data := view.WikiSearchData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), access.repo, "wiki", access.canManage),
		Repo:     *access.repo,
		Owner:    owner,
		RepoName: repoName,
		PageList: h.wikiPageList(r.Context(), owner, repoName),
		CanWrite: access.canWrite,
	}
	result, err := h.Services.Code.WikiSearch(r.Context(), owner, repoName, r.URL.Query().Get("q"))
	data.Query, data.Pages = result.Query, result.Pages
	switch {
	case errors.Is(err, service.ErrWikiQueryBlank):
		data.Refused = view.WikiSearchBlank
	case errors.Is(err, service.ErrWikiQueryTooShort):
		data.Refused = view.WikiSearchTooShort
	case err != nil:
		slog.Error("wiki search failed", "owner", owner, "repo", repoName, "error", err)
		h.ServerError(w, r)
		return
	default:
		data.Hits = h.wikiSearchHits(r.Context(), result.Hits)
	}
	h.render(w, r, pages.WikiSearch(data))
}

func (h *Handler) wikiSearchHits(ctx context.Context, hits []service.WikiSearchHit) []view.WikiSearchHitView {
	out := make([]view.WikiSearchHitView, len(hits))
	var revs []service.WikiRevision
	var edited []int
	for i, hit := range hits {
		out[i].WikiSearchHit = hit
		if hit.LastEdit != nil {
			revs = append(revs, *hit.LastEdit)
			edited = append(edited, i)
		}
	}
	views := h.wikiRevisionViews(ctx, revs)
	for j, i := range edited {
		out[i].LastEdit = &views[j]
	}
	return out
}

// wikiAccess is what the viewer may do in a wiki they can read.
type wikiAccess struct {
	repo      *model.Repository
	canWrite  bool
	canManage bool
}

// readableWiki answers 404 for a disabled wiki and for one the viewer cannot read, so a private wiki is not revealed.
func (h *Handler) readableWiki(w http.ResponseWriter, r *http.Request, owner, repoName string) (wikiAccess, bool) {
	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil || !h.Services.Repo.WikiEnabled(r.Context(), repo) {
		http.Error(w, "not found", http.StatusNotFound)
		return wikiAccess{}, false
	}
	access := wikiAccess{repo: repo}
	var uid *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		uid = &claims.UserID
		access.canWrite = h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)
		access.canManage = h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	}
	if !h.Services.Repo.CanRead(r.Context(), repo, uid) {
		http.Error(w, "not found", http.StatusNotFound)
		return wikiAccess{}, false
	}
	return access, true
}

func (h *Handler) wikiPageList(ctx context.Context, owner, repoName string) []service.WikiPageMeta {
	pageList, err := h.Services.Code.WikiPageListMeta(ctx, owner, repoName)
	if err != nil {
		slog.Error("failed to list wiki pages", "owner", owner, "repo", repoName, "error", err)
		return []service.WikiPageMeta{}
	}
	return pageList
}

// PageWikiPage renders a single wiki page (read view).
func (h *Handler) PageWikiPage(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	slug := chi.URLParam(r, "slug")

	if !validWikiSlug.MatchString(slug) {
		http.Error(w, "invalid page name", http.StatusBadRequest)
		return
	}

	access, ok := h.readableWiki(w, r, owner, repoName)
	if !ok {
		return
	}
	repo, canWrite, canManage := access.repo, access.canWrite, access.canManage

	pageList := h.wikiPageList(r.Context(), owner, repoName)

	rawContent, exists, err := h.Services.Code.WikiPageGet(r.Context(), owner, repoName, slug)
	if err != nil {
		h.ServerError(w, r)
		return
	}

	var lastEdit *view.WikiRevisionView
	revisionCount := 0
	if exists {
		revs, err := h.Services.Code.WikiPageRevisions(r.Context(), owner, repoName, slug, 1, 1)
		if err != nil {
			slog.Error("failed to read wiki page history", "owner", owner, "repo", repoName, "slug", slug, "error", err)
		} else if len(revs.Revisions) > 0 {
			lastEdit = &h.wikiRevisionViews(r.Context(), revs.Revisions)[0]
			revisionCount = revs.Total
		}
	}

	h.render(w, r, pages.WikiPage(view.WikiPageData{
		BasePage:    h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "wiki", canManage),
		Repo:        *repo,
		Owner:       owner,
		RepoName:    repoName,
		Slug:        slug,
		ContentHTML: h.renderMentionsHTML(r, markdown.RenderCtx(r.Context(), rawContent)),
		PageList:    pageList,
		CanWrite:    canWrite,
		CanManage:   canManage,
		Exists:      exists,

		LastEdit:      lastEdit,
		RevisionCount: revisionCount,
	}))
}

func (h *Handler) wikiRevisionViews(ctx context.Context, revs []service.WikiRevision) []view.WikiRevisionView {
	emails := make([]string, 0, len(revs))
	for _, rev := range revs {
		emails = append(emails, rev.AuthorEmail)
	}
	usernames := h.commitAuthorUsernames(ctx, emails...)
	out := make([]view.WikiRevisionView, len(revs))
	for i, rev := range revs {
		out[i] = view.WikiRevisionView{WikiRevision: rev, AuthorUsername: usernames[rev.AuthorEmail]}
	}
	return out
}

// PageWikiEdit renders the wiki editor for a page (create or edit).
func (h *Handler) PageWikiEdit(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	slug := chi.URLParam(r, "slug")

	if !validWikiSlug.MatchString(slug) {
		http.Error(w, "invalid page name", http.StatusBadRequest)
		return
	}

	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if !h.Services.Repo.WikiEnabled(r.Context(), repo) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// Gate private repos: check read permission before serving any wiki content.
	if !h.Services.Repo.CanRead(r.Context(), repo, &claims.UserID) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if !h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	rawContent, _, err := h.Services.Code.WikiPageGet(r.Context(), owner, repoName, slug)
	if err != nil {
		slog.Error("failed to load wiki page for editing", "owner", owner, "repo", repoName, "slug", slug, "error", err)
		h.ServerError(w, r)
		return
	}

	pageList, err := h.Services.Code.WikiPageListMeta(r.Context(), owner, repoName)
	if err != nil {
		slog.Error("failed to list wiki pages", "owner", owner, "repo", repoName, "error", err)
		pageList = []service.WikiPageMeta{}
	}

	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	h.render(w, r, pages.WikiEdit(view.WikiEditData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "wiki", canManage),
		Repo:     *repo,
		Owner:    owner,
		RepoName: repoName,
		Slug:     slug,
		Content:  rawContent,
		PageList: pageList,
		CanWrite: true,
	}))
}

func (h *Handler) PageWikiNew(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if !h.Services.Repo.WikiEnabled(r.Context(), repo) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if !h.Services.Repo.CanRead(r.Context(), repo, &claims.UserID) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if !h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	pageList, err := h.Services.Code.WikiPageListMeta(r.Context(), owner, repoName)
	if err != nil {
		slog.Error("failed to list wiki pages", "owner", owner, "repo", repoName, "error", err)
		pageList = []service.WikiPageMeta{}
	}

	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	h.render(w, r, pages.WikiNew(view.WikiNewData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "wiki", canManage),
		Repo:     *repo,
		Owner:    owner,
		RepoName: repoName,
		PageList: pageList,
	}))
}

// PageWikiHistory lists a page's revisions, newest first.
func (h *Handler) PageWikiHistory(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	slug := chi.URLParam(r, "slug")
	if !validWikiSlug.MatchString(slug) {
		http.Error(w, "invalid page name", http.StatusBadRequest)
		return
	}
	access, ok := h.readableWiki(w, r, owner, repoName)
	if !ok {
		return
	}

	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	list, err := h.Services.Code.WikiPageRevisions(r.Context(), owner, repoName, slug, page, service.WikiRevisionsPerPage)
	if err != nil {
		slog.Error("failed to read wiki page history", "owner", owner, "repo", repoName, "slug", slug, "error", err)
		h.ServerError(w, r)
		return
	}
	if list.Total == 0 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	revs := h.wikiRevisionViews(r.Context(), list.Revisions)
	h.render(w, h.withAvatars(r, wikiRevisionUsernames(revs)...), pages.WikiHistory(view.WikiHistoryData{
		BasePage:   h.withRepoSubnav(r.Context(), basePage(r, h.Services), access.repo, "wiki", access.canManage),
		Repo:       *access.repo,
		Owner:      owner,
		RepoName:   repoName,
		Slug:       slug,
		PageList:   h.wikiPageList(r.Context(), owner, repoName),
		CanWrite:   access.canWrite,
		Revisions:  revs,
		Total:      list.Total,
		Page:       list.Page,
		TotalPages: list.TotalPages,
	}))
}

// PageWikiRevision shows one revision of a page: its changes and the page as it was.
func (h *Handler) PageWikiRevision(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	slug := chi.URLParam(r, "slug")
	if !validWikiSlug.MatchString(slug) {
		http.Error(w, "invalid page name", http.StatusBadRequest)
		return
	}
	access, ok := h.readableWiki(w, r, owner, repoName)
	if !ok {
		return
	}

	detail, err := h.Services.Code.WikiPageRevision(r.Context(), owner, repoName, slug, chi.URLParam(r, "sha"))
	if errors.Is(err, service.ErrWikiRevisionNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("failed to read wiki revision", "owner", owner, "repo", repoName, "slug", slug, "error", err)
		h.ServerError(w, r)
		return
	}

	rev := h.wikiRevisionViews(r.Context(), []service.WikiRevision{detail.Revision})[0]
	h.render(w, r, pages.WikiRevision(view.WikiRevisionData{
		BasePage:    h.withRepoSubnav(r.Context(), basePage(r, h.Services), access.repo, "wiki", access.canManage),
		Repo:        *access.repo,
		Owner:       owner,
		RepoName:    repoName,
		Slug:        slug,
		PageList:    h.wikiPageList(r.Context(), owner, repoName),
		CanWrite:    access.canWrite,
		Revision:    rev,
		Number:      detail.Number,
		Total:       detail.Total,
		Previous:    detail.Previous,
		Diff:        detail.Diff,
		ContentHTML: h.renderMentionsHTML(r, markdown.RenderCtx(r.Context(), detail.Content)),
	}))
}

func wikiRevisionUsernames(revs []view.WikiRevisionView) []string {
	var names []string
	for _, rev := range revs {
		if rev.AuthorUsername != "" {
			names = append(names, rev.AuthorUsername)
		}
	}
	return names
}
