package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type settingsPlanEnv struct {
	*grantEnv
	svc  *service.RepoSettingsFileService
	repo *model.Repository
}

func newSettingsPlanEnv(t *testing.T) *settingsPlanEnv {
	t.Helper()
	g := newGrantEnv(t)
	repo, err := store.NewRepoStore(g.db).GetByID(context.Background(), g.private.ID)
	if err != nil {
		t.Fatal(err)
	}
	return &settingsPlanEnv{grantEnv: g, repo: repo,
		svc: service.NewRepoSettingsFileService(store.NewRepoSettingsStore(g.db), store.NewUserStore(g.db), store.NewTeamStore(g.db), g.repos)}
}

func (e *settingsPlanEnv) plan(t *testing.T, file string, replace bool) *model.SettingsPlan {
	t.Helper()
	p, err := e.svc.Preview(context.Background(), e.repo, e.ownerID, service.SettingsImport{File: []byte(file), Replace: replace})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	return p
}

func (e *settingsPlanEnv) refused(t *testing.T, file, want string) {
	t.Helper()
	_, err := e.svc.Preview(context.Background(), e.repo, e.ownerID, service.SettingsImport{File: []byte(file)})
	var bad *service.SettingsFileError
	if !errors.As(err, &bad) || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func (e *settingsPlanEnv) seedStored(t *testing.T) {
	t.Helper()
	testutil.Exec(t, e.db, `INSERT INTO labels (repo_id, name, color, description) VALUES ($1, 'bug', '#d73a4a', 'Broken'), ($1, 'old', '#111111', '')`, e.repo.ID)
	testutil.Exec(t, e.db, `INSERT INTO branch_protections (repo_id, pattern, require_review_count, require_status_checks) VALUES ($1, 'main', 1, '{ci/build}'), ($1, 'v1', 0, '{}')`, e.repo.ID)
	testutil.Exec(t, e.db, `INSERT INTO tag_protections (repo_id, pattern) VALUES ($1, 'v*'), ($1, 'old-*')`, e.repo.ID)
	testutil.Exec(t, e.db, `INSERT INTO repo_push_rules (repo_id, max_file_bytes, commit_message_pattern) VALUES ($1, 1000, '^fix: ')`, e.repo.ID)
	testutil.Exec(t, e.db, `INSERT INTO ci_environments (repo_id, name, wait_minutes, restrict_refs, branch_patterns) VALUES ($1, 'Production', 5, TRUE, '["main"]'), ($1, 'staging', 0, FALSE, '[]')`, e.repo.ID)
}

func planItem(t *testing.T, p *model.SettingsPlan, section, name string) model.SettingsPlanItem {
	t.Helper()
	for _, s := range p.Sections {
		if s.Key != section {
			continue
		}
		for _, it := range s.Items {
			if it.Name == name {
				return it
			}
		}
	}
	t.Fatalf("no %s %q in %+v", section, name, p.Sections)
	return model.SettingsPlanItem{}
}

func wantItem(t *testing.T, p *model.SettingsPlan, section, name string, change model.SettingsChange, details ...string) {
	t.Helper()
	it := planItem(t, p, section, name)
	if it.Change != change || !slices.Equal(it.Details, details) {
		t.Errorf("%s %s = %s %q, want %s %q", section, name, it.Change, it.Details, change, details)
	}
}

const everySection = `{"version": 1,
	"features": {"wiki": false},
	"pull_requests": {"allow_squash_merge": false},
	"labels": [{"name": "bug", "color": "#ff0000"}, {"name": "Bug"}],
	"branch_rules": [{"pattern": "main", "require_review_count": 2}, {"pattern": "release/*"}],
	"tag_rules": [{"pattern": "v*", "allow_admin_bypass": true}, {"pattern": "rc-*", "create_allowlist": []}],
	"push_rules": {"max_file_bytes": 3145728, "protected_paths": ["deploy/**"]},
	"environments": [{"name": "PRODUCTION", "wait_minutes": 10}, {"name": "preview"}],
	"contributions": {"issues": "approved"}}`

func TestSettingsPlan_StatesInEverySection(t *testing.T) {
	e := newSettingsPlanEnv(t)
	e.seedStored(t)
	p := e.plan(t, everySection, false)

	wantItem(t, p, "features", "Wiki", model.SettingsChangeChanged, "On → off")
	wantItem(t, p, "features", "Issues, discussions, projects, code navigation", model.SettingsChangeUnchanged)
	wantItem(t, p, "pull_requests", "Merge methods", model.SettingsChangeChanged, "Squash: on → off")
	wantItem(t, p, "pull_requests", "Delete head branch after merge", model.SettingsChangeUnchanged)
	wantItem(t, p, "labels", "bug", model.SettingsChangeChanged, "Color: #d73a4a → #ff0000")
	wantItem(t, p, "labels", "Bug", model.SettingsChangeNew)
	wantItem(t, p, "labels", "old", model.SettingsChangeNotInFile)
	wantItem(t, p, "branch_rules", "main", model.SettingsChangeChanged, "Required reviews: 1 → 2")
	wantItem(t, p, "branch_rules", "release/*", model.SettingsChangeNew, "Force push blocked")
	wantItem(t, p, "branch_rules", "v1", model.SettingsChangeNotInFile)
	wantItem(t, p, "tag_rules", "v*", model.SettingsChangeChanged, "Admins bypass: off → on")
	wantItem(t, p, "tag_rules", "rc-*", model.SettingsChangeNew, "Create: everyone with write access", "Move or delete: nobody")
	wantItem(t, p, "tag_rules", "old-*", model.SettingsChangeNotInFile)
	wantItem(t, p, "push_rules", "Largest file size", model.SettingsChangeChanged, "1000 bytes → 3 MB")
	wantItem(t, p, "push_rules", "Protected paths", model.SettingsChangeChanged, "none → deploy/**")
	wantItem(t, p, "push_rules", "Commit message pattern", model.SettingsChangeUnchanged)
	wantItem(t, p, "environments", "Production", model.SettingsChangeChanged, "Wait minutes: 5 → 10")
	wantItem(t, p, "environments", "preview", model.SettingsChangeNew, "Branches: main")
	wantItem(t, p, "environments", "staging", model.SettingsChangeNotInFile)
	wantItem(t, p, "contributions", "Open issues", model.SettingsChangeChanged, "everyone who can read → write access and approved contributors")
	if p.Changes != 13 || p.Removals != 0 {
		t.Errorf("changes = %d, removals = %d", p.Changes, p.Removals)
	}

	if p = e.plan(t, everySection, true); p.Changes != 13 || p.Removals != 4 {
		t.Errorf("with removal: changes = %d, removals = %d", p.Changes, p.Removals)
	}
	wantItem(t, p, "branch_rules", "v1", model.SettingsChangeRemoved)
}

func TestSettingsPlan_LeavesMissingSectionsAlone(t *testing.T) {
	e := newSettingsPlanEnv(t)
	e.seedStored(t)
	p := e.plan(t, `{"version": 1, "labels": []}`, true)
	if len(p.Sections) != 1 || p.Removals != 2 {
		t.Errorf("sections = %+v", p.Sections)
	}
	if p = e.plan(t, `{"version": 1}`, true); len(p.Sections) != 0 || p.Changes+p.Removals != 0 {
		t.Errorf("empty file plans %+v", p)
	}
}

func TestSettingsPlan_BranchScopeReadsOnlyTheRules(t *testing.T) {
	e := newSettingsPlanEnv(t)
	e.seedStored(t)
	in := service.SettingsImport{File: []byte(everySection), Scope: service.SettingsFileBranches}
	p, err := e.svc.Preview(context.Background(), e.repo, e.ownerID, in)
	if err != nil || len(p.Sections) != 1 || p.Sections[0].Key != "branch_rules" {
		t.Fatalf("plan = %+v, %v", p, err)
	}
	in.File = []byte(`{"version": 1, "labels": []}`)
	if _, err := e.svc.Preview(context.Background(), e.repo, e.ownerID, in); err == nil || !strings.Contains(err.Error(), "no branch_rules") {
		t.Errorf("error = %v", err)
	}
}

func TestSettingsPlan_OwnExportChangesNothing(t *testing.T) {
	e := newSettingsPlanEnv(t)
	e.seedStored(t)
	outsider, _ := e.seedUser(t)
	foreignOrg := "other_" + e.suffix
	var orgID, teamID int64
	if err := e.db.QueryRow(`INSERT INTO organizations (name) VALUES ($1) RETURNING id`, foreignOrg).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	testutil.DeleteOrgOnCleanup(t, e.db, orgID)
	if err := e.db.QueryRow(`INSERT INTO teams (org_id, name, slug) VALUES ($1, 'Core', 'core') RETURNING id`, orgID).Scan(&teamID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `UPDATE branch_protections SET restrict_pushes = TRUE, restrict_merges = TRUE WHERE repo_id = $1 AND pattern = 'main'`, e.repo.ID)
	testutil.Exec(t, e.db, `INSERT INTO branch_protection_allowances (protection_id, kind, team_id) SELECT id, 'push', $2 FROM branch_protections WHERE repo_id = $1 AND pattern = 'main'`, e.repo.ID, teamID)
	testutil.Exec(t, e.db, `INSERT INTO tag_protection_allowances (protection_id, kind, team_id) SELECT id, 'move', $2 FROM tag_protections WHERE repo_id = $1 AND pattern = 'v*'`, e.repo.ID, teamID)
	testutil.Exec(t, e.db, `INSERT INTO repo_push_rule_allowances (repo_id, team_id) VALUES ($1, $2)`, e.repo.ID, teamID)
	testutil.Exec(t, e.db, `UPDATE ci_environments SET require_review = TRUE WHERE repo_id = $1`, e.repo.ID)
	testutil.Exec(t, e.db, `INSERT INTO ci_environment_reviewers (environment_id, user_id) SELECT id, $2 FROM ci_environments WHERE repo_id = $1 AND name = 'staging'`, e.repo.ID, outsider)

	_, data, err := e.svc.Export(context.Background(), e.repo, e.ownerID, service.SettingsFileAll)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), foreignOrg+"/core") {
		t.Fatalf("export = %s", data)
	}
	p := e.plan(t, string(data), true)
	if p.Changes != 0 || p.Removals != 0 {
		t.Errorf("own export plans %+v", p.Sections)
	}
}

