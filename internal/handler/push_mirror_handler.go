package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

// pushMirrorJSON never carries the token, only whether one is stored.
type pushMirrorJSON struct {
	ID                  int64      `json:"id"`
	RemoteURL           string     `json:"remote_url"`
	AuthUsername        string     `json:"auth_username"`
	HasToken            bool       `json:"has_token"`
	KeepDivergentRefs   bool       `json:"keep_divergent_refs"`
	SyncOnPush          bool       `json:"sync_on_push"`
	Interval            string     `json:"interval"`
	NextSyncAt          time.Time  `json:"next_sync_at"`
	LastSyncAt          *time.Time `json:"last_sync_at"`
	LastSuccessAt       *time.Time `json:"last_success_at"`
	LastError           string     `json:"last_error"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
}

func pushMirrorResponse(m *model.PushMirror) pushMirrorJSON {
	return pushMirrorJSON{
		ID: m.ID, RemoteURL: m.RemoteURL, AuthUsername: m.AuthUsername, HasToken: m.AuthTokenEnc != nil,
		KeepDivergentRefs: m.KeepDivergentRefs, SyncOnPush: m.SyncOnPush, Interval: m.Interval.String(),
		NextSyncAt: m.NextSyncAt, LastSyncAt: m.LastSyncAt, LastSuccessAt: m.LastSuccessAt, LastError: m.LastError,
		ConsecutiveFailures: m.ConsecutiveFailures,
	}
}

type pushMirrorRequest struct {
	RemoteURL         *string `json:"remote_url"`
	AuthUsername      *string `json:"auth_username"`
	AuthToken         *string `json:"auth_token"`
	ClearToken        bool    `json:"clear_token"`
	KeepDivergentRefs *bool   `json:"keep_divergent_refs"`
	SyncOnPush        *bool   `json:"sync_on_push"`
	Interval          *string `json:"interval"`
}

// pushMirrorRepo is the manageable repo the request names, or false once it has answered.
func (h *Handler) pushMirrorRepo(w http.ResponseWriter, r *http.Request) (*model.Repository, middleware.Claims, bool) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return nil, claims, false
	}
	repo, ok := h.manageableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), claims.UserID)
	return repo, claims, ok
}

// decodePushMirrorRequest reads JSON, or the settings form, whose unticked
// checkboxes are absent rather than false.
func decodePushMirrorRequest(w http.ResponseWriter, r *http.Request) (pushMirrorRequest, bool) {
	var req pushMirrorRequest
	if isJSON(r) {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return req, false
		}
		return req, true
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return req, false
	}
	for field, dst := range map[string]**string{"remote_url": &req.RemoteURL, "auth_username": &req.AuthUsername, "auth_token": &req.AuthToken, "interval": &req.Interval} {
		if r.PostForm.Has(field) {
			v := r.PostForm.Get(field)
			*dst = &v
		}
	}
	req.ClearToken = r.PostForm.Get("clear_token") != ""
	keep, onPush := r.PostForm.Get("keep_divergent_refs") != "", r.PostForm.Get("sync_on_push") != ""
	req.KeepDivergentRefs, req.SyncOnPush = &keep, &onPush
	return req, true
}

func (req pushMirrorRequest) interval() (time.Duration, error) {
	if req.Interval == nil || *req.Interval == "" {
		return 0, nil
	}
	return time.ParseDuration(*req.Interval)
}

// pushMirrorFormError answers a dialog form: an HTMX request puts the message in the dialog, which stays open.
func pushMirrorFormError(w http.ResponseWriter, r *http.Request, slot, msg string) {
	if r.Header.Get("HX-Request") == "true" {
		renderFormError(w, slot, msg)
		return
	}
	writeError(w, http.StatusUnprocessableEntity, msg)
}

func isPushMirrorInputError(err error) bool {
	var urlErr *service.PushMirrorURLError
	return errors.As(err, &urlErr) || errors.Is(err, service.ErrImportURL) || errors.Is(err, service.ErrImportURLUserinfo) ||
		errors.Is(err, service.ErrImportCredentials) || errors.Is(err, service.ErrMirrorInterval) ||
		errors.Is(err, service.ErrMirrorNoSecretKey) || errors.Is(err, service.ErrPushMirrorLimit)
}

func (h *Handler) ListPushMirrors(w http.ResponseWriter, r *http.Request) {
	repo, _, ok := h.pushMirrorRepo(w, r)
	if !ok {
		return
	}
	mirrors, err := h.Services.PushMirror.List(r.Context(), repo.ID)
	if err != nil {
		slog.Error("list push mirrors failed", "repo_id", repo.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	out := make([]pushMirrorJSON, len(mirrors))
	for i := range mirrors {
		out[i] = pushMirrorResponse(&mirrors[i])
	}
	writeJSON(w, http.StatusOK, out)
}

const pushMirrorAddError = "#push-mirror-add-dialog-error"

func (h *Handler) CreatePushMirror(w http.ResponseWriter, r *http.Request) {
	repo, claims, ok := h.pushMirrorRepo(w, r)
	if !ok {
		return
	}
	if !h.Services.PushMirror.Enabled() {
		writeError(w, http.StatusConflict, "Mirroring is turned off on this instance.")
		return
	}
	req, ok := decodePushMirrorRequest(w, r)
	if !ok {
		return
	}
	if req.RemoteURL == nil {
		pushMirrorFormError(w, r, pushMirrorAddError, "remote_url is required")
		return
	}
	interval, err := req.interval()
	if err != nil {
		pushMirrorFormError(w, r, pushMirrorAddError, `interval must be a duration such as "8h"`)
		return
	}
	in := service.PushMirrorInput{RemoteURL: *req.RemoteURL, Interval: interval, SyncOnPush: true}
	if req.AuthUsername != nil {
		in.AuthUsername = *req.AuthUsername
	}
	if req.AuthToken != nil {
		in.AuthToken = *req.AuthToken
	}
	if req.KeepDivergentRefs != nil {
		in.KeepDivergentRefs = *req.KeepDivergentRefs
	}
	if req.SyncOnPush != nil {
		in.SyncOnPush = *req.SyncOnPush
	}
	m, err := h.Services.PushMirror.Create(r.Context(), repo.ID, claims.UserID, in)
	switch {
	case isPushMirrorInputError(err):
		pushMirrorFormError(w, r, pushMirrorAddError, err.Error())
		return
	case err != nil:
		slog.Error("create push mirror failed", "repo_id", repo.ID, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "could not save the push mirror")
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionPushMirrorCreate,
		model.AuditTargetRepo, repo.ID, repo.OwnerName+"/"+repo.Name, map[string]any{"push_mirror_id": m.ID, "remote_url": m.RemoteURL})
	if r.Header.Get("HX-Request") == "true" {
		redirectToRepoSettings(w, r, repo.OwnerName, repo.Name)
		return
	}
	writeJSON(w, http.StatusCreated, pushMirrorResponse(m))
}

// pushMirrorID is the {id} of the request, or false once it has answered.
func pushMirrorID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "push mirror not found")
		return 0, false
	}
	return id, true
}

func (h *Handler) UpdatePushMirror(w http.ResponseWriter, r *http.Request) {
	repo, claims, ok := h.pushMirrorRepo(w, r)
	if !ok {
		return
	}
	id, ok := pushMirrorID(w, r)
	if !ok {
		return
	}
	req, ok := decodePushMirrorRequest(w, r)
	if !ok {
		return
	}
	slot := "#push-mirror-edit-" + strconv.FormatInt(id, 10) + "-error"
	update := service.PushMirrorUpdate{RemoteURL: req.RemoteURL, AuthUsername: req.AuthUsername, AuthToken: req.AuthToken,
		ClearToken: req.ClearToken, KeepDivergentRefs: req.KeepDivergentRefs, SyncOnPush: req.SyncOnPush}
	if req.Interval != nil {
		d, err := time.ParseDuration(*req.Interval)
		if err != nil {
			pushMirrorFormError(w, r, slot, `interval must be a duration such as "8h"`)
			return
		}
		update.Interval = &d
	}
	m, changed, err := h.Services.PushMirror.Update(r.Context(), repo.ID, id, update)
	switch {
	case errors.Is(err, service.ErrPushMirrorNotFound):
		writeError(w, http.StatusNotFound, "push mirror not found")
		return
	case isPushMirrorInputError(err):
		pushMirrorFormError(w, r, slot, err.Error())
		return
	case err != nil:
		slog.Error("update push mirror failed", "repo_id", repo.ID, "push_mirror_id", id, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "could not save the push mirror")
		return
	}
	if len(changed) > 0 {
		h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionPushMirrorUpdate,
			model.AuditTargetRepo, repo.ID, repo.OwnerName+"/"+repo.Name,
			map[string]any{"push_mirror_id": m.ID, "fields": changed, "remote_url": m.RemoteURL})
	}
	if r.Header.Get("HX-Request") == "true" {
		redirectToRepoSettings(w, r, repo.OwnerName, repo.Name)
		return
	}
	writeJSON(w, http.StatusOK, pushMirrorResponse(m))
}

func (h *Handler) DeletePushMirror(w http.ResponseWriter, r *http.Request) {
	repo, claims, ok := h.pushMirrorRepo(w, r)
	if !ok {
		return
	}
	id, ok := pushMirrorID(w, r)
	if !ok {
		return
	}
	err := h.Services.PushMirror.Delete(r.Context(), repo.ID, id)
	if errors.Is(err, service.ErrPushMirrorNotFound) {
		writeError(w, http.StatusNotFound, "push mirror not found")
		return
	}
	if err != nil {
		slog.Error("delete push mirror failed", "repo_id", repo.ID, "push_mirror_id", id, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "could not remove the push mirror")
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionPushMirrorDelete,
		model.AuditTargetRepo, repo.ID, repo.OwnerName+"/"+repo.Name, map[string]any{"push_mirror_id": id})
	if r.Header.Get("HX-Request") == "true" {
		redirectToRepoSettings(w, r, repo.OwnerName, repo.Name)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// SyncPushMirror queues a sync of one push mirror now.
func (h *Handler) SyncPushMirror(w http.ResponseWriter, r *http.Request) {
	repo, _, ok := h.pushMirrorRepo(w, r)
	if !ok {
		return
	}
	id, ok := pushMirrorID(w, r)
	if !ok {
		return
	}
	if !h.Services.PushMirror.Enabled() {
		writeError(w, http.StatusConflict, "Mirroring is turned off on this instance.")
		return
	}
	err := h.Services.PushMirror.SyncNow(r.Context(), repo.ID, id)
	if errors.Is(err, service.ErrPushMirrorNotFound) {
		writeError(w, http.StatusNotFound, "push mirror not found")
		return
	}
	if err != nil {
		slog.Error("push mirror sync now failed", "repo_id", repo.ID, "push_mirror_id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "could not queue the sync")
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		toast(w, "success", "Sync queued. It starts within a few seconds.")
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}

// pushMirrorSettings is nil unless the viewer can manage repo.
func (h *Handler) pushMirrorSettings(ctx context.Context, repo *model.Repository, canManage bool) *view.PushMirrorSettings {
	if !canManage {
		return nil
	}
	mirrors, err := h.Services.PushMirror.List(ctx, repo.ID)
	if err != nil {
		slog.Warn("settings: load push mirrors failed", "repo_id", repo.ID, "error", err)
		return nil
	}
	api := "/api/repos/" + repo.OwnerName + "/" + repo.Name + "/push-mirrors"
	choices := h.Services.PushMirror.IntervalChoices()
	s := &view.PushMirrorSettings{APIURL: api, Limit: service.MaxPushMirrorsPerRepo, Disabled: !h.Services.PushMirror.Enabled()}
	for _, c := range choices {
		s.Intervals = append(s.Intervals, view.IntervalOption{Value: c.Value, Label: c.Label, Selected: c.Default})
	}
	for i := range mirrors {
		s.Mirrors = append(s.Mirrors, pushMirrorRow(&mirrors[i], api, choices))
	}
	return s
}

func pushMirrorRow(m *model.PushMirror, api string, choices []service.MirrorIntervalChoice) view.PushMirrorRow {
	id := strconv.FormatInt(m.ID, 10)
	row := view.PushMirrorRow{
		ID: id, RemoteURL: m.RemoteURL, RemoteLabel: view.MirrorRemoteLabel(m.RemoteURL), AuthUsername: m.AuthUsername,
		HasToken: m.AuthTokenEnc != nil, KeepDivergentRefs: m.KeepDivergentRefs, SyncOnPush: m.SyncOnPush,
		IntervalLabel: service.FormatMirrorInterval(m.Interval), LastSynced: "never", NextSync: view.In(m.NextSyncAt),
		Failing: m.ConsecutiveFailures > 0, Synced: m.LastSuccessAt != nil, URL: api + "/" + id, SyncURL: api + "/" + id + "/sync",
	}
	if m.LastSyncAt != nil {
		row.LastSynced = view.Ago(*m.LastSyncAt)
	}
	if row.Failing {
		row.Error = m.LastError
	} else {
		row.Note = m.LastError
	}
	current := m.Interval.String()
	for _, c := range choices {
		row.Intervals = append(row.Intervals, view.IntervalOption{Value: c.Value, Label: c.Label, Selected: c.Value == current})
	}
	if !slices.ContainsFunc(row.Intervals, func(o view.IntervalOption) bool { return o.Selected }) {
		row.Intervals = append([]view.IntervalOption{{Value: current, Label: row.IntervalLabel, Selected: true}}, row.Intervals...)
	}
	return row
}
