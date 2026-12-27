package handler

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

const (
	recheckNoticeFor = 24 * time.Hour
	requiredLabel    = "Required: "
)

func (h *Handler) PageSecretRules(w http.ResponseWriter, r *http.Request) {
	repo, refs, _, ok := h.securityRepo(w, r)
	if !ok {
		return
	}
	rules, err := h.repoSecretRules(r.Context(), repo, refs, true)
	if err != nil {
		slog.Error("secret rules: load failed", "repo_id", repo.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	h.render(w, r, pages.SecretRulesPage(view.SecretRulesPageData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "security", h.canManageRepo(r, repo)),
		Owner:    repo.OwnerName, RepoName: repo.Name, Rules: *rules,
	}))
}

// Nil on a failure, so that the rest of the settings page still opens.
func (h *Handler) secretRuleSettings(ctx context.Context, repo *model.Repository, viewerID *int64) *view.SecretRulesData {
	refs, err := h.Services.RefAccess.View(ctx, repo, viewerID)
	var rules *view.SecretRulesData
	if err == nil {
		rules, err = h.repoSecretRules(ctx, repo, refs, false)
	}
	if err != nil {
		slog.Error("repo settings: load secret rules", "repo_id", repo.ID, "error", err)
		return nil
	}
	return rules
}