func TestSettingsPlan_NamesWhoIsLeftOut(t *testing.T) {
	e := newSettingsPlanEnv(t)
	outsider, outsiderName := e.seedUser(t)
	_ = outsider
	team := e.orgName + "/" + e.team(t, e.repo, model.RoleWriter)
	file := fmt.Sprintf(`{"version": 1,
		"branch_rules": [
			{"pattern": "main", "push_allowlist": ["ghost-one", %q, "elsewhere/core"], "merge_allowlist": [%q]},
			{"pattern": "dev", "restrict_pushes": true, "push_allowlist": []}],
		"environments": [{"name": "prod", "require_review": true, "reviewers": [%q]}]}`,
		e.orgName+"/nobody", "@"+team, outsiderName)
	p := e.plan(t, file, false)

	main := planItem(t, p, "branch_rules", "main")
	text := strings.Join(main.Warnings, "\n")
	for _, want := range []string{"There is no user ghost-one here.", "There is no team " + e.orgName + "/nobody here.",
		"elsewhere/core is not a team of this repository's organization.", "Nobody is on the push list, so every push is refused."} {
		if !strings.Contains(text, want) {
			t.Errorf("warnings %q miss %q", text, want)
		}
	}
	if strings.Contains(text, "merge list") || !slices.Contains(main.Details, "Merge: "+team) || !slices.Contains(main.Details, "Push: nobody") {
		t.Errorf("main = %+v", main)
	}
	if dev := planItem(t, p, "branch_rules", "dev"); len(dev.Warnings) != 1 {
		t.Errorf("dev = %+v", dev)
	}
	prod := strings.Join(planItem(t, p, "environments", "prod").Warnings, "\n")
	if !strings.Contains(prod, outsiderName+" can't read this repository.") || !strings.Contains(prod, "nobody can approve") {
		t.Errorf("prod warnings = %q", prod)
	}
}

