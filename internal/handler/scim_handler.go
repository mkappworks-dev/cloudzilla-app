package handler

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

const scimContentType = "application/scim+json"

func writeSCIM(w http.ResponseWriter, status int, v any) {
	writeJSONAs(w, status, scimContentType, v)
}

func WriteSCIMError(w http.ResponseWriter, status int, detail string) {
	writeSCIMTypedError(w, status, "", detail)
}

func writeSCIMTypedError(w http.ResponseWriter, status int, scimType, detail string) {
	body := map[string]any{
		"schemas": []string{service.SCIMSchemaError},
		"status":  strconv.Itoa(status),
		"detail":  detail,
	}
	if scimType != "" {
		body["scimType"] = scimType
	}
	writeSCIM(w, status, body)
}

func (h *Handler) SCIMNotFound(w http.ResponseWriter, _ *http.Request) {
	WriteSCIMError(w, http.StatusNotFound, "No such endpoint.")
}

func (h *Handler) SCIMMethodNotAllowed(w http.ResponseWriter, _ *http.Request) {
	WriteSCIMError(w, http.StatusMethodNotAllowed, "This endpoint doesn't take that method.")
}

func (h *Handler) SCIMServiceProviderConfig(w http.ResponseWriter, _ *http.Request) {
	writeSCIM(w, http.StatusOK, h.Services.SCIM.ServiceProviderConfig())
}

func (h *Handler) SCIMResourceTypes(w http.ResponseWriter, _ *http.Request) {
	writeSCIM(w, http.StatusOK, service.SCIMListOf(h.Services.SCIM.ResourceTypes()))
}

func (h *Handler) SCIMResourceType(w http.ResponseWriter, r *http.Request) {
	scimDefinition(w, h.Services.SCIM.ResourceTypes(), chi.URLParam(r, "id"))
}

func (h *Handler) SCIMSchemas(w http.ResponseWriter, _ *http.Request) {
	writeSCIM(w, http.StatusOK, service.SCIMListOf(h.Services.SCIM.Schemas()))
}

func (h *Handler) SCIMSchema(w http.ResponseWriter, r *http.Request) {
	scimDefinition(w, h.Services.SCIM.Schemas(), chi.URLParam(r, "id"))
}

func scimDefinition(w http.ResponseWriter, all []map[string]any, id string) {
	for _, d := range all {
		if d["id"] == id {
			writeSCIM(w, http.StatusOK, d)
			return
		}
	}
	WriteSCIMError(w, http.StatusNotFound, "No such definition.")
}
