package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"html"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

type Handler struct {
	Services *service.Services
	Cfg      *config.Config
}

func New(services *service.Services, cfg *config.Config) *Handler {
	return &Handler{Services: services, Cfg: cfg}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	writeJSONAs(w, status, "application/json", v)
}

func writeJSONAs(w http.ResponseWriter, status int, contentType string, v any) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeFieldError(w http.ResponseWriter, status int, field, msg string) {
	writeJSON(w, status, map[string]string{"error": msg, "field": field})
}

// fetch() sends the media type with ";charset=UTF-8" appended, so only the media type is compared.
func isFormEncoded(r *http.Request) bool {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return mediaType == "application/x-www-form-urlencoded"
}

// Compares only the media type: clients send it in any case and with parameters.
func isJSON(r *http.Request) bool {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return mediaType == "application/json"
}

// Answers 200 because the layout's htmx config skips swaps on 4xx; the form and the data-toast listener tell success from
// error by HX-Retarget.
func renderFormError(w http.ResponseWriter, slot, msg string) {
	writeFormAlert(w, slot, "", msg)
}

func writeFormAlert(w http.ResponseWriter, slot, attr, msg string) {
	w.Header().Set("HX-Retarget", slot)
	w.Header().Set("HX-Reswap", "innerHTML")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<div` + attr + ` class="rounded-md border border-destructive/30 bg-destructive/10 text-destructive text-xs p-3" role="alert">` + html.EscapeString(msg) + `</div>`))
}

func renderFormErrorComponent(w http.ResponseWriter, r *http.Request, slot string, c templ.Component) {
	w.Header().Set("HX-Retarget", slot)
	w.Header().Set("HX-Reswap", "innerHTML")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := c.Render(r.Context(), w); err != nil {
		slog.Error("render form error", "error", err)
	}
}

// For a refusal that isn't about the confirmation: the identity dialog closes and leaves it in the form's own slot.
func renderFormRefusal(w http.ResponseWriter, r *http.Request, status int, slot, msg string) {
	adminmode.Refuse(r.Context(), status)
	writeFormAlert(w, slot, " data-form-refusal", msg)
}

// HTMX gets JSON, which the layout shows as an error toast; a plain text body would only show the HTTP status.
func settingsError(w http.ResponseWriter, r *http.Request, status int, msg string) {
	if r.Header.Get("HX-Request") == "true" {
		writeError(w, status, msg)
		return
	}
	http.Error(w, msg, status)
}

// The form's data-toast stashes the message for the next page only when the response carries HX-Redirect or HX-Refresh.
func redirectAfterSave(w http.ResponseWriter, r *http.Request, to string) {
	if r.Header.Get("HX-Request") == "true" {
		if onlyHashDiffers(r.Header.Get("HX-Current-URL"), to) {
			// htmx's HX-Redirect sets location.href, which the browser treats as a scroll
			// here; the reload keeps the scroll position, so the page stays on the form's section.
			w.Header().Set("HX-Refresh", "true")
		} else {
			w.Header().Set("HX-Redirect", to)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func onlyHashDiffers(current, to string) bool {
	from, err := url.Parse(current)
	if err != nil || current == "" {
		return false
	}
	dest, err := url.Parse(to)
	if err != nil || dest.Fragment == "" {
		return false
	}
	return from.EscapedPath() == dest.EscapedPath() && from.RawQuery == dest.RawQuery
}

const branchMovedMsg = "branch was updated while saving; reload and try again"

// Must be called before the response body — sets an HTTP header.
func toast(w http.ResponseWriter, toastType, message string) {
	triggerToast(w, map[string]string{"type": toastType, "message": message})
}

func toastWithLink(w http.ResponseWriter, message, link, href string) {
	triggerToast(w, map[string]string{"type": "success", "message": message, "link": link, "href": href})
}

func triggerToast(w http.ResponseWriter, detail map[string]string) {
	payload, err := json.Marshal(map[string]any{"toast": detail})
	if err != nil {
		return
	}
	w.Header().Set("HX-Trigger", string(payload))
}

// holdDiffSlot is for a page that shows diffs, which share a slot until render.
func holdDiffSlot(r *http.Request) (held *http.Request, free func()) {
	ctx, free := service.HoldDiffSlot(r.Context())
	return r.WithContext(ctx), free
}

func (h *Handler) render(w http.ResponseWriter, r *http.Request, component templ.Component) {
	// Or a client that reads slowly keeps others waiting.
	service.FreeDiffSlot(r.Context())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := component.Render(r.Context(), w); err != nil {
		slog.Error("render failed", "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}
}

func (h *Handler) setAuthCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.Cfg.Auth.CookieName,
		Value:    token,
		HttpOnly: true,
		Secure:   h.Cfg.Auth.CookieSecure,
		Path:     "/",
		Expires:  time.Now().Add(h.Cfg.Auth.JWTExpiry),
		SameSite: http.SameSiteLaxMode,
	})
}

// Writes the response itself when it returns false.
func (h *Handler) linkLookupOK(w http.ResponseWriter, r *http.Request, err, unusable error, renderInvalid func(http.ResponseWriter, *http.Request), logMsg string) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, unusable):
		renderInvalid(w, r)
	default:
		slog.Error(logMsg, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}
	return false
}

func viewerOf(r *http.Request) *int64 {
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		return &claims.UserID
	}
	return nil
}

// refView answers 500 when the lookup fails: showing less would read as "this doesn't exist".
func (h *Handler) refView(w http.ResponseWriter, r *http.Request, repo *model.Repository) (service.RefView, bool) {
	refs, err := h.Services.RefAccess.View(r.Context(), repo, viewerOf(r))
	if err != nil {
		slog.Error("ref view", "repo_id", repo.ID, "path", r.URL.Path, "error", err)
		if strings.HasPrefix(r.URL.Path, "/api/v1/") || r.Header.Get("HX-Request") == "true" {
			writeError(w, http.StatusInternalServerError, "internal error")
		} else {
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return service.RefView{}, false
	}
	return refs, true
}

// embeddedRefs is refView for a page that shows a little of another repository and leaves it out when the lookup fails.
func (h *Handler) embeddedRefs(ctx context.Context, repo *model.Repository, viewerID *int64) service.RefView {
	refs, err := h.Services.RefAccess.View(ctx, repo, viewerID)
	if err != nil {
		slog.Error("ref view", "repo_id", repo.ID, "error", err)
	}
	return refs
}

// VisiblePull guards every route with a pull request number, so an unused number and a hidden one get the same answer from
// the same place. It leaves a repository that the viewer can't read, and a malformed number, to the route.
func (h *Handler) VisiblePull(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		number, err := strconv.Atoi(chi.URLParam(r, "number"))
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		repo, err := h.Services.Repo.Get(r.Context(), chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
		if err != nil || !h.Services.Repo.CanRead(r.Context(), repo, viewerOf(r)) {
			next.ServeHTTP(w, r)
			return
		}
		switch _, err := h.Services.Pull.Get(r.Context(), repo.OwnerName, repo.Name, number, viewerOf(r)); {
		case err == nil:
			next.ServeHTTP(w, r)
		case !errors.Is(err, sql.ErrNoRows):
			slog.Error("pull lookup failed", "repo_id", repo.ID, "pull_number", number, "error", err)
			h.ServerError(w, r)
		case isAPIRequest(r):
			writeError(w, http.StatusNotFound, "pull request not found")
		default:
			h.NotFound(w, r)
		}
	})
}

// whoSee leaves out the people pull can't be shown to, so a picker never offers them.
func (h *Handler) whoSee(ctx context.Context, pull *model.PullRequest, people []model.Permission) []model.Permission {
	if !pull.Lists.Hidden() {
		return people
	}
	seen := make([]model.Permission, 0, len(people))
	for _, p := range people {
		if sees, err := h.Services.Pull.VisibleTo(ctx, pull, &p.UserID); err != nil {
			slog.Warn("picker: reading the invite list failed; the person is left out", "pull_id", pull.ID, "error", err)
		} else if sees {
			seen = append(seen, p)
		}
	}
	return seen
}

// Must run before anything that would answer an existing repo differently.
func (h *Handler) readableRepoJSON(w http.ResponseWriter, r *http.Request, owner, repoName string) (*model.Repository, bool) {
	var viewerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		viewerID = &claims.UserID
	}
	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil || !h.Services.Repo.CanRead(r.Context(), repo, viewerID) {
		writeError(w, http.StatusNotFound, "repo not found")
		return nil, false
	}
	return repo, true
}

func (h *Handler) writableRepoJSON(w http.ResponseWriter, r *http.Request, owner, repoName string, userID int64) (*model.Repository, bool) {
	return h.permittedRepoJSON(w, r, owner, repoName, userID, h.Services.Repo.CanWrite)
}

func webCommitActor(c middleware.Claims) service.CloseActor {
	return service.CloseActor{UserID: c.UserID, Username: c.Username, Targets: c.Targets}
}

func (h *Handler) contentWritableRepoJSON(w http.ResponseWriter, r *http.Request, owner, repoName string, userID int64) (*model.Repository, bool) {
	repo, ok := h.writableRepoJSON(w, r, owner, repoName, userID)
	if !ok {
		return nil, false
	}
	if err := service.CheckContentWritable(repo); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return nil, false
	}
	return repo, true
}

func (h *Handler) manageableRepoJSON(w http.ResponseWriter, r *http.Request, owner, repoName string, userID int64) (*model.Repository, bool) {
	return h.permittedRepoJSON(w, r, owner, repoName, userID, h.Services.Repo.CanManage)
}

func (h *Handler) permittedRepoJSON(w http.ResponseWriter, r *http.Request, owner, repoName string, userID int64, permitted func(context.Context, *model.Repository, int64) bool) (*model.Repository, bool) {
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return nil, false
	}
	if !permitted(r.Context(), repo, userID) {
		writeError(w, http.StatusForbidden, h.writeRefusal(r.Context(), repo, userID))
		return nil, false
	}
	return repo, true
}

func (h *Handler) writeRefusal(ctx context.Context, repo *model.Repository, userID int64) string {
	if err := h.Services.Contribution.WouldBan(ctx, repo, userID); errors.Is(err, service.ErrBanned) {
		return service.ContributionRefusal(err)
	}
	return "forbidden"
}
