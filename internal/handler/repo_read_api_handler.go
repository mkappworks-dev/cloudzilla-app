package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// maxContentsBytes is the raw view's cap; the JSON body base64-encodes the file, so it runs a third larger.
const maxContentsBytes = maxRawBlobBytes

// codeReadError answers a failed git read: a missing repository directory, empty repository, ref or path is a 404.
func codeReadError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, service.ErrEmptyRepo):
		writeError(w, http.StatusNotFound, "repository is empty")
	case errors.Is(err, service.ErrRefNotFound), errors.Is(err, plumbing.ErrObjectNotFound), errors.Is(err, gogit.ErrRepositoryNotExists):
		writeError(w, http.StatusNotFound, "ref not found")
	case errors.Is(err, service.ErrPathNotFound):
		writeError(w, http.StatusNotFound, "path not found")
	case errors.Is(err, service.ErrBlobTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "file too large for the contents API; use the raw URL")
	default:
		slog.Error("repo read API failed", "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

// pageOf returns the slice of items that page p covers.
func pageOf[T any](items []T, p pageParams) []T {
	start := min(p.offset(), len(items))
	return items[start:min(start+p.perPage, len(items))]
}

func (h *Handler) ListBranches(w http.ResponseWriter, r *http.Request) {
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	paging, msg := parsePageParams(r.URL.Query())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	all, err := h.Services.Code.APIBranches(owner, repoName, repo.DefaultBranch)
	if err != nil {
		codeReadError(w, r, err)
		return
	}
	branches := pageOf(all, paging)
	if !h.markProtected(w, r, repo, branches) {
		return
	}
	setPageHeaders(w, r, paging, len(all), false)
	writeJSON(w, http.StatusOK, branches)
}

func (h *Handler) GetBranch(w http.ResponseWriter, r *http.Request) {
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	name := unescapeRouted(r, chi.URLParam(r, "*"))
	branch, err := h.Services.Code.APIBranch(owner, repoName, name, repo.DefaultBranch)
	if err != nil {
		codeReadError(w, r, err)
		return
	}
	one := []service.APIBranch{*branch}
	if !h.markProtected(w, r, repo, one) {
		return
	}
	writeJSON(w, http.StatusOK, one[0])
}

// markProtected sets Protected on each of branches, answering a 500 itself when the rules can't be read.
func (h *Handler) markProtected(w http.ResponseWriter, r *http.Request, repo *model.Repository, branches []service.APIBranch) bool {
	names := make([]string, len(branches))
	for i, b := range branches {
		names[i] = b.Name
	}
	protected, err := h.Services.BranchProtection.ProtectedAmong(r.Context(), repo.ID, names)
	if err != nil {
		codeReadError(w, r, err)
		return false
	}
	for i := range branches {
		branches[i].Protected = protected[branches[i].Name]
	}
	return true
}

func (h *Handler) ListTags(w http.ResponseWriter, r *http.Request) {
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	if _, ok := h.readableRepoJSON(w, r, owner, repoName); !ok {
		return
	}
	paging, msg := parsePageParams(r.URL.Query())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	all, err := h.Services.Code.APITags(owner, repoName)
	if err != nil {
		codeReadError(w, r, err)
		return
	}
	setPageHeaders(w, r, paging, len(all), false)
	writeJSON(w, http.StatusOK, pageOf(all, paging))
}

func (h *Handler) ListCommits(w http.ResponseWriter, r *http.Request) {
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	paging, msg := parsePageParams(r.URL.Query())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	q := r.URL.Query()
	ref := q.Get("sha")
	if ref == "" {
		ref = repo.DefaultBranch
	}
	commits, hasNext, err := h.Services.Code.APICommits(owner, repoName, ref, q.Get("path"), paging.page, paging.perPage)
	if err != nil {
		codeReadError(w, r, err)
		return
	}
	setPageHeaders(w, r, paging, -1, hasNext)
	writeJSON(w, http.StatusOK, commits)
}

func (h *Handler) GetCommit(w http.ResponseWriter, r *http.Request) {
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	if _, ok := h.readableRepoJSON(w, r, owner, repoName); !ok {
		return
	}
	commit, err := h.Services.Code.APICommitDetail(owner, repoName, unescapeRouted(r, chi.URLParam(r, "sha")))
	if err != nil {
		codeReadError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, commit)
}

// GetContents serves a file as base64 JSON or a directory as its entries.
func (h *Handler) GetContents(w http.ResponseWriter, r *http.Request) {
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	ref := r.URL.Query().Get("ref")
	if ref == "" {
		ref = repo.DefaultBranch
	}
	file, dir, err := h.Services.Code.APIContents(owner, repoName, ref, unescapeRouted(r, chi.URLParam(r, "*")), maxContentsBytes)
	switch {
	case err != nil:
		codeReadError(w, r, err)
	case dir != nil:
		writeJSON(w, http.StatusOK, dir)
	default:
		writeJSON(w, http.StatusOK, file)
	}
}

// Compare takes "{base}...{head}" as one wildcard because refs may contain "/".
func (h *Handler) Compare(w http.ResponseWriter, r *http.Request) {
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	if _, ok := h.readableRepoJSON(w, r, owner, repoName); !ok {
		return
	}
	base, head, found := strings.Cut(unescapeRouted(r, chi.URLParam(r, "*")), "...")
	if !found || base == "" || head == "" {
		writeError(w, http.StatusBadRequest, "compare takes {base}...{head}")
		return
	}
	cmp, err := h.Services.Code.APICompare(owner, repoName, base, head)
	if err != nil {
		codeReadError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, cmp)
}
