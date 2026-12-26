package handler

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// MaxSCIMBodyBytes leaves room for a PUT of a group with tens of thousands of members.
const MaxSCIMBodyBytes = 5 << 20

func scimFail(w http.ResponseWriter, r *http.Request, err error) {
	var refused *service.SCIMError
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &refused):
		writeSCIMTypedError(w, refused.Status, refused.Type, refused.Detail)
	case errors.As(err, &tooBig):
		WriteSCIMError(w, http.StatusRequestEntityTooLarge, "The request is over 5 MB.")
	case errors.Is(err, sql.ErrNoRows):
		// Deleted while the request ran.
		WriteSCIMError(w, http.StatusNotFound, "It no longer exists.")
	default:
		slog.Error("scim request", "method", r.Method, "path", r.URL.Path, "error", err)
		WriteSCIMError(w, http.StatusInternalServerError, "The request failed. Try again later.")
	}
}

func scimPage(r *http.Request) (service.SCIMPage, error) {
	q := r.URL.Query()
	p := service.SCIMPage{Filter: q.Get("filter"), StartIndex: 1, Count: -1}
	for name, to := range map[string]*int{"startIndex": &p.StartIndex, "count": &p.Count} {
		v := q.Get(name)
		if v == "" {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			return p, &service.SCIMError{Status: http.StatusBadRequest, Type: "invalidValue", Detail: name + " must be a number."}
		}
		// RFC 7644, section 3.4.2.4: a negative count means 0.
		*to = max(n, 0)
	}
	return p, nil
}

func (h *Handler) SCIMListUsers(w http.ResponseWriter, r *http.Request) {
	p, err := scimPage(r)
	if err != nil {
		scimFail(w, r, err)
		return
	}
	list, err := h.Services.SCIM.ListUsers(r.Context(), p)
	if err != nil {
		scimFail(w, r, err)
		return
	}
	writeSCIM(w, http.StatusOK, list)
}

func (h *Handler) SCIMGetUser(w http.ResponseWriter, r *http.Request) {
	u, err := h.Services.SCIM.GetUser(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		scimFail(w, r, err)
		return
	}
	writeSCIM(w, http.StatusOK, u)
}

func (h *Handler) SCIMCreateUser(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		scimFail(w, r, err)
		return
	}
	u, err := h.Services.SCIM.CreateUser(r.Context(), body)
	if err != nil {
		scimFail(w, r, err)
		return
	}
	w.Header().Set("Location", u.Meta.Location)
	writeSCIM(w, http.StatusCreated, u)
}

func (h *Handler) SCIMReplaceUser(w http.ResponseWriter, r *http.Request) {
	h.scimUpdateUser(w, r, h.Services.SCIM.ReplaceUser)
}

func (h *Handler) SCIMPatchUser(w http.ResponseWriter, r *http.Request) {
	h.scimUpdateUser(w, r, h.Services.SCIM.PatchUser)
}

func (h *Handler) scimUpdateUser(w http.ResponseWriter, r *http.Request, update func(context.Context, string, []byte) (*service.SCIMUserResource, error)) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		scimFail(w, r, err)
		return
	}
	u, err := update(r.Context(), chi.URLParam(r, "id"), body)
	if err != nil {
		scimFail(w, r, err)
		return
	}
	writeSCIM(w, http.StatusOK, u)
}

func (h *Handler) SCIMDeleteUser(w http.ResponseWriter, r *http.Request) {
	if err := h.Services.SCIM.DeleteUser(r.Context(), chi.URLParam(r, "id")); err != nil {
		scimFail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
