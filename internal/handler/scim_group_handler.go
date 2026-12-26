package handler

import (
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
)

// scimWantsMembers is false for the lookups that Entra makes with excludedAttributes=members.
func scimWantsMembers(r *http.Request) bool {
	has := func(param string) bool {
		return slices.ContainsFunc(strings.Split(r.URL.Query().Get(param), ","), func(a string) bool {
			return strings.EqualFold(strings.TrimSpace(a), "members")
		})
	}
	return !has("excludedAttributes") && (r.URL.Query().Get("attributes") == "" || has("attributes"))
}

func (h *Handler) SCIMListGroups(w http.ResponseWriter, r *http.Request) {
	p, err := scimPage(r)
	if err != nil {
		scimFail(w, r, err)
		return
	}
	list, err := h.Services.SCIM.ListGroups(r.Context(), p, scimWantsMembers(r))
	if err != nil {
		scimFail(w, r, err)
		return
	}
	writeSCIM(w, http.StatusOK, list)
}

func (h *Handler) SCIMGetGroup(w http.ResponseWriter, r *http.Request) {
	g, err := h.Services.SCIM.GetGroup(r.Context(), chi.URLParam(r, "id"), scimWantsMembers(r))
	if err != nil {
		scimFail(w, r, err)
		return
	}
	writeSCIM(w, http.StatusOK, g)
}

func (h *Handler) SCIMCreateGroup(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		scimFail(w, r, err)
		return
	}
	g, err := h.Services.SCIM.CreateGroup(r.Context(), body)
	if err != nil {
		scimFail(w, r, err)
		return
	}
	w.Header().Set("Location", g.Meta.Location)
	writeSCIM(w, http.StatusCreated, g)
}

func (h *Handler) SCIMReplaceGroup(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		scimFail(w, r, err)
		return
	}
	g, err := h.Services.SCIM.ReplaceGroup(r.Context(), chi.URLParam(r, "id"), body)
	if err != nil {
		scimFail(w, r, err)
		return
	}
	writeSCIM(w, http.StatusOK, g)
}

// SCIMPatchGroup answers without a body, as Entra expects: the group may have thousands of members.
func (h *Handler) SCIMPatchGroup(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		scimFail(w, r, err)
		return
	}
	if err := h.Services.SCIM.PatchGroup(r.Context(), chi.URLParam(r, "id"), body); err != nil {
		scimFail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) SCIMDeleteGroup(w http.ResponseWriter, r *http.Request) {
	if err := h.Services.SCIM.DeleteGroup(r.Context(), chi.URLParam(r, "id")); err != nil {
		scimFail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
