package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const maxNamedUnknown = 5

type SettingsImport struct {
	File    []byte
	Scope   SettingsFileScope
	Replace bool
}

type settingsPlanner struct {
	svc     *RepoSettingsFileService
	repo    *model.Repository
	stored  *store.RepoSettings
	replace bool
	plan    model.SettingsPlan
	changes store.RepoSettingsChanges
}

func (s *RepoSettingsFileService) plan(ctx context.Context, repo *model.Repository, stored *store.RepoSettings, in SettingsImport) (*settingsPlanner, error) {
	f, err := parseSettingsFile(in.File)
	if err != nil {
		return nil, err
	}
	if in.Scope == SettingsFileBranches {
		if f.branchRules == nil {
			return nil, &SettingsFileError{Text: "The file has no branch_rules."}
		}
		f = &settingsFile{branchRules: f.branchRules}
	}
	p := &settingsPlanner{svc: s, repo: repo, stored: stored, replace: in.Replace}
	var touched store.RepoSettings
	if f.features != nil {
		touched.Features = stored.Features
		if err := p.features(f.features); err != nil {
			return nil, err
		}
	}
	if f.pullRequests != nil {
		touched.PullRequests = stored.PullRequests
		if err := p.pullRequests(f.pullRequests); err != nil {
			return nil, err
		}
	}
	if f.labels != nil {
		touched.Labels = stored.Labels
		if err := p.labels(f.labels); err != nil {
			return nil, err
		}
	}
	if f.branchRules != nil {
		touched.BranchRules = stored.BranchRules
		if err := p.branchRules(ctx, f.branchRules); err != nil {
			return nil, err
		}
	}
	if f.tagRules != nil {
		touched.TagRules = stored.TagRules
		if err := p.tagRules(ctx, f.tagRules); err != nil {
			return nil, err
		}
	}
	if f.pushRules != nil {
		touched.PushRules = stored.PushRules
		if err := p.pushRules(ctx, f.pushRules); err != nil {
			return nil, err
		}
	}
	if f.environments != nil {
		touched.Environments = stored.Environments
		if err := p.environments(ctx, f.environments); err != nil {
			return nil, err
		}
	}
	if f.contributions != nil {
		touched.Contributions = stored.Contributions
		if err := p.contributions(ctx, f.contributions); err != nil {
			return nil, err
		}
	}
	for _, sec := range p.plan.Sections {
		p.plan.Changes += sec.Count(model.SettingsChangeNew) + sec.Count(model.SettingsChangeChanged)
		p.plan.Removals += sec.Count(model.SettingsChangeRemoved)
	}
	p.plan.Digest, err = settingsDigest(in, touched, p.plan.Sections)
	return p, err
}

