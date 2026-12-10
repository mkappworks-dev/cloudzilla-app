package view

import (
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// AdminAccessPoliciesData holds template data for /admin/access-policies.
type AdminAccessPoliciesData struct {
	BasePage
	Confirm   components.ConfirmFactors
	Allowlist IPAllowlistFragData
}

// IPAllowlistFragData is the IP allowlist card's swappable body.
type IPAllowlistFragData struct {
	Rows []IPAllowlistRow
	// ClientIP is the address the server sees for the viewer, after server.trusted_proxies.
	ClientIP      string
	EnabledCount  int
	ClientAllowed bool
}

type IPAllowlistRow struct {
	model.IPAllowlistRule
	CoversClient bool
}
