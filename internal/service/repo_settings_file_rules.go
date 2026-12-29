package service

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// ruleOrder follows which rule is matched first while a section's rules are planned one by one.
type ruleOrder struct {
	inFile   map[string]int
	patterns []string
}

func newRuleOrder(sec *settingsFileSection, stored []string, replace bool) *ruleOrder {
	o := &ruleOrder{inFile: make(map[string]int, len(sec.items))}
	for i, it := range sec.items {
		o.inFile[it.key] = i
	}
	for _, p := range stored {
		if _, named := o.inFile[p]; named || !replace {
			o.patterns = append(o.patterns, p)
		}
	}
	return o
}

// movedWarning is for a stored rule that the file puts before one that is matched first.
func (o *ruleOrder) movedWarning(pattern string) []string {
	for _, first := range o.patterns[:slices.Index(o.patterns, pattern)] {
		at, named := o.inFile[first]
		if ok, err := filepath.Match(first, pattern); named && at > o.inFile[pattern] && ok && err == nil {
			return []string{"The file puts this rule before " + first + ", but " + first + " still comes first here. An import doesn't change the order of existing rules."}
		}
	}
	return nil
}

func (o *ruleOrder) add(pattern, covers string) (warnings []string) {
	if first := coveringPattern(o.patterns, pattern); first != "" {
		warnings = []string{"The rule " + first + " comes first and also covers " + covers + ", so this rule never applies."}
	}
	o.patterns = append(o.patterns, pattern)
	return warnings
}

