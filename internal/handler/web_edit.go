package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// editBranch answers whether viewerID may commit to branch of a repository they read. maintainer is nil for somebody who
// writes the repository. Anybody else may commit to that branch only.
func (h *Handler) editBranch(r *http.Request, repo *model.Repository, branch string, viewerID int64) (maintainer *service.MaintainerCommit, ok bool) {
	if h.Services.Repo.CanWrite(r.Context(), repo, viewerID) {
		return nil, true
	}
	maintainer, err := h.Services.HeadGrant.Commit(r.Context(), repo, branch, viewerID)
	if err != nil && !errors.Is(err, service.ErrNoHeadGrant) {
		slog.Error("maintainer edits: grants unavailable", "repo_id", repo.ID, "error", err)
	}
	return maintainer, err == nil
}

// editable is a branch whose files the viewer may change on the web. path is what the URL says after the branch.
type editable struct {
	repo       *model.Repository
	refs       service.RefView
	ref, path  string
	maintainer *service.MaintainerCommit
}

// editableBranch answers the request itself unless it returns true. wholeRef is for a URL that names a branch and no path.
func (h *Handler) editableBranch(w http.ResponseWriter, r *http.Request, owner, repoName string, viewerID int64, wholeRef bool) (editable, bool) {
	repo, ok := h.readableRepo(w, r, owner, repoName, viewerID)
	if !ok {
		return editable{}, false
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return editable{}, false
	}
	e := editable{repo: repo, refs: refs, ref: routeRefPath(r)}
	if !wholeRef {
		e.ref, e.path = h.Services.Code.SplitRefPath(r.Context(), refs, e.ref)
	}
	if e.maintainer, ok = h.editBranch(r, repo, e.ref, viewerID); !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return editable{}, false
	}
	if err := service.CheckContentWritable(repo); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return editable{}, false
	}
	return e, true
}

// editableBranchJSON is editableBranch for htmx, which shows a JSON refusal as a toast.
func (h *Handler) editableBranchJSON(w http.ResponseWriter, r *http.Request, owner, repoName string, viewerID int64) (editable, bool) {
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return editable{}, false
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return editable{}, false
	}
	e := editable{repo: repo, refs: refs}
	e.ref, e.path = h.Services.Code.SplitRefPath(r.Context(), refs, routeRefPath(r))
	if e.maintainer, ok = h.editBranch(r, repo, e.ref, viewerID); !ok {
		writeError(w, http.StatusForbidden, h.writeRefusal(r.Context(), repo, viewerID))
		return editable{}, false
	}
	if err := service.CheckContentWritable(repo); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return editable{}, false
	}
	return e, true
}