func settingsDigest(in SettingsImport, stored store.RepoSettings, sections []model.SettingsPlanSection) (string, error) {
	data, err := json.Marshal(struct {
		File     [sha256.Size]byte
		Scope    SettingsFileScope
		Replace  bool
		Stored   store.RepoSettings
		Sections []model.SettingsPlanSection
	}{sha256.Sum256(in.File), in.Scope, in.Replace, stored, sections})
	if err != nil {
		return "", fmt.Errorf("settings digest: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func (p *settingsPlanner) features(node *jsonNode) error {
	old := p.stored.Features
	want := old
	if err := node.into(&want, "features"); err != nil {
		return err
	}
	sec := model.SettingsPlanSection{Key: "features", Title: "Features"}
	var same []string
	for _, f := range []struct {
		name     string
		from, to bool
	}{
		{"Issues", old.Issues, want.Issues}, {"Discussions", old.Discussions, want.Discussions},
		{"Projects", old.Projects, want.Projects}, {"Wiki", old.Wiki, want.Wiki},
		{"Code navigation", old.CodeNavigation, want.CodeNavigation},
	} {
		if f.from == f.to {
			same = append(same, f.name)
			continue
		}
		sec.Items = append(sec.Items, model.SettingsPlanItem{Name: f.name, Change: model.SettingsChangeChanged, Details: []string{switchText(f.from, f.to)}})
	}
	if len(same) > 0 {
		names := strings.Join(same, ", ")
		sec.Items = append(sec.Items, model.SettingsPlanItem{Name: names[:1] + strings.ToLower(names[1:]), Change: model.SettingsChangeUnchanged})
	}
	if want != old {
		p.changes.Features = &want
	}
	p.plan.Sections = append(p.plan.Sections, sec)
	return nil
}

func switchText(from, to bool) string {
	return map[bool]string{true: "On", false: "Off"}[from] + " → " + settingText(to)
}

func (p *settingsPlanner) pullRequests(node *jsonNode) error {
	old := p.stored.PullRequests
	file := model.PullRequestSettings(old)
	if err := node.into(&file, "pull_requests"); err != nil {
		return err
	}
	want := model.PullSettings(file)
	if !want.AllowsAny() {
		return node.errf("pull_requests: %s", ErrNoMergeMethod)
	}
	var methods settingsDiff
	methods.add("Squash", old.AllowSquashMerge, want.AllowSquashMerge)
	methods.add("Merge commit", old.AllowMergeCommit, want.AllowMergeCommit)
	methods.add("Rebase", old.AllowRebaseMerge, want.AllowRebaseMerge)
	methods.add("Fast-forward", old.AllowFastForward, want.AllowFastForward)
	sec := model.SettingsPlanSection{Key: "pull_requests", Title: "Pull requests", Items: []model.SettingsPlanItem{methods.item("Merge methods")}}
	branch := model.SettingsPlanItem{Name: "Delete head branch after merge", Change: model.SettingsChangeUnchanged}
	if old.DeleteBranchOnMerge != want.DeleteBranchOnMerge {
		branch.Change = model.SettingsChangeChanged
		branch.Details = []string{switchText(old.DeleteBranchOnMerge, want.DeleteBranchOnMerge)}
	}
	sec.Items = append(sec.Items, branch)
	if want != old {
		p.changes.PullRequests = &want
	}
	p.plan.Sections = append(p.plan.Sections, sec)
	return nil
}

func (p *settingsPlanner) labels(sec *settingsFileSection) error {
	out := model.SettingsPlanSection{Key: "labels", Title: "Labels", Removable: "labels"}
	left := make(map[string]*model.Label, len(p.stored.Labels))
	for i := range p.stored.Labels {
		left[p.stored.Labels[i].Name] = &p.stored.Labels[i]
	}
	for _, it := range sec.items {
		stored := left[it.key]
		delete(left, it.key)
		old := model.LabelSettings{Color: DefaultLabelColor}
		if stored != nil {
			old = labelSettings(stored)
		}
		want := old
		if err := it.node.into(&want, it.path); err != nil {
			return err
		}
		if want.Color != old.Color && !ValidLabelColor(want.Color) {
			return it.node.at("color").errf("%s.color must be a hex color, such as #d73a4a", it.path)
		}
		if stored == nil {
			out.Items = append(out.Items, model.SettingsPlanItem{Name: want.Name, Change: model.SettingsChangeNew})
			p.changes.NewLabels = append(p.changes.NewLabels, model.Label{RepoID: p.repo.ID, Name: want.Name, Color: want.Color, Description: want.Description})
			continue
		}
		var diff settingsDiff
		diff.add("Color", old.Color, want.Color)
		diff.add("Description", old.Description, want.Description)
		if len(diff) > 0 {
			l := *stored
			l.Color, l.Description = want.Color, want.Description
			p.changes.ChangedLabels = append(p.changes.ChangedLabels, l)
		}
		out.Items = append(out.Items, diff.item(want.Name))
	}
	for i := range p.stored.Labels {
		l := p.stored.Labels[i]
		if left[l.Name] == nil {
			continue
		}
		out.Items = append(out.Items, p.notInFile(l.Name, "It comes off its issues, pull requests and discussions."))
		if p.replace {
			p.changes.RemovedLabels = append(p.changes.RemovedLabels, l)
		}
	}
	p.plan.Sections = append(p.plan.Sections, out)
	return p.checkCount(sec, len(p.stored.Labels), len(p.changes.NewLabels), len(p.changes.RemovedLabels), maxSettingsFileLabels, "labels")
}

func (p *settingsPlanner) branchRules(ctx context.Context, sec *settingsFileSection) error {
	out := model.SettingsPlanSection{Key: "branch_rules", Title: "Branch rules", Removable: "branch rules"}
	left := make(map[string]*model.BranchProtection, len(p.stored.BranchRules))
	patterns := make([]string, len(p.stored.BranchRules))
	for i, r := range p.stored.BranchRules {
		left[r.Pattern], patterns[i] = r, r.Pattern
	}
	order := newRuleOrder(sec, patterns, p.replace)
	for _, it := range sec.items {
		stored := left[it.key]
		delete(left, it.key)
		item, want, err := p.branchRule(ctx, it, stored)
		if err != nil {
			return err
		}
		if stored != nil {
			item.Warnings = append(item.Warnings, order.movedWarning(it.key)...)
		}
		switch item.Change {
		case model.SettingsChangeNew:
			item.Warnings = append(item.Warnings, order.add(want.Pattern, "every branch this one names")...)
			p.changes.NewBranchRules = append(p.changes.NewBranchRules, want)
		case model.SettingsChangeChanged:
			p.changes.ChangedBranchRules = append(p.changes.ChangedBranchRules, want)
		}
		out.Items = append(out.Items, item)
	}
	for _, r := range p.stored.BranchRules {
		if left[r.Pattern] == nil {
			continue
		}
		out.Items = append(out.Items, p.notInFile(r.Pattern, "The branches it covers lose this protection."))
		if p.replace {
			p.changes.RemovedBranchRules = append(p.changes.RemovedBranchRules, r)
		}
	}
	p.plan.Sections = append(p.plan.Sections, out)
	return p.checkCount(sec, len(p.stored.BranchRules), len(p.changes.NewBranchRules), len(p.changes.RemovedBranchRules), maxSettingsFileBranchRules, "branch rules")
}

func (p *settingsPlanner) branchRule(ctx context.Context, it settingsFileItem, stored *model.BranchProtection) (model.SettingsPlanItem, *model.BranchProtection, error) {
	var none model.SettingsPlanItem
	old := model.BranchRuleSettings{
		BlockForcePush: true, IgnoreStaleApprovals: true,
		MergeQueueBuilds: model.DefaultMergeQueueBuilds, MergeQueueTimeout: model.DefaultMergeQueueTimeoutMinutes,
	}
	rule := &model.BranchProtection{RepoID: p.repo.ID, Pattern: it.key}
	if stored != nil {
		old = branchRuleSettings(stored)
		copied := *stored
		rule = &copied
	}
	want := old
	if err := it.node.into(&want, it.path); err != nil {
		return none, nil, err
	}
	want.Pattern = it.key
	want.RequireStatusChecks = sortedSet(trimmed(want.RequireStatusChecks))
	if stored == nil {
		if err := checkBranchPattern(want.Pattern); err != nil {
			return none, nil, it.node.at("pattern").errf("%s.pattern: %s", it.path, err)
		}
	}
	if err := checkReviewCount(want.RequireReviewCount); err != nil {
		return none, nil, it.node.at("require_review_count").errf("%s.%s", it.path, err)
	}

	push, err := p.allowlist(ctx, it, "push", rule.RestrictPushes, rule.PushAllowances, want.RestrictPushes, want.PushAllowlist)
	if err != nil {
		return none, nil, err
	}
	merge, err := p.allowlist(ctx, it, "merge", rule.RestrictMerges, rule.MergeAllowances, want.RestrictMerges, want.MergeAllowlist)
	if err != nil {
		return none, nil, err
	}
	rule.RequireReviewCount, rule.RequireStatusChecks = want.RequireReviewCount, want.RequireStatusChecks
	rule.BlockForcePush, rule.RequirePullRequest, rule.IgnoreStaleApprovals = want.BlockForcePush, want.RequirePullRequest, want.IgnoreStaleApprovals
	rule.RequireResolvedThreads, rule.RequireSignedCommits = want.RequireResolvedThreads, want.RequireSignedCommits
	rule.RequireCodeOwnerReview, rule.AllowAdminBypass = want.RequireCodeOwnerReview, want.AllowAdminBypass
	rule.MergeQueue, rule.MergeQueueBuilds, rule.MergeQueueTimeoutMinutes = want.MergeQueue, want.MergeQueueBuilds, want.MergeQueueTimeout
	if err := checkMergeQueue(rule); err != nil {
		return none, nil, it.node.errf("%s: %s", it.path, err)
	}
	rule.RestrictPushes, rule.PushAllowances = push.limited, push.list
	rule.RestrictMerges, rule.MergeAllowances = merge.limited, merge.list
	want = branchRuleSettings(rule)

	var diff settingsDiff
	diff.add("Required reviews", old.RequireReviewCount, want.RequireReviewCount)
	diff.add("Status checks", old.RequireStatusChecks, want.RequireStatusChecks)
	diff.add("Force push blocked", old.BlockForcePush, want.BlockForcePush)
	diff.add("Pull request required", old.RequirePullRequest, want.RequirePullRequest)
	diff.add("Approvals of older commits ignored", old.IgnoreStaleApprovals, want.IgnoreStaleApprovals)
	diff.add("Resolved conversations", old.RequireResolvedThreads, want.RequireResolvedThreads)
	diff.add("Signed commits", old.RequireSignedCommits, want.RequireSignedCommits)
	diff.add("Code owner approval", old.RequireCodeOwnerReview, want.RequireCodeOwnerReview)
	diff.add("Admins bypass", old.AllowAdminBypass, want.AllowAdminBypass)
	diff.add("Merge queue", old.MergeQueue, want.MergeQueue)
	diff.add("Merge queue: tested at once", old.MergeQueueBuilds, want.MergeQueueBuilds)
	diff.add("Merge queue: time limit in minutes", old.MergeQueueTimeout, want.MergeQueueTimeout)
	diff.add("Push", settingAccess{old.RestrictPushes, old.PushAllowlist}, settingAccess{want.RestrictPushes, want.PushAllowlist})
	diff.add("Merge", settingAccess{old.RestrictMerges, old.MergeAllowlist}, settingAccess{want.RestrictMerges, want.MergeAllowlist})

	item, verb := diff.item(want.Pattern), "saved"
	if stored == nil {
		verb = "added"
		item = model.SettingsPlanItem{Name: want.Pattern, Change: model.SettingsChangeNew, Details: branchRuleSummary(want)}
	}
	item.Warnings = leftOut(append(push.unknown, merge.unknown...), "rule", verb)
	bypass := ""
	if want.AllowAdminBypass {
		bypass = " Repository admins can still bypass the rule."
	}
	if push.limited && len(push.list) == 0 {
		item.Warnings = append(item.Warnings, "Nobody is on the push list, so every push is refused."+bypass)
	}
	if merge.limited && len(merge.list) == 0 {
		item.Warnings = append(item.Warnings, "Nobody is on the merge list, so every merge is refused."+bypass)
	}
	return item, rule, nil
}

type plannedAllowlist struct {
	limited bool
	list    []model.BranchAllowance
	unknown []unknownAllowee
}

func (p *settingsPlanner) allowlist(ctx context.Context, it settingsFileItem, kind string, wasLimited bool, stored []model.BranchAllowance, limited bool, names []string) (plannedAllowlist, error) {
	list, restrict := kind+"_allowlist", map[string]string{"push": "restrict_pushes", "merge": "restrict_merges", "create": "restrict_creation"}[kind]
	named := it.node.has(list) && len(names) > 0
	if named && !limited {
		if it.node.has(restrict) {
			return plannedAllowlist{}, it.node.at(restrict).errf("%s.%s is false, but %s names who may %s", it.path, restrict, list, kind)
		}
		limited = true
	}
	switch {
	case !limited:
		return plannedAllowlist{list: []model.BranchAllowance{}}, nil
	case !it.node.has(list) && wasLimited:
		return plannedAllowlist{limited: true, list: stored}, nil
	case !it.node.has(list):
		return plannedAllowlist{limited: true, list: []model.BranchAllowance{}}, nil
	}
	if !wasLimited {
		stored = nil
	}
	found, unknown, err := p.resolve(ctx, names, stored)
	return plannedAllowlist{limited: true, list: found, unknown: unknown}, err
}

func (p *settingsPlanner) resolve(ctx context.Context, names []string, stored []model.BranchAllowance) ([]model.BranchAllowance, []unknownAllowee, error) {
	kept, ask := []model.BranchAllowance{}, []string{}
	for _, name := range sortedSet(names) {
		name = strings.TrimPrefix(strings.TrimSpace(name), "@")
		i := slices.IndexFunc(stored, func(a model.BranchAllowance) bool { return a.Name == name })
		switch {
		case i < 0:
			ask = append(ask, name)
		case !hasAllowance(kept, name):
			kept = append(kept, stored[i])
		}
	}
	found, unknown, err := lookupAllowances(ctx, p.svc.users, p.svc.teams, p.repo, ask)
	for _, a := range found {
		if !hasAllowance(kept, a.Name) {
			kept = append(kept, a)
		}
	}
	return kept, unknown, err
}

func leftOut(unknown []unknownAllowee, noun, verb string) []string {
	if len(unknown) == 0 {
		return nil
	}
	var b strings.Builder
	for _, u := range unknown[:min(len(unknown), maxNamedUnknown)] {
		b.WriteString(u.sentence() + " ")
	}
	if more := len(unknown) - maxNamedUnknown; more > 0 {
		fmt.Fprintf(&b, "%d more can't be used either. ", more)
	}
	them := "them"
	if len(unknown) == 1 {
		them = "it"
		if !unknown[0].team {
			them = "that user"
		}
	}
	return []string{b.String() + "The " + noun + " is " + verb + " without " + them + "."}
}

func branchRuleSummary(r model.BranchRuleSettings) []string {
	var out []string
	for _, f := range []struct {
		on   bool
		text string
	}{
		{r.RequirePullRequest, "Pull request required"},
		{r.BlockForcePush, "Force push blocked"},
		{r.RequireReviewCount == 1, "1 required review"},
		{r.RequireReviewCount > 1, strconv.Itoa(r.RequireReviewCount) + " required reviews"},
		{r.RequireReviewCount > 0 && !r.IgnoreStaleApprovals, "Approvals of older commits count"},
		{len(r.RequireStatusChecks) > 0, "Status checks: " + strings.Join(r.RequireStatusChecks, ", ")},
		{r.RequireResolvedThreads, "Resolved conversations"},
		{r.RequireSignedCommits, "Signed commits"},
		{r.RequireCodeOwnerReview, "Code owner approval"},
		{r.AllowAdminBypass, "Admins bypass"},
		{r.MergeQueue, fmt.Sprintf("Merge queue: tests %d at once, %d minutes each", r.MergeQueueBuilds, r.MergeQueueTimeout)},
		{r.RestrictPushes, "Push: " + settingText(settingAccess{true, r.PushAllowlist})},
		{r.RestrictMerges, "Merge: " + settingText(settingAccess{true, r.MergeAllowlist})},
	} {
		if f.on {
			out = append(out, f.text)
		}
	}
	return out
}

func (p *settingsPlanner) environments(ctx context.Context, sec *settingsFileSection) error {
	out := model.SettingsPlanSection{Key: "environments", Title: "Environments", Removable: "environments"}
	left := make(map[string]*model.CIEnvironment, len(p.stored.Environments))
	for i := range p.stored.Environments {
		left[strings.ToLower(p.stored.Environments[i].Name)] = &p.stored.Environments[i]
	}
	for _, it := range sec.items {
		stored := left[it.key]
		delete(left, it.key)
		item, want, err := p.environment(ctx, it, stored)
		if err != nil {
			return err
		}
		switch item.Change {
		case model.SettingsChangeNew:
			p.changes.NewEnvironments = append(p.changes.NewEnvironments, want)
		case model.SettingsChangeChanged:
			p.changes.ChangedEnvironments = append(p.changes.ChangedEnvironments, want)
		}
		out.Items = append(out.Items, item)
	}
	for _, e := range p.stored.Environments {
		if left[strings.ToLower(e.Name)] == nil {
			continue
		}
		cost := "Deployments waiting for it are cancelled."
		switch e.Secrets {
		case 0:
		case 1:
			cost = "Its secret is deleted. " + cost
		default:
			cost = fmt.Sprintf("Its %d secrets are deleted. %s", e.Secrets, cost)
		}
		out.Items = append(out.Items, p.notInFile(e.Name, cost))
		if p.replace {
			p.changes.RemovedEnvironments = append(p.changes.RemovedEnvironments, e)
		}
	}
	p.plan.Sections = append(p.plan.Sections, out)
	return p.checkCount(sec, len(p.stored.Environments), len(p.changes.NewEnvironments), len(p.changes.RemovedEnvironments), MaxCIEnvironments, "environments")
}

func (p *settingsPlanner) environment(ctx context.Context, it settingsFileItem, stored *model.CIEnvironment) (model.SettingsPlanItem, model.CIEnvironment, error) {
	var none model.SettingsPlanItem
	env := model.CIEnvironment{RepoID: p.repo.ID, CIEnvironmentRules: newEnvironmentRules(p.repo)}
	if stored != nil {
		env = *stored
	}
	old := environmentSettings(&env)
	want := old
	if err := it.node.into(&want, it.path); err != nil {
		return none, env, err
	}
	if stored == nil {
		if !workflow.ValidEnvironmentName(want.Name) {
			return none, env, it.node.at("name").errf("%s.name: %s", it.path, environmentNameRule)
		}
		env.Name = want.Name
	}
	var unknown []unknownAllowee
	if it.node.has("reviewers") {
		if len(want.Reviewers) > MaxEnvironmentReviewers {
			return none, env, it.node.at("reviewers").errf("%s.reviewers: An environment can have %d reviewers. A team counts as one.", it.path, MaxEnvironmentReviewers)
		}
		storedReviewers := env.Reviewers
		found, missing, err := p.resolve(ctx, want.Reviewers, storedReviewers)
		if err != nil {
			return none, env, err
		}
		env.Reviewers, unknown = nil, missing
		for _, a := range found {
			had := hasAllowance(storedReviewers, a.Name)
			if !had && a.UserID != nil && !p.svc.repos.CanRead(ctx, p.repo, a.UserID) {
				unknown = append(unknown, unknownAllowee{name: a.Name, unreadable: true})
				continue
			}
			env.Reviewers = append(env.Reviewers, a)
		}
	}
	env.WaitMinutes, env.RequireReview, env.BlockSelfApproval = want.WaitMinutes, want.RequireReview, want.BlockSelfApproval
	env.AllowAdminBypass, env.RestrictRefs = want.AllowAdminBypass, want.RestrictRefs
	env.BranchPatterns, env.TagPatterns = trimmed(want.BranchPatterns), trimmed(want.TagPatterns)
	for _, c := range []struct {
		field string
		err   error
	}{
		{"wait_minutes", checkWaitMinutes(env.WaitMinutes)},
		{"branch_patterns", checkRefPatterns(env.BranchPatterns)},
		{"tag_patterns", checkRefPatterns(env.TagPatterns)},
	} {
		if c.err != nil {
			return none, env, it.node.at(c.field).errf("%s.%s: %s", it.path, c.field, c.err)
		}
	}
	if err := checkEnvironmentRules(env.CIEnvironmentRules); err != nil {
		return none, env, it.node.errf("%s: %s", it.path, err)
	}
	want = environmentSettings(&env)

	var diff settingsDiff
	diff.add("Wait minutes", old.WaitMinutes, want.WaitMinutes)
	diff.add("Required review", old.RequireReview, want.RequireReview)
	diff.add("Reviewers", old.Reviewers, want.Reviewers)
	diff.add("Self-approval blocked", old.BlockSelfApproval, want.BlockSelfApproval)
	diff.add("Admins bypass", old.AllowAdminBypass, want.AllowAdminBypass)
	diff.add("Limited to listed branches and tags", old.RestrictRefs, want.RestrictRefs)
	diff.add("Branches", old.BranchPatterns, want.BranchPatterns)
	diff.add("Tags", old.TagPatterns, want.TagPatterns)

	item, verb := diff.item(env.Name), "saved"
	if stored == nil {
		verb = "added"
		item = model.SettingsPlanItem{Name: env.Name, Change: model.SettingsChangeNew, Details: environmentSummary(want)}
	}
	item.Warnings = leftOut(unknown, "environment", verb)
	if env.RequireReview && len(env.Reviewers) == 0 {
		closed := "It has no reviewer, so nobody can approve a deployment."
		if env.AllowAdminBypass {
			closed += " Repository admins can still deploy without a review."
		}
		item.Warnings = append(item.Warnings, closed)
	}
	return item, env, nil
}

func environmentSummary(e model.EnvironmentSettings) []string {
	var out []string
	names := strings.Join(e.Reviewers, ", ")
	switch n := len(e.Reviewers); {
	case e.RequireReview && n == 0:
		out = append(out, "Review required")
	case e.RequireReview && n == 1:
		out = append(out, "1 reviewer: "+names)
	case e.RequireReview:
		out = append(out, strconv.Itoa(n)+" reviewers: "+names)
	case n > 0:
		out = append(out, "Review not required", "Reviewers: "+names)
	}
	if e.WaitMinutes == 1 {
		out = append(out, "Wait 1 minute")
	} else if e.WaitMinutes > 0 {
		out = append(out, "Wait "+strconv.Itoa(e.WaitMinutes)+" minutes")
	}
	if e.BlockSelfApproval {
		out = append(out, "Self-approval blocked")
	}
	if e.AllowAdminBypass {
		out = append(out, "Admins bypass")
	}
	if !e.RestrictRefs {
		return append(out, "Every branch and tag")
	}
	if len(e.BranchPatterns) > 0 {
		out = append(out, "Branches: "+strings.Join(e.BranchPatterns, ", "))
	}
	if len(e.TagPatterns) > 0 {
		out = append(out, "Tags: "+strings.Join(e.TagPatterns, ", "))
	}
	return out
}

func (p *settingsPlanner) notInFile(name, cost string) model.SettingsPlanItem {
	if !p.replace {
		return model.SettingsPlanItem{Name: name, Change: model.SettingsChangeNotInFile}
	}
	return model.SettingsPlanItem{Name: name, Change: model.SettingsChangeRemoved, Warnings: []string{cost}}
}

func (p *settingsPlanner) checkCount(sec *settingsFileSection, have, added, removed, limit int, noun string) error {
	if total := have + added - removed; added > 0 && total > limit {
		return sec.node.errf("the repository would have %d %s; it can have %d", total, noun, limit)
	}
	return nil
}

type settingAccess struct {
	limited bool
	names   []string
}

type settingsDiff []string

func (d *settingsDiff) add(label string, from, to any) {
	if !reflect.DeepEqual(from, to) {
		*d = append(*d, label+": "+settingText(from)+" → "+settingText(to))
	}
}

func (d settingsDiff) item(name string) model.SettingsPlanItem {
	if len(d) == 0 {
		return model.SettingsPlanItem{Name: name, Change: model.SettingsChangeUnchanged}
	}
	return model.SettingsPlanItem{Name: name, Change: model.SettingsChangeChanged, Details: d}
}

func settingText(v any) string {
	switch v := v.(type) {
	case bool:
		if v {
			return "on"
		}
		return "off"
	case int:
		return strconv.Itoa(v)
	case settingAccess:
		if !v.limited {
			return "everyone with write access"
		}
		if len(v.names) == 0 {
			return "nobody"
		}
		return strings.Join(v.names, ", ")
	case []string:
		if len(v) == 0 {
			return "none"
		}
		return strings.Join(v, ", ")
	case string:
		if v == "" {
			return "none"
		}
		return v
	}
	return fmt.Sprint(v)
}

func trimmed(list []string) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = strings.TrimSpace(s)
	}
	return out
}
