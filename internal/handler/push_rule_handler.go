package handler

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func (h *Handler) GetPushRules(w http.ResponseWriter, r *http.Request) {
	repo, _, ok := h.repoForRules(w, r)
	if !ok {
		return
	}
	rules, err := h.Services.PushRule.Get(r.Context(), repo.ID)
	if err != nil {
		repoRuleFailed(w, "load push rules", repo.ID, err)
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

// A field the request leaves out keeps its value.
func (h *Handler) UpdatePushRules(w http.ResponseWriter, r *http.Request) {
	repo, claims, ok := h.repoForRules(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	refuse := func(field, msg string) {
		refuseRefForm(w, r, "#"+view.PushRuleErrorID(field), http.StatusUnprocessableEntity, msg)
	}
	old, err := h.Services.PushRule.Get(r.Context(), repo.ID)
	if err != nil {
		repoRuleFailed(w, "load push rules", repo.ID, err)
		return
	}
	rules := *old
	if _, sent := r.Form["max_file_mb"]; sent {
		if rules.MaxFileBytes, ok = megabytes(r.FormValue("max_file_mb")); !ok {
			refuse("max_file_bytes", "The largest file size must be a number of megabytes, at most 2048.")
			return
		}
	}
	if _, sent := r.Form["protected_paths"]; sent {
		rules.ProtectedPaths = formLines(r.FormValue("protected_paths"))
	}
	if _, sent := r.Form["commit_message_pattern"]; sent {
		// A trailing space is part of the pattern, as in "^fix: ".
		if rules.CommitMessagePattern = r.FormValue("commit_message_pattern"); strings.TrimSpace(rules.CommitMessagePattern) == "" {
			rules.CommitMessagePattern = ""
		}
	}
	rules.AllowAdminBypass = formFlag(r, "allow_admin_bypass", rules.AllowAdminBypass)
	list, sent, err := h.formAllowances(r, repo, "allowlist")
	if errors.Is(err, service.ErrUnknownAllowee) {
		refuse("allowlist", err.Error())
		return
	}
	if err != nil {
		repoRuleFailed(w, "resolve people", repo.ID, err)
		return
	}
	if sent {
		rules.Allowances = list
	}
	err = h.Services.PushRule.Save(r.Context(), &rules)
	var problem *service.PushRuleProblem
	if errors.As(err, &problem) {
		refuse(problem.Field, problem.Message)
		return
	}
	if err != nil {
		repoRuleFailed(w, "save push rules", repo.ID, err)
		return
	}
	h.auditRules(r, repo, claims, model.AuditActionPushRulesUpdate, map[string]any{
		"old": pushRuleValues(old), "new": pushRuleValues(&rules),
	})
	writeJSON(w, http.StatusOK, rules)
}

func pushRuleValues(r *model.PushRules) map[string]any {
	return map[string]any{
		"max_file_bytes": r.MaxFileBytes, "protected_paths": r.ProtectedPaths, "allowlist": allowanceNames(r.Allowances),
		"commit_message_pattern": r.CommitMessagePattern, "allow_admin_bypass": r.AllowAdminBypass,
	}
}

func megabytes(s string) (bytes int64, ok bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, true
	}
	mb, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(mb) || mb < 0 || mb > model.MaxPushRuleFileBytes>>20 {
		return 0, false
	}
	// Rounding a tiny size down to 0 would turn the limit off.
	return int64(math.Ceil(mb * (1 << 20))), true
}

func formLines(s string) []string {
	lines := []string{}
	for line := range strings.Lines(s) {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