func coveringPattern(earlier []string, pattern string) string {
	for _, p := range earlier {
		// Matching a glob as if it were a name is sound only while * takes up its wildcards.
		if strings.ContainsAny(pattern, `*?[\`) && strings.ContainsAny(p+strings.NewReplacer("*", "", "?", "").Replace(pattern), `?[\`) {
			continue
		}
		if ok, err := filepath.Match(p, pattern); err == nil && ok {
			return p
		}
	}
	return ""
}

func (p *settingsPlanner) tagRules(ctx context.Context, sec *settingsFileSection) error {
	out := model.SettingsPlanSection{Key: "tag_rules", Title: "Tag rules", Removable: "tag rules"}
	left := make(map[string]*model.TagProtection, len(p.stored.TagRules))
	patterns := make([]string, len(p.stored.TagRules))
	for i, r := range p.stored.TagRules {
		left[r.Pattern], patterns[i] = r, r.Pattern
	}
	order := newRuleOrder(sec, patterns, p.replace)
	for _, it := range sec.items {
		stored := left[it.key]
		delete(left, it.key)
		item, want, err := p.tagRule(ctx, it, stored)
		if err != nil {
			return err
		}
		if stored != nil {
			item.Warnings = append(item.Warnings, order.movedWarning(it.key)...)
		}
		switch item.Change {
		case model.SettingsChangeNew:
			item.Warnings = append(item.Warnings, order.add(want.Pattern, "every tag this one names")...)
			p.changes.NewTagRules = append(p.changes.NewTagRules, want)
		case model.SettingsChangeChanged:
			p.changes.ChangedTagRules = append(p.changes.ChangedTagRules, want)
		}
		out.Items = append(out.Items, item)
	}
	for _, r := range p.stored.TagRules {
		if left[r.Pattern] == nil {
			continue
		}
		out.Items = append(out.Items, p.notInFile(r.Pattern, "The tags it covers lose this protection."))
		if p.replace {
			p.changes.RemovedTagRules = append(p.changes.RemovedTagRules, r)
		}
	}
	p.plan.Sections = append(p.plan.Sections, out)
	return p.checkCount(sec, len(p.stored.TagRules), len(p.changes.NewTagRules), len(p.changes.RemovedTagRules), maxSettingsFileTagRules, "tag rules")
}

func (p *settingsPlanner) tagRule(ctx context.Context, it settingsFileItem, stored *model.TagProtection) (model.SettingsPlanItem, *model.TagProtection, error) {
	var none model.SettingsPlanItem
	rule := &model.TagProtection{RepoID: p.repo.ID, Pattern: it.key}
	if stored != nil {
		copied := *stored
		rule = &copied
	}
	old := tagRuleSettings(rule)
	want := old
	if err := it.node.into(&want, it.path); err != nil {
		return none, nil, err
	}
	if stored == nil {
		if err := checkTagPattern(it.key); err != nil {
			return none, nil, it.node.at("pattern").errf("%s.pattern: %s", it.path, err)
		}
	}
	create, err := p.allowlist(ctx, it, "create", rule.RestrictCreation, rule.CreateAllowances, want.RestrictCreation, want.CreateAllowlist)
	if err != nil {
		return none, nil, err
	}
	move, err := p.openList(ctx, it.node, "move_allowlist", rule.MoveAllowances, want.MoveAllowlist)
	if err != nil {
		return none, nil, err
	}
	rule.RestrictCreation, rule.CreateAllowances, rule.MoveAllowances = create.limited, create.list, move.list
	rule.AllowWorkflows, rule.AllowAdminBypass = want.AllowWorkflows, want.AllowAdminBypass
	want = tagRuleSettings(rule)

	var diff settingsDiff
	diff.add("Create", settingAccess{old.RestrictCreation, old.CreateAllowlist}, settingAccess{want.RestrictCreation, want.CreateAllowlist})
	diff.add("Workflows create", old.AllowWorkflows, want.AllowWorkflows)
	diff.add("Move or delete", settingAccess{true, old.MoveAllowlist}, settingAccess{true, want.MoveAllowlist})
	diff.add("Admins bypass", old.AllowAdminBypass, want.AllowAdminBypass)

	item, verb := diff.item(want.Pattern), "saved"
	if stored == nil {
		verb = "added"
		item = model.SettingsPlanItem{Name: want.Pattern, Change: model.SettingsChangeNew, Details: tagRuleSummary(want)}
	}
	item.Warnings = leftOut(append(create.unknown, move.unknown...), "rule", verb)
	bypass := ""
	if want.AllowAdminBypass {
		bypass = " Repository admins can still bypass the rule."
	}
	if create.limited && len(create.list) == 0 {
		who := "nobody can create a tag it covers."
		if want.AllowWorkflows {
			who = "only Workflows can create a tag it covers."
		}
		item.Warnings = append(item.Warnings, "Nobody is on the create list, so "+who+bypass)
	}
	if len(move.unknown) > 0 && len(move.list) == 0 {
		item.Warnings = append(item.Warnings, "Nobody is on the move list, so no tag it covers can be moved or deleted."+bypass)
	}
	return item, rule, nil
}

// openList plans a list that has no switch beside it: empty, it admits nobody.
func (p *settingsPlanner) openList(ctx context.Context, node *jsonNode, field string, stored []model.BranchAllowance, names []string) (plannedAllowlist, error) {
	if !node.has(field) {
		return plannedAllowlist{limited: true, list: append([]model.BranchAllowance{}, stored...)}, nil
	}
	found, unknown, err := p.resolve(ctx, names, stored)
	return plannedAllowlist{limited: true, list: found, unknown: unknown}, err
}

func tagRuleSettings(r *model.TagProtection) model.TagRuleSettings {
	out := model.TagRuleSettings{
		Pattern: r.Pattern, RestrictCreation: r.RestrictCreation, CreateAllowlist: []string{}, AllowWorkflows: r.AllowWorkflows,
		MoveAllowlist: allowanceNames(r.MoveAllowances), AllowAdminBypass: r.AllowAdminBypass,
	}
	if r.RestrictCreation {
		out.CreateAllowlist = allowanceNames(r.CreateAllowances)
	}
	return out
}

func tagRuleSummary(r model.TagRuleSettings) []string {
	out := []string{
		"Create: " + settingText(settingAccess{r.RestrictCreation, r.CreateAllowlist}),
		"Move or delete: " + settingText(settingAccess{true, r.MoveAllowlist}),
	}
	if r.RestrictCreation && r.AllowWorkflows {
		out = append(out, "Workflows create")
	}
	if r.AllowAdminBypass {
		out = append(out, "Admins bypass")
	}
	return out
}

func (p *settingsPlanner) pushRules(ctx context.Context, node *jsonNode) error {
	rules := *p.stored.PushRules
	old := pushRuleSettings(&rules)
	want := old
	if err := node.into(&want, "push_rules"); err != nil {
		return err
	}
	allowed, err := p.openList(ctx, node, "allowlist", rules.Allowances, want.Allowlist)
	if err != nil {
		return err
	}
	rules.MaxFileBytes, rules.ProtectedPaths, rules.Allowances = want.MaxFileBytes, trimmed(want.ProtectedPaths), allowed.list
	rules.CommitMessagePattern, rules.AllowAdminBypass = want.CommitMessagePattern, want.AllowAdminBypass
	_, err = compilePushRules(&rules)
	var problem *PushRuleProblem
	if errors.As(err, &problem) {
		return node.at(problem.Field).errf("push_rules.%s: %s", problem.Field, problem.Message)
	}
	if err != nil {
		return err
	}
	want = pushRuleSettings(&rules)

	sec := model.SettingsPlanSection{Key: "push_rules", Title: "Push rules"}
	field := func(name string, from, to any) *model.SettingsPlanItem {
		item := model.SettingsPlanItem{Name: name, Change: model.SettingsChangeUnchanged}
		if !reflect.DeepEqual(from, to) {
			item.Change, item.Details = model.SettingsChangeChanged, []string{settingText(from) + " → " + settingText(to)}
			p.changes.PushRules = &rules
		}
		sec.Items = append(sec.Items, item)
		return &sec.Items[len(sec.Items)-1]
	}
	field("Largest file size", fileLimitText(old.MaxFileBytes), fileLimitText(want.MaxFileBytes))
	field("Protected paths", old.ProtectedPaths, want.ProtectedPaths)
	people := field("Who can change protected paths", settingAccess{true, old.Allowlist}, settingAccess{true, want.Allowlist})
	people.Warnings = leftOut(allowed.unknown, "list", "saved")
	if len(allowed.unknown) > 0 && len(allowed.list) == 0 && len(rules.ProtectedPaths) > 0 {
		closed := "Nobody is on the list, so nobody can change a protected path."
		if want.AllowAdminBypass {
			closed += " Repository admins can still bypass the rules."
		}
		people.Warnings = append(people.Warnings, closed)
	}
	field("Commit message pattern", old.CommitMessagePattern, want.CommitMessagePattern)
	field("Admins bypass", old.AllowAdminBypass, want.AllowAdminBypass)
	p.plan.Sections = append(p.plan.Sections, sec)
	return nil
}

func pushRuleSettings(r *model.PushRules) model.PushRuleSettings {
	return model.PushRuleSettings{
		MaxFileBytes: r.MaxFileBytes, ProtectedPaths: append([]string{}, r.ProtectedPaths...), Allowlist: allowanceNames(r.Allowances),
		CommitMessagePattern: r.CommitMessagePattern, AllowAdminBypass: r.AllowAdminBypass,
	}
}

func (p *settingsPlanner) contributions(ctx context.Context, node *jsonNode) error {
	stored := p.stored.Contributions
	old := contributionSettings(stored)
	want := old
	if err := node.into(&want, "contributions"); err != nil {
		return err
	}
	levels := model.ContributionLevels{PullRequests: want.PullRequests, Issues: want.Issues, Discussions: want.Discussions, Comments: want.Comments, DeletionRequests: want.DeletionRequests}
	sec := model.SettingsPlanSection{Key: "contributions", Title: "Contributions"}
	field := func(name, from, to string) *model.SettingsPlanItem {
		item := model.SettingsPlanItem{Name: name, Change: model.SettingsChangeUnchanged}
		if from != to {
			item.Change, item.Details = model.SettingsChangeChanged, []string{from + " → " + to}
		}
		sec.Items = append(sec.Items, item)
		return &sec.Items[len(sec.Items)-1]
	}
	for _, a := range []struct {
		action model.ContributionAction
		name   string
	}{
		{model.ContributePulls, "Open pull requests"}, {model.ContributeIssues, "Open issues"},
		{model.ContributeDiscussions, "Start discussions"}, {model.ContributeComments, "Comment and react"},
	} {
		level := levels.Of(a.action)
		if !level.Valid() {
			return node.at(string(a.action)).errf("contributions.%s must be everyone, approved or writers", a.action)
		}
		field(a.name, contributionLevelText(stored.Levels.Of(a.action)), contributionLevelText(level))
	}
	field("Delete what they opened", deletionRequestsText(old.DeletionRequests), deletionRequestsText(want.DeletionRequests))
	if levels != stored.Levels {
		p.changes.ContributionLevels = &levels
	}

	approved, unknown := stored.Approved, []unknownAllowee(nil)
	if node.has("approved_contributors") {
		found, missing, err := p.resolve(ctx, want.ApprovedContributors, stored.Approved)
		if err != nil {
			return err
		}
		approved, unknown = nil, missing
		for _, a := range found {
			if !hasAllowance(stored.Approved, a.Name) {
				if a.UserID != nil && slices.Contains(stored.Banned, *a.UserID) {
					unknown = append(unknown, unknownAllowee{name: a.Name, banned: true})
					continue
				}
				if a.UserID != nil && !p.svc.repos.CanRead(ctx, p.repo, a.UserID) {
					unknown = append(unknown, unknownAllowee{name: a.Name, unreadable: true})
					continue
				}
				p.changes.NewApproved = append(p.changes.NewApproved, a)
			}
			approved = append(approved, a)
		}
		for _, a := range stored.Approved {
			if !hasAllowance(approved, a.Name) {
				p.changes.RemovedApproved = append(p.changes.RemovedApproved, a)
			}
		}
	}
	list := field("Approved contributors", settingText(settingAccess{true, old.ApprovedContributors}), settingText(settingAccess{true, allowanceNames(approved)}))
	list.Warnings = leftOut(unknown, "list", "saved")
	if len(unknown) > 0 && len(approved) == 0 && levels.UsesApproved() {
		list.Warnings = append(list.Warnings, "Nobody is on the list, so what approved contributors can do needs write access.")
	}
	p.plan.Sections = append(p.plan.Sections, sec)
	return nil
}

func contributionSettings(c store.RepoContributionSettings) model.ContributionFileSettings {
	return model.ContributionFileSettings{
		PullRequests: c.Levels.PullRequests, Issues: c.Levels.Issues, Discussions: c.Levels.Discussions, Comments: c.Levels.Comments,
		DeletionRequests:     c.Levels.DeletionRequests,
		ApprovedContributors: allowanceNames(c.Approved),
	}
}

func contributionLevelText(l model.ContributionLevel) string {
	switch l {
	case model.ContributionEveryone:
		return "everyone who can read"
	case model.ContributionApproved:
		return "write access and approved contributors"
	}
	return "write access only"
}

// Exact, so two sizes that differ never read the same.
func fileLimitText(n int64) string {
	switch {
	case n == 0:
		return "no limit"
	case n%(1<<20) == 0:
		return strconv.FormatInt(n>>20, 10) + " MB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

func deletionRequestsText(authorsAsk bool) string {
	if authorsAsk {
		return "authors can ask an administrator"
	}
	return "administrators only"
}