func TestSettingsPlan_AListNeedsItsRestriction(t *testing.T) {
	e := newSettingsPlanEnv(t)
	e.refused(t, `{"version": 1, "branch_rules": [{"pattern": "main", "restrict_pushes": false, "push_allowlist": ["ada"]}]}`,
		"branch_rules[0].restrict_pushes is false")
	e.refused(t, `{"version": 1, "branch_rules": [{"pattern": "main", "restrict_merges": false, "merge_allowlist": ["ada"]}]}`,
		"branch_rules[0].restrict_merges is false")
}

func TestSettingsPlan_AnEarlierRuleHidesANewOne(t *testing.T) {
	e := newSettingsPlanEnv(t)
	testutil.Exec(t, e.db, `INSERT INTO branch_protections (repo_id, pattern) VALUES ($1, '*')`, e.repo.ID)
	file := `{"version": 1, "branch_rules": [{"pattern": "main"}]}`
	if got := planItem(t, e.plan(t, file, false), "branch_rules", "main").Warnings; len(got) != 1 || !strings.Contains(got[0], "The rule * comes first") {
		t.Errorf("warnings = %q", got)
	}
	if got := planItem(t, e.plan(t, file, true), "branch_rules", "main").Warnings; len(got) != 0 {
		t.Errorf("warnings with * removed = %q", got)
	}
}

