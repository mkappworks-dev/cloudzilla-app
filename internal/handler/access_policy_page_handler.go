package handler

import (
	"context"
	"log/slog"
	"net/http"
	"net/netip"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// PageAdminAccessPolicies renders GET /admin/access-policies.
func (h *Handler) PageAdminAccessPolicies(w http.ResponseWriter, r *http.Request) {
	claims, _ := middleware.ClaimsFromContext(r.Context())
	frag, err := h.ipAllowlistFrag(r.Context(), r)
	if err != nil {
		slog.Error("admin access policies: list failed", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	h.render(w, r, pages.AdminAccessPolicies(view.AdminAccessPoliciesData{
		BasePage:  basePage(r, h.Services),
		Confirm:   h.confirmFactors(r, claims.UserID),
		Allowlist: frag,
	}))
}

func (h *Handler) ipAllowlistFrag(ctx context.Context, r *http.Request) (view.IPAllowlistFragData, error) {
	rules, err := h.Services.IPAllowlist.List(ctx)
	if err != nil {
		return view.IPAllowlistFragData{}, err
	}
	client, _ := netip.ParseAddr(middleware.RemoteIP(r))
	client = client.Unmap()
	data := view.IPAllowlistFragData{ClientIP: middleware.RemoteIP(r)}
	if client.IsValid() {
		data.ClientIP = client.String()
	}
	for _, rule := range rules {
		row := view.IPAllowlistRow{IPAllowlistRule: rule}
		if p, err := netip.ParsePrefix(rule.CIDR); err == nil && client.IsValid() {
			row.CoversClient = p.Contains(client)
		}
		if rule.Enabled {
			data.EnabledCount++
			data.ClientAllowed = data.ClientAllowed || row.CoversClient
		}
		data.Rows = append(data.Rows, row)
	}
	return data, nil
}
