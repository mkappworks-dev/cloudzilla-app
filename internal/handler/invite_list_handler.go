package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

type inviteListJSON struct {
	ID        int64              `json:"id"`
	CanManage bool               `json:"can_manage"`
	Branches  []listedBranchJSON `json:"branches"`
	Members   []listedPersonJSON `json:"members"`
}

type listedBranchJSON struct {
	Name  string `json:"name"`
	Pulls []int  `json:"pulls"`
}

type listedPersonJSON struct {
	Username  string `json:"username"`
	Creator   bool   `json:"creator"`
	InvitedBy string `json:"invited_by,omitempty"`
	HasAccess bool   `json:"has_access"`
}

func inviteListAnswer(d *service.InviteListDetail) inviteListJSON {
	out := inviteListJSON{ID: d.ID, CanManage: d.Manages, Branches: []listedBranchJSON{}, Members: []listedPersonJSON{}}
	for _, b := range d.Branches {
		out.Branches = append(out.Branches, listedBranchJSON{Name: b.Name, Pulls: append([]int{}, b.Pulls...)})
	}
	for _, p := range d.People {
		out.Members = append(out.Members, listedPersonJSON{Username: p.Username, Creator: p.Creator, InvitedBy: p.InvitedBy, HasAccess: !p.Asleep})
	}
	return out
}

func (h *Handler) inviteListError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, service.ErrInviteListNotFound), errors.Is(err, service.ErrRefNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, service.ErrNotListManager), errors.Is(err, service.ErrNotYourBranch), errors.Is(err, service.ErrRepoMirror), errors.Is(err, service.ErrRepoArchived):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, service.ErrCannotInvite), errors.Is(err, service.ErrForkPullOpen), errors.Is(err, service.ErrBranchIsPrivate), errors.Is(err, service.ErrNothingToReveal), service.IsRuleRefusal(err):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		slog.Error("invite list", "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func (h *Handler) inviteListRequest(w http.ResponseWriter, r *http.Request) (repo *model.Repository, claims middleware.Claims, id int64, ok bool) {
	claims, ok = middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return nil, claims, 0, false
	}
	repo, ok = h.readableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return nil, claims, 0, false
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		h.inviteListError(w, r, service.ErrInviteListNotFound)
		return nil, claims, 0, false
	}
	return repo, claims, id, true
}

func (h *Handler) ListInviteLists(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return
	}
	lists, err := h.Services.InviteList.List(r.Context(), repo, claims.UserID)
	if err != nil {
		h.inviteListError(w, r, err)
		return
	}
	out := make([]inviteListJSON, len(lists))
	for i := range lists {
		out[i] = inviteListAnswer(&lists[i])
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) GetInviteList(w http.ResponseWriter, r *http.Request) {
	repo, claims, id, ok := h.inviteListRequest(w, r)
	if !ok {
		return
	}
	h.answerInviteList(w, r, repo, claims.UserID, id, false)
}

func (h *Handler) answerInviteList(w http.ResponseWriter, r *http.Request, repo *model.Repository, viewerID, id int64, changed bool) {
	d, err := h.Services.InviteList.Get(r.Context(), repo, viewerID, id)
	if err != nil {
		h.inviteListError(w, r, err)
		return
	}
	if r.Header.Get("HX-Request") != "true" {
		writeJSON(w, http.StatusOK, inviteListAnswer(d))
		return
	}
	names := make([]string, len(d.People))
	for i, p := range d.People {
		names[i] = p.Username
	}
	h.render(w, h.withAvatars(r, names...), fragments.InviteList(view.InviteListData{
		Owner: repo.OwnerName, RepoName: repo.Name, List: *d, Changed: changed,
	}))
}

func (h *Handler) InviteToList(w http.ResponseWriter, r *http.Request) {
	repo, claims, id, ok := h.inviteListRequest(w, r)
	if !ok {
		return
	}
	username := unescapeRouted(r, chi.URLParam(r, "username"))
	if err := h.Services.InviteList.Invite(r.Context(), repo, claims.UserID, id, username); err != nil {
		if errors.Is(err, service.ErrCannotInvite) && r.Header.Get("HX-Request") == "true" {
			renderFormError(w, "#invite-error", "Nobody with that username can read this repository.")
			return
		}
		h.inviteListError(w, r, err)
		return
	}
	h.answerInviteList(w, r, repo, claims.UserID, id, true)
}

func (h *Handler) RemoveFromList(w http.ResponseWriter, r *http.Request) {
	repo, claims, id, ok := h.inviteListRequest(w, r)
	if !ok {
		return
	}
	username := unescapeRouted(r, chi.URLParam(r, "username"))
	if err := h.Services.InviteList.Uninvite(r.Context(), repo, claims.UserID, id, username); err != nil {
		h.inviteListError(w, r, err)
		return
	}
	h.answerInviteList(w, r, repo, claims.UserID, id, true)
}

func (h *Handler) MakeListVisible(w http.ResponseWriter, r *http.Request) {
	repo, claims, id, ok := h.inviteListRequest(w, r)
	if !ok {
		return
	}
	branches, err := h.Services.InviteList.MakeVisible(r.Context(), repo, claims.UserID, id)
	if err != nil {
		h.inviteListError(w, r, err)
		return
	}
	for _, name := range branches {
		h.dispatchRefEvent(r.Context(), repo, claims.Username, "create", plumbing.NewBranchReferenceName(name), "")
	}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Refresh", "true")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"branches": append([]string{}, branches...)})
}

func (h *Handler) RevealPull(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull request number")
		return
	}
	pr, err := h.Services.Pull.Get(r.Context(), repo.OwnerName, repo.Name, number, viewerOf(r))
	if err != nil {
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	}
	if err := h.Services.InviteList.Reveal(r.Context(), repo, claims.UserID, pr); err != nil {
		h.inviteListError(w, r, err)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Refresh", "true")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if pr, err = h.Services.Pull.Get(r.Context(), repo.OwnerName, repo.Name, number, viewerOf(r)); err != nil {
		h.inviteListError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pr)
}

func (h *Handler) MakeBranchPrivate(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.contentWritableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), claims.UserID)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	name := r.FormValue("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	id, err := h.Services.InviteList.MakePrivate(r.Context(), refs, repo, claims.UserID, name)
	if err != nil {
		h.inviteListError(w, r, err)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Refresh", "true")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	h.answerInviteList(w, r, repo, claims.UserID, id, true)
}

// PageMakePrivate is the dialog that says what goes with the branch.
func (h *Handler) PageMakePrivate(w http.ResponseWriter, r *http.Request) {
	repo, ok := h.readableRepoPage(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return
	}
	viewer := viewerOf(r)
	if viewer == nil {
		h.NotFound(w, r)
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	plan, err := h.Services.InviteList.PlanPrivate(r.Context(), refs, repo, *viewer, r.URL.Query().Get("name"))
	if err != nil {
		h.inviteListError(w, r, err)
		return
	}
	h.render(w, r, fragments.MakePrivate(view.MakePrivateData{Owner: repo.OwnerName, RepoName: repo.Name, Plan: *plan}))
}
