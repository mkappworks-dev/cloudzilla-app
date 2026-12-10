package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

// ipAllowlistConfirmSlot is the page's hidden error slot; the identity dialog
// moves a refused confirmation's message from it into the dialog.
const ipAllowlistConfirmSlot = "#ip-allowlist-confirm-error"

// AddIPAllowlistRule handles POST /api/admin/ip-allowlist.
func (h *Handler) AddIPAllowlistRule(w http.ResponseWriter, r *http.Request) {
	cidr, label := r.FormValue("cidr"), r.FormValue("label")
	// Checked before the confirmation, so a typo doesn't spend an attempt.
	if _, err := service.ParseAllowlistRule(cidr); err != nil {
		writeError(w, http.StatusUnprocessableEntity, ipAllowlistErrorMessage(err, ""))
		return
	}
	h.changeIPAllowlist(w, r, model.AuditActionAdminIPAllowlistAdd, func(requester netip.Addr) (*model.IPAllowlistRule, error) {
		return h.Services.IPAllowlist.Add(r.Context(), cidr, label, requester)
	})
}

// EnableIPAllowlistRule handles POST /api/admin/ip-allowlist/{id}/enable.
func (h *Handler) EnableIPAllowlistRule(w http.ResponseWriter, r *http.Request) {
	h.setIPAllowlistRuleEnabled(w, r, true)
}

// DisableIPAllowlistRule handles POST /api/admin/ip-allowlist/{id}/disable.
func (h *Handler) DisableIPAllowlistRule(w http.ResponseWriter, r *http.Request) {
	h.setIPAllowlistRuleEnabled(w, r, false)
}

func (h *Handler) setIPAllowlistRuleEnabled(w http.ResponseWriter, r *http.Request, enabled bool) {
	id, ok := ipAllowlistRuleID(w, r)
	if !ok {
		return
	}
	action := model.AuditActionAdminIPAllowlistDisable
	if enabled {
		action = model.AuditActionAdminIPAllowlistEnable
	}
	h.changeIPAllowlist(w, r, action, func(requester netip.Addr) (*model.IPAllowlistRule, error) {
		return h.Services.IPAllowlist.SetEnabled(r.Context(), id, enabled, requester)
	})
}

// DeleteIPAllowlistRule handles POST /api/admin/ip-allowlist/{id}/delete.
func (h *Handler) DeleteIPAllowlistRule(w http.ResponseWriter, r *http.Request) {
	id, ok := ipAllowlistRuleID(w, r)
	if !ok {
		return
	}
	h.changeIPAllowlist(w, r, model.AuditActionAdminIPAllowlistDelete, func(requester netip.Addr) (*model.IPAllowlistRule, error) {
		return h.Services.IPAllowlist.Delete(r.Context(), id, requester)
	})
}

func ipAllowlistRuleID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "No such rule.")
		return 0, false
	}
	return id, true
}

// changeIPAllowlist confirms the requester, applies change with their address
// as the one it may not block, and records it.
func (h *Handler) changeIPAllowlist(w http.ResponseWriter, r *http.Request, action string,
	change func(requester netip.Addr) (*model.IPAllowlistRule, error)) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	requester, err := netip.ParseAddr(middleware.RemoteIP(r))
	if err != nil {
		// The zero Addr would skip the self-lockout check.
		writeError(w, http.StatusBadRequest, "Couldn't tell which address this request came from.")
		return
	}
	if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), ipAllowlistConfirmSlot) {
		return
	}
	rule, err := change(requester)
	if err != nil {
		status := http.StatusConflict
		switch {
		case errors.Is(err, service.ErrAllowlistRuleNotFound):
			status = http.StatusNotFound
		case errors.Is(err, service.ErrInvalidAllowlistRule), errors.Is(err, service.ErrAllowlistAllAddresses),
			errors.Is(err, service.ErrAllowlistLabelTooLong):
			status = http.StatusUnprocessableEntity
		case errors.Is(err, service.ErrAllowlistDuplicate), errors.Is(err, service.ErrAllowlistBlocksRequest):
		default:
			slog.Error("ip allowlist change", "action", action, "error", err)
			writeError(w, http.StatusInternalServerError, "Couldn't change the IP allowlist.")
			return
		}
		writeError(w, status, ipAllowlistErrorMessage(err, requester.Unmap().String()))
		return
	}
	// Synchronous, as for other instance-wide security settings: the change has already happened, so a failed
	// write is logged rather than undone.
	if err := h.Services.AuditLog.RecordNow(r.Context(), r, claims.UserID, claims.Username, action,
		model.AuditTargetIPAllowlistRule, rule.ID, rule.CIDR, map[string]any{"label": rule.Label}); err != nil {
		slog.Error("audit ip allowlist change", "action", action, "rule_id", rule.ID, "error", err)
	}
	if r.Header.Get("HX-Request") != "true" {
		http.Redirect(w, r, "/admin/access-policies", http.StatusSeeOther)
		return
	}
	frag, err := h.ipAllowlistFrag(r.Context(), r)
	if err != nil {
		slog.Error("ip allowlist: list after change", "error", err)
		w.Header().Set("HX-Refresh", "true")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	h.render(w, r, fragments.IPAllowlist(frag))
}

func ipAllowlistErrorMessage(err error, requester string) string {
	switch {
	case errors.Is(err, service.ErrAllowlistBlocksRequest):
		return "Refused: this change would block your own address, " + requester +
			". Add or enable a rule that covers it first."
	case errors.Is(err, service.ErrAllowlistRuleNotFound):
		return "No such rule."
	case errors.Is(err, service.ErrInvalidAllowlistRule):
		return "Enter an IP address or a CIDR range, such as 203.0.113.0/24 or 2001:db8::/32."
	case errors.Is(err, service.ErrAllowlistAllAddresses):
		return "A /0 range would let every address in. To turn the allowlist off, disable its rules."
	case errors.Is(err, service.ErrAllowlistLabelTooLong):
		return "The label is too long."
	case errors.Is(err, service.ErrAllowlistDuplicate):
		return "That range is already in the list."
	}
	return "Couldn't change the IP allowlist."
}
