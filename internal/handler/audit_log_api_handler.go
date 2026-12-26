package handler

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type auditEntryJSON struct {
	ID        int64            `json:"id"`
	CreatedAt time.Time        `json:"created_at"`
	Actor     auditActorJSON   `json:"actor"`
	Action    string           `json:"action"`
	Target    *auditTargetJSON `json:"target"`
	IPAddress string           `json:"ip_address"`
	UserAgent string           `json:"user_agent"`
	Metadata  map[string]any   `json:"metadata"`
}

type auditActorJSON struct {
	ID   *int64 `json:"id"`
	Name string `json:"name"`
}

type auditTargetJSON struct {
	Type string `json:"type"`
	ID   *int64 `json:"id"`
	Name string `json:"name"`
}

func newAuditEntryJSON(e model.AuditEntry) auditEntryJSON {
	out := auditEntryJSON{
		ID: e.ID, CreatedAt: e.CreatedAt.UTC(), Actor: auditActorJSON{ID: e.ActorID, Name: e.ActorName}, Action: e.Action,
		IPAddress: e.IPAddress, UserAgent: e.UserAgent, Metadata: e.Metadata,
	}
	if out.Metadata == nil {
		out.Metadata = map[string]any{}
	}
	if e.TargetType != "" || e.TargetID != nil || e.TargetName != "" {
		out.Target = &auditTargetJSON{Type: e.TargetType, ID: e.TargetID, Name: e.TargetName}
	}
	return out
}

// Token claims never carry IsSuperadmin, so a token's owner is looked up: one who has been demoted keeps the token but
// can't read the log.
func (h *Handler) mayReadAuditLog(r *http.Request) bool {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		return false
	}
	if !claims.PAT {
		return claims.IsSuperadmin
	}
	if !slices.Contains(claims.Scopes, model.ScopeAuditRead) {
		return false
	}
	st, err := h.Services.User.SessionState(r.Context(), claims.UserID)
	return err == nil && st.IsSuperadmin
}

func (h *Handler) ListAuditLogAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !h.mayReadAuditLog(r) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, http.StatusBadRequest, "malformed query string")
		return
	}
	q, perPage, msg := parseAuditQuery(values)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	entries, err := h.Services.AuditLog.Query(r.Context(), q, perPage+1)
	if err != nil {
		slog.Error("audit log api", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to read the audit log")
		return
	}
	if len(entries) > perPage {
		entries = entries[:perPage]
		cursor := "before"
		if q.After != 0 {
			cursor = "after"
		}
		values.Set(cursor, strconv.FormatInt(entries[perPage-1].ID, 10))
		w.Header().Set("Link", fmt.Sprintf(`<%s?%s>; rel="next"`, r.URL.EscapedPath(), values.Encode()))
	}
	out := make([]auditEntryJSON, len(entries))
	for i, e := range entries {
		out[i] = newAuditEntryJSON(e)
	}
	writeJSON(w, http.StatusOK, out)
}

// Anything it can't read is refused, never ignored: a collector must not take a typo for the whole log.
func parseAuditQuery(values url.Values) (q model.AuditQuery, perPage int, msg string) {
	perPage = defaultPerPage
	positive := func(v string) (int64, bool) {
		n, err := strconv.ParseInt(v, 10, 64)
		return n, err == nil && n > 0
	}
	for name, vs := range values {
		v, ok := vs[0], true
		if len(vs) > 1 {
			return q, 0, "give each parameter once"
		}
		// PostgreSQL text can't hold either.
		if !utf8.ValidString(v) || strings.ContainsRune(v, 0) {
			return q, 0, "a parameter is not valid text"
		}
		want := "a positive integer"
		switch name {
		case "actor":
			q.Actor, ok, want = v, v != "", "a username"
		case "action":
			q.Action, ok, want = v, v != "", "an action"
		case "actor_id":
			q.ActorID, ok = positive(v)
		case "before":
			q.Before, ok = positive(v)
		case "after":
			// 0 starts at the first entry, which no ID precedes.
			if v == "0" {
				q.After = -1
				break
			}
			q.After, ok = positive(v)
		case "per_page":
			var n int64
			n, ok = positive(v)
			perPage = int(min(n, maxPerPage))
		case "since", "until":
			t, err := time.Parse(time.RFC3339, v)
			ok, want = err == nil, "an RFC 3339 time, such as 2026-12-26T14:03:11Z"
			if name == "since" {
				q.Since = t
			} else {
				q.Until = t
			}
		default:
			return q, 0, "unknown parameter: " + name
		}
		if !ok {
			return q, 0, name + " must be " + want
		}
	}
	if q.Before != 0 && q.After != 0 {
		return q, 0, "before and after can't be combined"
	}
	return q, perPage, ""
}
