package handler

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// Anyone but a writer, or a pull request with nothing to resolve here, is sent back to the pull request, which says what to
// do instead.
func (h *Handler) PagePullResolveConflicts(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		h.NotFound(w, r)
		return
	}
	repo, ok := h.readableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	pull, err := h.Services.Pull.Get(r.Context(), owner, repoName, number, viewerOf(r))
	if err != nil {
		h.NotFound(w, r)
		return
	}
	pullURL := fmt.Sprintf("/%s/%s/pulls/%d", owner, repoName, number)
	if pull.State != model.PRStateOpen || pull.StackPosition > 1 && !pull.NeedsRestack || repo.ContentReadOnly() || !h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID) ||
		pull.CrossRepo && h.forkHeadRefusal(r.Context(), repo, pull, claims.UserID) != nil {
		http.Redirect(w, r, pullURL, http.StatusSeeOther)
		return
	}
	r, free := holdDiffSlot(r)
	defer free()
	if pull.NeedsRestack {
		h.pageResolveRestack(w, r, refs, repo, pull, claims.UserID)
		return
	}
	conflicts, err := h.Services.Code.PullConflicts(r.Context(), refs, pull.BaseBranch, pull.HeadRef())
	if err != nil {
		slog.Warn("resolve page: reading the conflicts failed", "owner", owner, "repo", repoName, "pull_number", number, "error", err)
		http.Redirect(w, r, pullURL, http.StatusSeeOther)
		return
	}
	if conflicts.Unresolvable.Cause != "" || len(conflicts.Files) == 0 {
		http.Redirect(w, r, pullURL, http.StatusSeeOther)
		return
	}

	h.renderResolver(w, r, repo, pull, claims.UserID, view.ResolvePayload{
		BaseTip:        conflicts.BaseTip.String(),
		HeadTip:        conflicts.HeadTip.String(),
		SubmitURL:      fmt.Sprintf("/api/v1/repos/%s/%s/pulls/%d/resolve-conflicts", owner, repoName, number),
		DefaultMessage: service.DefaultUpdateBranchMessage(pull.BaseBranch, pull.HeadBranch),
		Files:          resolveFiles(conflicts.Files),
	})
}

func (h *Handler) renderResolver(w http.ResponseWriter, r *http.Request, repo *model.Repository, pull *model.PullRequest, userID int64, payload view.ResolvePayload) {
	pullURL := fmt.Sprintf("/%s/%s/pulls/%d", repo.OwnerName, repo.Name, pull.Number)
	payload.PullURL, payload.BaseBranch, payload.HeadBranch = pullURL, pull.BaseBranch, pull.HeadBranch
	canManage := h.Services.Repo.CanManage(r.Context(), repo, userID)
	h.render(w, r, pages.PullResolveConflicts(view.PullResolveData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "pull_requests", canManage),
		Owner:    repo.OwnerName,
		RepoName: repo.Name,
		Number:   pull.Number,
		Base:     pull.BaseBranch,
		Head:     pull.HeadBranch,
		PullURL:  pullURL,
		Payload:  payload,
	}))
}

func resolveFiles(files []service.ConflictFile) []view.ResolveFile {
	out := make([]view.ResolveFile, len(files))
	for i, f := range files {
		rf := view.ResolveFile{Path: f.Path, Kind: string(f.Kind), Auto: f.MergedAutomatically}
		switch f.Kind {
		case service.ConflictText:
			rf.Label = "Both modified"
			if len(f.Chunks) == 0 && f.MergedAutomatically {
				rf.AutoChoice = string(service.ChoiceHead) // both sides made the same change
			}
			for _, c := range f.Chunks {
				rf.Chunks = append(rf.Chunks, view.ResolveChunk{Conflict: c.Conflict, Lines: c.Lines, Head: c.Head, Base: c.Other})
			}
		case service.ConflictBinary:
			rf.Label = "Binary, changed in both"
			rf.HeadInfo, rf.BaseInfo = byteSize(f.HeadSize), byteSize(f.BaseSize)
		case service.ConflictMode:
			rf.Label = "File mode differs"
			rf.HeadInfo, rf.BaseInfo = fmt.Sprintf("mode %06o", uint32(f.HeadMode)), fmt.Sprintf("mode %06o", uint32(f.BaseMode))
		case service.ConflictModifyDelete:
			switch {
			case f.MergedAutomatically:
				rf.Label, rf.AutoChoice = "Deleted in both", string(service.ChoiceDelete)
			case f.DeletedOn == "base":
				rf.Label, rf.KeepSide = "Changed in head, deleted in base", string(service.ChoiceHead)
			default:
				rf.Label, rf.KeepSide = "Deleted in head, changed in base", string(service.ChoiceBase)
			}
		}
		out[i] = rf
	}
	return out
}
