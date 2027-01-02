package handler_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e *actionsEnv) exportSettings(t *testing.T, repoPath string) string {
	t.Helper()
	return e.get(t, repoPath+"/settings/export", e.r.owner.token, http.StatusOK)
}

func (e *actionsEnv) seedSettings(t *testing.T) {
	t.Helper()
	testutil.Exec(t, e.db, `UPDATE repositories SET allow_wiki = FALSE, allow_merge_commit = FALSE, allow_rebase_merge = TRUE, delete_branch_on_merge = TRUE WHERE id = $1`, e.r.id)
	testutil.Exec(t, e.db, `INSERT INTO labels (repo_id, name, color, description) VALUES ($1, 'zeta', '#ABCDEF', ''), ($1, 'Bug', '#d73a4a', 'A <b>bug</b>'), ($1, 'bug', '#fff', '')`, e.r.id)
	for _, form := range []url.Values{
		{"pattern": {"main"}, "require_review_count": {"2"}, "require_status_checks": {"ci/unit tests,ci/build"}, "require_signed_commits": {"true"}, "merge_queue": {"true"}, "merge_queue_builds": {"5"}, "merge_queue_timeout_minutes": {"90"}, "push_allowlist": {e.writer.name + "," + e.r.owner.name}},
		{"pattern": {"*"}, "block_force_push": {"true"}, "ignore_stale_approvals": {"false"}, "allow_admin_bypass": {"true"}, "merge_allowlist": {e.writer.name}},
	} {
		if rr := e.req(http.MethodPost, "/api/v1/repos"+e.r.path+"/branches/protections/", e.r.owner.token, form); rr.Code != http.StatusCreated {
			t.Fatalf("rule = %d: %s", rr.Code, rr.Body.String())
		}
	}
	for _, form := range []url.Values{
		{"pattern": {"v*"}, "restrict_creation": {"true"}, "create_allowlist": {e.writer.name}, "allow_workflows": {"true"}},
		{"pattern": {"*"}, "move_allowlist": {e.writer.name}, "allow_admin_bypass": {"true"}},
	} {
		if rr := e.req(http.MethodPost, "/api/v1/repos"+e.r.path+"/tag-protections/", e.r.owner.token, form); rr.Code != http.StatusCreated {
			t.Fatalf("tag rule = %d: %s", rr.Code, rr.Body.String())
		}
	}
	push := url.Values{"max_file_mb": {"2048"}, "protected_paths": {"deploy/**\n.cloudzilla/**"}, "allowlist": {e.writer.name}, "commit_message_pattern": {"^fix: "}}
	if rr := e.req(http.MethodPut, "/api/v1/repos"+e.r.path+"/push-rules", e.r.owner.token, push); rr.Code != http.StatusOK {
		t.Fatalf("push rules = %d: %s", rr.Code, rr.Body.String())
	}
	base := e.createEnvironment(t, "Production")
	form := url.Values{"wait_minutes": {"10"}, "require_review": {"on"}, "block_self_approval": {"on"}, "reviewers": {e.writer.name}, "restrict_refs": {"on"}, "branches": {"release/*\n!release/old"}, "tags": {"v*"}}
	if rr := e.req(http.MethodPost, base, e.r.owner.token, form); rr.Code >= 400 || rr.Header().Get("HX-Retarget") != "" {
		t.Fatalf("environment = %d: %s", rr.Code, rr.Body.String())
	}
	testutil.Exec(t, e.db, `INSERT INTO repo_contribution_levels (repo_id, pull_requests, comments) VALUES ($1, 'approved', 'writers')`, e.r.id)
	testutil.Exec(t, e.db, `INSERT INTO repo_approved_contributors (repo_id, user_id) VALUES ($1, $2)`, e.r.id, e.writer.id)
}