func TestSettingsPlan_SaysThatTheOrderStays(t *testing.T) {
	e := newSettingsPlanEnv(t)
	testutil.Exec(t, e.db, `INSERT INTO branch_protections (repo_id, pattern) VALUES ($1, '*')`, e.repo.ID)
	testutil.Exec(t, e.db, `INSERT INTO branch_protections (repo_id, pattern) VALUES ($1, 'main')`, e.repo.ID)
	p := e.plan(t, `{"version": 1, "branch_rules": [{"pattern": "main"}, {"pattern": "*"}]}`, false)
	if got := planItem(t, p, "branch_rules", "main").Warnings; len(got) != 1 || !strings.Contains(got[0], "* still comes first here") {
		t.Errorf("warnings = %q", got)
	}
	p = e.plan(t, `{"version": 1, "branch_rules": [{"pattern": "*"}, {"pattern": "main"}]}`, false)
	if got := planItem(t, p, "branch_rules", "main").Warnings; len(got) != 0 {
		t.Errorf("warnings in the stored order = %q", got)
	}
}

func TestSettingsPlan_SeesAChangeInEveryField(t *testing.T) {
	e := newSettingsPlanEnv(t)
	e.seedStored(t)
	_, data, err := e.svc.Export(context.Background(), e.repo, e.ownerID, service.SettingsFileAll)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]any
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	ownerName := ""
	if err := e.db.QueryRow(`SELECT username FROM users WHERE id = $1`, e.ownerID).Scan(&ownerName); err != nil {
		t.Fatal(err)
	}
	for section, key := range map[string]string{"labels": "name", "branch_rules": "pattern", "tag_rules": "pattern", "environments": "name"} {
		item := file[section].([]any)[0].(map[string]any)
		for field, v := range item {
			if field == key {
				continue
			}
			var other any
			switch v := v.(type) {
			case bool:
				other = !v
			case float64:
				other = v + 1
			case string:
				other = "#123456"
			case []any:
				other = []any{ownerName}
			}
			one, err := json.Marshal(map[string]any{"version": 1, section: []any{map[string]any{key: item[key], field: other}}})
			if err != nil {
				t.Fatal(err)
			}
			if p := e.plan(t, string(one), false); p.Changes != 1 {
				t.Errorf("%s.%s: %s plans %+v", section, field, one, p.Sections)
			}
		}
	}
}

