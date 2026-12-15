package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// PageCompare renders /{owner}/{repo}/compare/{base}...{head}, where head is a branch of this repository or
// "owner/name:branch" of a fork in its network. It is read-only: nothing is created and no object is copied.
func (h *Handler) PageCompare(w http.ResponseWriter, r *http.Request) {
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	viewer := viewerOf(r)
	base, headSpec, _ := strings.Cut(unescapeRouted(r, chi.URLParam(r, "*")), "...")
	if base == "" {
		base = repo.DefaultBranch
	}
	headRepoName, headBranch := service.SplitCompareHead(headSpec)

	baseBranches := h.listBranches(r.Context(), owner, repoName, repo.DefaultBranch)
	data := view.ComparePageData{
		BasePage:     h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", viewer != nil && h.Services.Repo.CanManage(r.Context(), repo, *viewer)),
		Repo:         *repo,
		Owner:        owner,
		RepoName:     repoName,
		Base:         base,
		BaseBranches: baseBranches,
		HeadRepo:     owner + "/" + repoName,
	}
	choices, err := h.Services.Pull.CompareHeadRepos(r.Context(), repo, viewer)
	if err != nil {
		slog.Warn("compare: head repositories failed", "repo_id", repo.ID, "error", err)
	}
	for _, c := range choices {
		data.HeadRepoChoices = append(data.HeadRepoChoices, c.OwnerName+"/"+c.Name)
	}
	if len(data.HeadRepoChoices) == 0 {
		data.HeadRepoChoices = []string{data.HeadRepo}
	}

	head := repo
	if headRepoName != "" {
		head, err = h.resolveCompareHead(r, repo, viewer, headRepoName)
		switch {
		case errors.Is(err, service.ErrCompareHeadUnavailable):
			data.Unavailable = true
			h.renderCompare(w, r, http.StatusNotFound, data)
			return
		case errors.Is(err, service.ErrCompareHeadNotInNetwork):
			data.NotInNetwork = headRepoName
			h.renderCompare(w, r, http.StatusUnprocessableEntity, data)
			return
		case err != nil:
			slog.Error("compare: resolve head", "repo_id", repo.ID, "head", headRepoName, "error", err)
			h.ServerError(w, r)
			return
		}
		data.HeadRepo = head.OwnerName + "/" + head.Name
		if headBranch == "" {
			headBranch = head.DefaultBranch
		}
	}

	hc := headChoice{}
	headBranches := baseBranches
	if head.ID != repo.ID {
		hc.repo = data.HeadRepo
		hc.branches = h.listBranches(r.Context(), head.OwnerName, head.Name, head.DefaultBranch)
		headBranches = hc.branches
	}
	data.HeadBranches, data.HeadBranch = headBranches, headBranch
	if headBranch == "" {
		h.renderCompare(w, r, http.StatusOK, data)
		return
	}

	data.Preview = h.comparePreview(r.Context(), owner, repoName, hc, baseBranches, base, headBranch)
	if data.Preview != nil && data.Preview.Missing != "" {
		data.Preview, data.Unavailable = nil, true
		h.renderCompare(w, r, http.StatusNotFound, data)
		return
	}
	data.CreateURL, data.CreateNote = h.compareCreate(r, repo, head, viewer, base, headBranch)
	if head.ID != repo.ID {
		data.SwapURL = "/" + head.OwnerName + "/" + head.Name + "/compare/" + escapeRefPath(headBranch) + "..." + owner + "/" + repoName + ":" + escapeRefPath(base)
	} else {
		data.SwapURL = "/" + owner + "/" + repoName + "/compare/" + escapeRefPath(headBranch) + "..." + escapeRefPath(base)
	}
	h.renderCompare(w, r, http.StatusOK, data)
}

func (h *Handler) resolveCompareHead(r *http.Request, base *model.Repository, viewer *int64, headRepoName string) (*model.Repository, error) {
	owner, name, ok := strings.Cut(headRepoName, "/")
	if !ok || owner == "" || name == "" {
		return nil, service.ErrCompareHeadUnavailable
	}
	return h.Services.Pull.ResolveCompareHead(r.Context(), base, viewer, owner, name)
}

// compareCreate is the New pull request link for the comparison, or why the viewer has none.
func (h *Handler) compareCreate(r *http.Request, base, head *model.Repository, viewer *int64, baseBranch, headBranch string) (createURL, note string) {
	if viewer == nil {
		return "", "Sign in to open a pull request."
	}
	if head.ID != base.ID && !h.Services.Repo.CanWrite(r.Context(), head, *viewer) {
		return "", "Opening a pull request needs write access to " + head.OwnerName + "/" + head.Name + "."
	}
	q := url.Values{"base": {baseBranch}, "head": {headBranch}}
	if head.ID != base.ID {
		q.Set("head_repo", head.OwnerName+"/"+head.Name)
	}
	return "/" + base.OwnerName + "/" + base.Name + "/pulls/new?" + q.Encode(), ""
}

func (h *Handler) renderCompare(w http.ResponseWriter, r *http.Request, status int, data view.ComparePageData) {
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	h.render(w, r, pages.Compare(data))
}

// escapeRefPath escapes each segment of a branch name for a URL path but keeps its slashes.
func escapeRefPath(ref string) string {
	parts := strings.Split(ref, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