func TestExportSettings_WritesEveryFieldInAStableOrder(t *testing.T) {
	e := newActionsEnv(t)
	e.seedSettings(t)

	rr := e.req(http.MethodGet, e.r.path+"/settings/export", e.r.owner.token, nil)
	wantCode(t, rr, http.StatusOK)
	if got := rr.Header().Get("Content-Disposition"); got != `attachment; filename="`+e.r.name+`-settings.json"` {
		t.Errorf("Content-Disposition = %q", got)
	}
	body := rr.Body.String()
	var f model.RepoSettingsFile
	if err := json.Unmarshal([]byte(body), &f); err != nil {
		t.Fatal(err)
	}
	want := model.RepoSettingsFile{
		Version:      1,
		Features:     &model.FeatureSettings{Issues: true, Discussions: true, Projects: true, CodeNavigation: true},
		PullRequests: &model.PullRequestSettings{AllowFastForward: true, AllowSquashMerge: true, AllowRebaseMerge: true, DeleteBranchOnMerge: true},
		Labels:       []model.LabelSettings{{Name: "Bug", Color: "#d73a4a", Description: "A <b>bug</b>"}, {Name: "bug", Color: "#fff"}, {Name: "zeta", Color: "#ABCDEF"}},
		BranchRules: []model.BranchRuleSettings{
			{Pattern: "main", RequireReviewCount: 2, RequireStatusChecks: []string{"ci/build", "ci/unit tests"}, IgnoreStaleApprovals: true,
				MergeQueue: true, MergeQueueBuilds: 5, MergeQueueTimeout: 90,
				RequireSignedCommits: true, RestrictPushes: true, PushAllowlist: f.BranchRules[0].PushAllowlist, MergeAllowlist: []string{}},
			{Pattern: "*", RequireStatusChecks: []string{}, BlockForcePush: true, AllowAdminBypass: true, MergeQueueBuilds: 3, MergeQueueTimeout: 60, PushAllowlist: []string{},
				RestrictMerges: true, MergeAllowlist: []string{e.writer.name}},
		},
		TagRules: []model.TagRuleSettings{
			{Pattern: "v*", RestrictCreation: true, CreateAllowlist: []string{e.writer.name}, AllowWorkflows: true, MoveAllowlist: []string{}},
			{Pattern: "*", CreateAllowlist: []string{}, MoveAllowlist: []string{e.writer.name}, AllowAdminBypass: true},
		},
		PushRules: &model.PushRuleSettings{MaxFileBytes: 2 << 30, ProtectedPaths: []string{"deploy/**", ".cloudzilla/**"},
			Allowlist: []string{e.writer.name}, CommitMessagePattern: "^fix: "},
		Environments: []model.EnvironmentSettings{{Name: "Production", WaitMinutes: 10, RequireReview: true, Reviewers: []string{e.writer.name},
			BlockSelfApproval: true, RestrictRefs: true, BranchPatterns: []string{"release/*", "!release/old"}, TagPatterns: []string{"v*"}}},
		Contributions: &model.ContributionFileSettings{PullRequests: "approved", Issues: "everyone", Discussions: "writers", Comments: "writers", DeletionRequests: true,
			ApprovedContributors: []string{e.writer.name}},
	}
	if !reflect.DeepEqual(f, want) {
		t.Errorf("export = %s", body)
	}
	if len(f.BranchRules[0].PushAllowlist) != 2 {
		t.Errorf("push allowlist = %v", f.BranchRules[0].PushAllowlist)
	}
	mustContain(t, body, `"restrict_merges": false`, `"tag_patterns"`, "A <b>bug</b>")
	if again := e.exportSettings(t, e.r.path); again != body {
		t.Error("two exports of the same settings differ")
	}

	rules := e.req(http.MethodGet, e.r.path+"/settings/export?only=branches", e.r.owner.token, nil)
	if got := rules.Header().Get("Content-Disposition"); !strings.Contains(got, e.r.name+"-branch-rules.json") {
		t.Errorf("Content-Disposition = %q", got)
	}
	var only map[string]json.RawMessage
	if err := json.Unmarshal(rules.Body.Bytes(), &only); err != nil || len(only) != 2 || only["branch_rules"] == nil || only["version"] == nil {
		t.Errorf("branches export = %s, %v", rules.Body.String(), err)
	}
	e.get(t, e.r.path+"/settings/export?only=labels", e.r.owner.token, http.StatusBadRequest)
}