func (h *Handler) repoSecretRules(ctx context.Context, repo *model.Repository, refs service.RefView, readOnly bool) (*view.SecretRulesData, error) {
	settings, err := h.Services.SecretRule.Settings(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	counts, err := h.Services.SecretAlert.OpenCountByType(ctx, refs)
	if err != nil {
		return nil, err
	}
	recheck, err := h.Services.SecretScan.RecheckState(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	base := "/" + repo.OwnerName + "/" + repo.Name
	data := &view.SecretRulesData{
		ActionURL:         base + "/settings/secret-scanning",
		SecurityURL:       base + "/security/secrets",
		ReadOnly:          readOnly,
		PushProtection:    h.Cfg.SecretScanning.PushProtection,
		Rechecking:        recheck.Pending && !readOnly,
		RecheckText:       "Alerts that no longer match are closed. You can leave this page.",
		UsesInstancePaths: settings.UsesInstancePaths,
	}
	if !readOnly && recheck.FinishedAt != nil && time.Since(*recheck.FinishedAt) < recheckNoticeFor {
		data.RecheckClosed = recheck.Closed
	}
	data.AlertPaths, data.OffPaths = secretGlobs(settings.OwnPaths)
	data.InstanceAlertPaths, data.InstanceOffPaths = secretGlobs(settings.InstancePaths)
	if readOnly && settings.UsesInstancePaths {
		data.AlertPaths = append(data.InstanceAlertPaths, data.AlertPaths...)
		data.OffPaths = append(data.InstanceOffPaths, data.OffPaths...)
	}

	row := func(rule service.SecretRule, r view.SecretRuleRow) {
		r.OpenAlerts = counts[rule.Key]
		r.AlertsURL = securityListURL(data.SecurityURL, model.SecretAlertOpen, rule.Key, 1)
		if rule.Required() {
			r.Badge = "Required by the instance admin"
		}
		if readOnly || rule.Floor == secretscan.Block {
			r.ModeText = view.SecretModeLabel(rule.Mode)
		} else {
			r.Name = secretModeField + rule.Key
			r.ModeOptions = repoModeOptions(rule)
		}
		data.Rules = append(data.Rules, r)
	}
	eachBuiltinRule(settings, row)
	for _, rule := range settings.Rules {
		switch {
		case rule.Custom == nil:
		case rule.Custom.RepoID == service.InstanceSecretRules:
			row(rule, view.SecretRuleRow{Label: rule.Custom.Name, Matches: rule.Custom.Description, Badge: "Instance rule"})
		case readOnly:
			row(rule, view.SecretRuleRow{Label: rule.Custom.Name, Matches: rule.Custom.Description,
				Expression: rule.Custom.Expression, Badge: "Custom rule"})
		}
	}
	data.Rules = append(data.Rules, cloudzillaTokenRow())
	if !readOnly {
		data.CustomRules = customRuleRows(settings, repo.ID)
		data.MaxCustomRules = service.MaxRepoSecretRules
		for i, r := range data.CustomRules {
			typeID := secretscan.CustomPrefix + r.Form.ID
			data.CustomRules[i].OpenAlerts = counts[typeID]
			data.CustomRules[i].AlertsURL = securityListURL(data.SecurityURL, model.SecretAlertOpen, typeID, 1)
		}
	}
	return data, nil
}

func (h *Handler) PageAdminSecretScanning(w http.ResponseWriter, r *http.Request) {
	rules, err := h.instanceSecretRules(r.Context())
	if err != nil {
		slog.Error("admin secret scanning: load failed", "error", err)
		h.ServerError(w, r)
		return
	}
	h.render(w, r, pages.AdminSecretScanning(view.AdminSecretScanningData{BasePage: basePage(r, h.Services), Rules: *rules}))
}

func (h *Handler) instanceSecretRules(ctx context.Context) (*view.SecretRulesData, error) {
	settings, err := h.Services.SecretRule.Settings(ctx, service.InstanceSecretRules)
	if err != nil {
		return nil, err
	}
	checked, total, err := h.Services.SecretScan.RecheckProgress(ctx)
	if err != nil {
		return nil, err
	}
	data := &view.SecretRulesData{
		Instance:       true,
		ActionURL:      adminSecretScanningURL,
		PushProtection: h.Cfg.SecretScanning.PushProtection,
		Rechecking:     checked < total,
		RecheckText: fmt.Sprintf("%d of %s checked. Alerts that no longer match are closed.",
			checked, components.Count(total, "repository", "repositories")),
	}
	data.AlertPaths, data.OffPaths = secretGlobs(settings.OwnPaths)
	eachBuiltinRule(settings, func(rule service.SecretRule, r view.SecretRuleRow) {
		r.Name = secretModeField + rule.Key
		r.ModeOptions = instanceModeOptions(rule.Mode, rule.Required())
		data.Rules = append(data.Rules, r)
	})
	data.Rules = append(data.Rules, cloudzillaTokenRow())
	data.CustomRules = customRuleRows(settings, service.InstanceSecretRules)
	data.MaxCustomRules = service.MaxGlobalSecretRules
	return data, nil
}

func customRuleRows(settings *service.SecretRuleSettings, repoID int64) []view.SecretCustomRuleRow {
	var rows []view.SecretCustomRuleRow
	for _, r := range settings.OwnRules(repoID) {
		mode, label := r.Mode.String(), view.SecretModeLabel(r.Mode)
		if r.Required() {
			mode, label = requirePrefix+mode, requiredLabel+label
		}
		form := view.SecretRuleForm{
			ID: strconv.FormatInt(r.Custom.ID, 10), Name: r.Custom.Name, Description: r.Custom.Description, Pattern: r.Custom.Expression, Mode: mode,
		}
		if r.Blockable() {
			form.Tried = form.Pattern
		}
		rows = append(rows, view.SecretCustomRuleRow{
			SecretRuleRow: view.SecretRuleRow{Label: r.Custom.Name, Matches: r.Custom.Description, Expression: r.Custom.Expression, Badge: label},
			Form:          form,
		})
	}
	return rows
}

func eachBuiltinRule(settings *service.SecretRuleSettings, row func(service.SecretRule, view.SecretRuleRow)) {
	for _, t := range view.SecretTypes {
		if rule, ok := settings.Rule(t.ID); ok {
			row(rule, view.SecretRuleRow{Label: t.Label, Matches: t.Matches})
		}
	}
}

func cloudzillaTokenRow() view.SecretRuleRow {
	for _, t := range view.SecretTypes {
		if t.ID == secretscan.CloudzillaToken {
			return view.SecretRuleRow{Label: t.Label, Matches: t.Matches, ModeText: "Always on"}
		}
	}
	return view.SecretRuleRow{}
}

func repoModeOptions(rule service.SecretRule) []view.SecretModeGroup {
	// A choice made before the instance required more no longer applies.
	own := rule.Own
	if own != nil && *own < rule.Floor {
		own = nil
	}
	options := []view.SecretModeOption{{Label: "Default: " + view.SecretModeLabel(rule.Inherited), Selected: own == nil}}
	for _, m := range []secretscan.Mode{secretscan.Block, secretscan.Alert, secretscan.Off} {
		if m >= rule.Floor && (m != secretscan.Block || rule.Blockable()) {
			options = append(options, view.SecretModeOption{Value: m.String(), Label: view.SecretModeLabel(m), Selected: own != nil && *own == m})
		}
	}
	return []view.SecretModeGroup{{Options: options}}
}

func instanceModeOptions(mode secretscan.Mode, required bool) []view.SecretModeGroup {
	free := view.SecretModeGroup{Label: "Repositories can change it"}
	enforced := view.SecretModeGroup{Label: "Required in every repository"}
	for _, m := range []secretscan.Mode{secretscan.Block, secretscan.Alert, secretscan.Off} {
		label := view.SecretModeLabel(m)
		free.Options = append(free.Options, view.SecretModeOption{Value: m.String(), Label: label, Selected: !required && m == mode})
		if m != secretscan.Off {
			enforced.Options = append(enforced.Options, view.SecretModeOption{
				Value: requirePrefix + m.String(), Label: requiredLabel + label, Selected: required && m == mode})
		}
	}
	return []view.SecretModeGroup{free, enforced}
}

func secretGlobs(paths []model.SecretScanPath) (alert, off []string) {
	for _, p := range paths {
		if p.Mode == secretscan.Off.String() {
			off = append(off, p.Glob)
		} else {
			alert = append(alert, p.Glob)
		}
	}
	return alert, off
}