func TestSettingsPlan_SeesAChangeInEveryPushRule(t *testing.T) {
	e := newSettingsPlanEnv(t)
	e.seedStored(t)
	var owner string
	if err := e.db.QueryRow(`SELECT username FROM users WHERE id = $1`, e.ownerID).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	for field, value := range map[string]string{
		"max_file_bytes": "2147483648", "protected_paths": `["none"]`, "allowlist": `["` + owner + `"]`, "commit_message_pattern": `""`, "allow_admin_bypass": "true",
	} {
		if p := e.plan(t, `{"version": 1, "push_rules": {"`+field+`": `+value+`}}`, true); p.Changes != 1 || p.Removals != 0 {
			t.Errorf("%s: %s plans %+v", field, value, p.Sections)
		}
	}
}

func TestSettingsPlan_ARuleListThatLosesItsLastNameStaysClosed(t *testing.T) {
	e := newSettingsPlanEnv(t)
	p := e.plan(t, `{"version": 1,
		"tag_rules": [{"pattern": "v*", "create_allowlist": ["ghost-one"], "allow_workflows": true, "move_allowlist": ["ghost-two"]}],
		"push_rules": {"protected_paths": ["deploy/**"], "allowlist": ["ghost-three"], "allow_admin_bypass": true}}`, false)
	tag := planItem(t, p, "tag_rules", "v*")
	if !slices.Contains(tag.Details, "Create: nobody") || !slices.Contains(tag.Details, "Move or delete: nobody") {
		t.Errorf("tag rule = %q", tag.Details)
	}
	text := strings.Join(tag.Warnings, "\n") + strings.Join(planItem(t, p, "push_rules", "Who can change protected paths").Warnings, "\n")
	for _, want := range []string{"There is no user ghost-one here.", "only Workflows can create a tag it covers.", "There is no user ghost-two here.",
		"no tag it covers can be moved or deleted.", "There is no user ghost-three here.", "nobody can change a protected path. Repository admins can still bypass"} {
		if !strings.Contains(text, want) {
			t.Errorf("warnings %q miss %q", text, want)
		}
	}
}

func TestSettingsPlan_AnEarlierTagRuleCoversANewOne(t *testing.T) {
	e := newSettingsPlanEnv(t)
	testutil.Exec(t, e.db, `INSERT INTO tag_protections (repo_id, pattern) VALUES ($1, 'v*'), ($1, 'rc?')`, e.repo.ID)
	p := e.plan(t, `{"version": 1, "tag_rules": [{"pattern": "v1.0"}, {"pattern": "v*.*.*"}, {"pattern": "v*/x"}, {"pattern": "rc*"}, {"pattern": "rc1"}]}`, false)
	for pattern, first := range map[string]string{"v1.0": "v*", "v*.*.*": "v*", "v*/x": "", "rc*": "", "rc1": "rc?"} {
		got := strings.Join(planItem(t, p, "tag_rules", pattern).Warnings, "\n")
		if first == "" && got != "" || first != "" && !strings.Contains(got, "The rule "+first+" comes first") {
			t.Errorf("%s warns %q, want %q named", pattern, got, first)
		}
	}
}