func TestExportSettings_OfAnEmptyRepositoryHasEmptyLists(t *testing.T) {
	e := newActionsEnv(t)
	mustContain(t, e.exportSettings(t, e.r.path), `"labels": []`, `"branch_rules": []`, `"tag_rules": []`, `"protected_paths": []`, `"environments": []`, `"approved_contributors": []`)
}

func TestExportSettings_LeavesOutWhatIsNotASetting(t *testing.T) {
	e := newActionsEnv(t)
	e.seedSettings(t)
	const marker = "leakmarker"
	env := e.r.path + "/settings/environments/production"
	if rr := e.req(http.MethodPost, env+"/secrets", e.r.owner.token, url.Values{"name": {"LEAKMARKER_ENV"}, "value": {marker}}); rr.Code != http.StatusOK {
		t.Fatalf("environment secret = %d", rr.Code)
	}
	if rr := e.req(http.MethodPost, e.r.path+"/settings/secrets", e.r.owner.token, url.Values{"name": {"LEAKMARKER_REPO"}, "value": {marker}}); rr.Code != http.StatusOK {
		t.Fatalf("secret = %d", rr.Code)
	}
	testutil.Exec(t, e.db, `UPDATE repositories SET description = $2, website = 'https://leakmarker.example', is_template = TRUE WHERE id = $1`, e.r.id, marker)
	testutil.Exec(t, e.db, `INSERT INTO webhooks (repo_id, url, secret, events) VALUES ($1, 'https://leakmarker.example/hook', $2, '{push}')`, e.r.id, marker)
	testutil.Exec(t, e.db, `INSERT INTO deploy_keys (repo_id, title, public_key, fingerprint) VALUES ($1, $2, $3, $3)`, e.r.id, marker, marker+testutil.UniqueSuffix(t))
	testutil.Exec(t, e.db, `INSERT INTO push_mirrors (repo_id, remote_url, auth_username, interval_seconds, next_sync_at) VALUES ($1, 'https://leakmarker.example/x.git', $2, 3600, NOW() + INTERVAL '1 day')`, e.r.id, marker)
	testutil.Exec(t, e.db, `INSERT INTO ci_runners (scope, repo_id, name, token_hash) VALUES ('repository', $1, $2, $3)`, e.r.id, marker, testutil.UniqueSuffix(t))
	testutil.Exec(t, e.db, `INSERT INTO permissions (user_id, repo_id, role) VALUES ($1, $2, 'reader')`, e.reader.id, e.r.id)
	testutil.Exec(t, e.db, `INSERT INTO repo_bans (repo_id, user_id) VALUES ($1, $2)`, e.r.id, e.reader.id)

	body := e.exportSettings(t, e.r.path)
	mustNotContain(t, strings.ToLower(body), marker, e.reader.name, "default_branch", "visibility", "private", "template", "archived", `"id"`, "created_at")
}

func TestExportSettings_OnlyForAManager(t *testing.T) {
	e := newActionsEnv(t)
	path := e.r.path + "/settings/export"
	e.get(t, path, e.writer.token, http.StatusForbidden)
	e.get(t, path, e.reader.token, http.StatusForbidden)
	if rr := e.req(http.MethodGet, path, "", nil); rr.Code != http.StatusSeeOther && rr.Code != http.StatusFound && rr.Code != http.StatusUnauthorized {
		t.Errorf("signed out = %d", rr.Code)
	}
	testutil.Exec(t, e.db, `UPDATE repositories SET private = TRUE WHERE id = $1`, e.r.id)
	e.get(t, path, e.reader.token, http.StatusNotFound)
}