func TestSettingsPlan_RefusesWhatTheFormsRefuse(t *testing.T) {
	e := newSettingsPlanEnv(t)
	for file, want := range map[string]string{
		`{"version": 1, "pull_requests": {"allow_fast_forward": false, "allow_merge_commit": false, "allow_squash_merge": false, "allow_rebase_merge": false}}`: "pull_requests: ",
		`{"version": 1, "labels": [{"name": "x", "color": "red"}]}`:                                                 "labels[0].color",
		`{"version": 1, "branch_rules": [{"pattern": "dev", "merge_queue": true}]}`:                                 "at least one required status check",
		`{"version": 1, "branch_rules": [{"pattern": "dev", "merge_queue_builds": 11}]}`:                            "merge_queue_builds",
		`{"version": 1, "branch_rules": [{"pattern": "main", "require_review_count": -1}]}`:                         "branch_rules[0].require_review_count",
		`{"version": 1, "branch_rules": [{"pattern": "[a"}]}`:                                                       "branch_rules[0].pattern",
		`{"version": 1, "tag_rules": [{"pattern": "[a"}]}`:                                                          "Line 1: tag_rules[0].pattern",
		`{"version": 1, "tag_rules": [{"pattern": "v*", "restrict_creation": false, "create_allowlist": ["ada"]}]}`: "tag_rules[0].restrict_creation is false",
		"{\"version\": 1, \"push_rules\": {\n\"max_file_bytes\": 2147483649}}":                                      "Line 2: push_rules.max_file_bytes: The largest file size",
		`{"version": 1, "push_rules": {"protected_paths": ["/deploy"]}}`:                                            "push_rules.protected_paths: /deploy",
		`{"version": 1, "push_rules": {"commit_message_pattern": "("}}`:                                             "push_rules.commit_message_pattern",
		"{\"version\": 1, \"contributions\": {\n\"issues\": \"nobody\"}}":                                           "Line 2: contributions.issues must be everyone, approved or writers",
		`{"version": 1, "environments": [{"name": "-x"}]}`:                                                          "environments[0].name",
		`{"version": 1, "environments": [{"name": "x", "wait_minutes": 99999}]}`:                                    "environments[0].wait_minutes: The wait timer",
		`{"version": 1, "environments": [{"name": "x", "branch_patterns": []}]}`:                                    "environments[0]: Name at least one branch",
		`{"version": 1, "environments": [{"name": "x", "reviewers": ["a","b","c","d","e","f","g"]}]}`:               "environments[0].reviewers",
	} {
		e.refused(t, file, want)
	}
}

func TestSettingsPlan_LimitsTheResult(t *testing.T) {
	e := newSettingsPlanEnv(t)
	testutil.Exec(t, e.db, `INSERT INTO ci_environments (repo_id, name) SELECT $1, 'e' || g FROM generate_series(1, 50) g`, e.repo.ID)
	file := `{"version": 1, "environments": [{"name": "one-more"}]}`
	e.refused(t, file, "would have 51 environments; it can have 50")
	if p := e.plan(t, file, true); p.Removals != 50 {
		t.Errorf("removals = %d", p.Removals)
	}
}

func TestSettingsPlan_DigestFollowsFileOptionAndSettings(t *testing.T) {
	e := newSettingsPlanEnv(t)
	e.seedStored(t)
	file := `{"version": 1, "branch_rules": [{"pattern": "main"}]}`
	first := e.plan(t, file, false).Digest
	if again := e.plan(t, file, false).Digest; again != first {
		t.Error("the digest of the same plan changed")
	}
	if e.plan(t, file+" ", false).Digest == first {
		t.Error("another file has the same digest")
	}
	if e.plan(t, file, true).Digest == first {
		t.Error("the remove option does not change the digest")
	}
	testutil.Exec(t, e.db, `UPDATE labels SET color = '#222222' WHERE repo_id = $1`, e.repo.ID)
	if e.plan(t, file, false).Digest != first {
		t.Error("a section outside the file changed the digest")
	}
	testutil.Exec(t, e.db, `UPDATE branch_protections SET require_signed_commits = TRUE WHERE repo_id = $1 AND pattern = 'v1'`, e.repo.ID)
	if e.plan(t, file, false).Digest == first {
		t.Error("a changed rule kept the digest")
	}
}

func TestSettingsPlan_OnlyForAManager(t *testing.T) {
	e := newSettingsPlanEnv(t)
	_, err := e.svc.Preview(context.Background(), e.repo, e.member(t), service.SettingsImport{File: []byte(`{"version": 1}`)})
	if !errors.Is(err, service.ErrForbidden) {
		t.Errorf("error = %v", err)
	}
}
