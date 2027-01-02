package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e *actionsEnv) importInto(t *testing.T, repo *model.Repository, file string, replace bool) *model.SettingsPlan {
	t.Helper()
	ctx := context.Background()
	in := service.SettingsImport{File: []byte(file), Replace: replace}
	p, err := e.svcs.RepoSettingsFile.Preview(ctx, repo, e.r.owner.id, in)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if p, err = e.svcs.RepoSettingsFile.Import(ctx, repo, e.r.owner.id, e.r.owner.name, in, p.Digest); err != nil {
		t.Fatalf("import: %v", err)
	}
	return p
}

func (e *actionsEnv) importSettings(t *testing.T, file string, replace bool) *model.SettingsPlan {
	t.Helper()
	return e.importInto(t, e.repo(t), file, replace)
}

func (e *actionsEnv) importAudits(t *testing.T, repoID int64) []string {
	t.Helper()
	rows, err := e.db.Query(`SELECT metadata FROM audit_log WHERE action = 'repo.settings.import' AND target_id = $1 ORDER BY id`, repoID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var meta string
		if err := rows.Scan(&meta); err != nil {
			t.Fatal(err)
		}
		out = append(out, meta)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestImportSettings_ExportsTheSameFileFromTheOtherRepository(t *testing.T) {
	e := newActionsEnv(t)
	e.seedSettings(t)
	file := e.exportSettings(t, e.r.path)

	id := testutil.SeedRepo(t, e.db, e.r.owner.id, e.r.owner.name, testutil.UniqueSuffix(t))
	other, err := e.svcs.Repo.GetByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	e.importInto(t, other, file, true)
	path := "/" + other.OwnerName + "/" + other.Name
	if got := e.exportSettings(t, path); got != file {
		t.Errorf("export after import = %s\nwant %s", got, file)
	}
	if p := e.importInto(t, other, file, true); p.Changes+p.Removals != 0 {
		t.Errorf("a second import changed %+v", p.Sections)
	}
	if got := e.importAudits(t, id); len(got) != 1 {
		t.Errorf("audit events = %v, want one for the import that changed something", got)
	}
}

func TestImportSettings_AFailureInTheLastSectionChangesNothing(t *testing.T) {
	e := newActionsEnv(t)
	e.seedSettings(t)
	before := e.exportSettings(t, e.r.path)
	ctx, settings := context.Background(), store.NewRepoSettingsStore(e.db)
	stored, err := settings.Load(ctx, e.r.id)
	if err != nil {
		t.Fatal(err)
	}
	nobody := int64(-1)
	err = settings.Apply(ctx, e.r.id, stored, store.RepoSettingsChanges{
		Features:           &model.FeatureSettings{},
		PullRequests:       &model.PullSettings{AllowMergeCommit: true},
		NewLabels:          []model.Label{{RepoID: e.r.id, Name: "new", Color: "#111111"}},
		RemovedLabels:      stored.Labels[:1],
		RemovedBranchRules: stored.BranchRules,
		NewEnvironments: []model.CIEnvironment{{RepoID: e.r.id, Name: "last",
			CIEnvironmentRules: model.CIEnvironmentRules{Reviewers: []model.BranchAllowance{{UserID: &nobody}}}}},
	})
	if !errors.Is(err, store.ErrRepoSettingsChanged) {
		t.Errorf("error = %v", err)
	}
	if got := e.exportSettings(t, e.r.path); got != before {
		t.Errorf("settings after the failure = %s", got)
	}
}

func TestImportSettings_AStaleDigestAppliesNothing(t *testing.T) {
	e := newActionsEnv(t)
	e.seedSettings(t)
	ctx := context.Background()
	in := service.SettingsImport{File: []byte(`{"version": 1, "branch_rules": [{"pattern": "main", "require_review_count": 5}]}`)}
	p, err := e.svcs.RepoSettingsFile.Preview(ctx, e.repo(t), e.r.owner.id, in)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `UPDATE branch_protections SET require_review_count = 3 WHERE repo_id = $1 AND pattern = 'main'`, e.r.id)
	before := e.exportSettings(t, e.r.path)
	again, err := e.svcs.RepoSettingsFile.Import(ctx, e.repo(t), e.r.owner.id, e.r.owner.name, in, p.Digest)
	if !errors.Is(err, service.ErrSettingsPlanStale) || again == nil || again.Digest == p.Digest {
		t.Fatalf("import = %+v, %v", again, err)
	}
	if got := e.exportSettings(t, e.r.path); got != before {
		t.Errorf("a stale import changed %s", got)
	}
	if got := e.importAudits(t, e.r.id); len(got) != 0 {
		t.Errorf("audit events = %v", got)
	}

	settings := store.NewRepoSettingsStore(e.db)
	stored, err := settings.Load(ctx, e.r.id)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `UPDATE labels SET color = '#010101' WHERE repo_id = $1`, e.r.id)
	if err := settings.Apply(ctx, e.r.id, stored, store.RepoSettingsChanges{Features: &model.FeatureSettings{}}); !errors.Is(err, store.ErrRepoSettingsChanged) {
		t.Errorf("apply over changed settings = %v", err)
	}
}

func TestImportSettings_UnknownNamesLeaveTheBranchClosed(t *testing.T) {
	for name, seed := range map[string]string{
		"a new rule":       ``,
		"an open rule":     `INSERT INTO branch_protections (repo_id, pattern, block_force_push) VALUES ($1, 'main', FALSE)`,
		"a restricted one": `INSERT INTO branch_protections (repo_id, pattern, block_force_push, restrict_pushes, restrict_merges) VALUES ($1, 'main', FALSE, TRUE, TRUE)`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newActionsEnv(t)
			if seed != "" {
				testutil.Exec(t, e.db, seed, e.r.id)
			}
			seedOpenPull(t, e.db, e.r.seededRepo)
			e.importSettings(t, `{"version": 1, "branch_rules": [{"pattern": "main", "push_allowlist": ["nobody-here"], "merge_allowlist": ["no-org/no-team"]}]}`, false)

			tip := branchHash(t, e.r.git, "main")
			c := testutil.NewPushClient(t, e.r.git)
			next := c.Commit(tip, map[string]string{"n.txt": "n\n"}, "next")
			refs := receivePackOf(t, e.h, e.r, c.Pack(), &packp.Command{Name: mainRef, Old: tip, New: next})
			if !strings.Contains(refs[mainRef], "not on the push allowlist") {
				t.Errorf("push = %q", refs[mainRef])
			}
			rr := requestAPIBody(e.h, http.MethodPatch, "/api/v1/repos"+e.r.path+"/pulls/1", e.r.owner.token, `{"state":"merged","merge_strategy":"merge"}`)
			if rr.Code < 400 || !strings.Contains(rr.Body.String(), "allowlist") {
				t.Errorf("merge = %d %s", rr.Code, rr.Body.String())
			}
			if got := branchHash(t, e.r.git, "main"); got != tip {
				t.Errorf("main moved to %s", got)
			}
		})
	}
}

func TestImportSettings_UnknownReviewersHoldTheDeployment(t *testing.T) {
	e := newClaimEnv(t)
	e.importSettings(t, `{"version": 1, "environments": [{"name": "production", "require_review": true, "reviewers": ["nobody-here"]}]}`, false)
	e.dispatch(t)
	if spec := e.claim(t, runnerapi.Protocol); spec != nil {
		t.Fatalf("claimed %+v without a review", spec)
	}

	e.importSettings(t, `{"version": 1, "environments": [{"name": "production", "require_review": false}]}`, false)
	if spec := e.claim(t, runnerapi.Protocol); spec == nil || spec.Secrets["ONLY"] != "production-only" {
		t.Errorf("after the review was turned off, claimed %+v", spec)
	}
}

func TestImportSettings_RemovingAnEnvironmentCancelsWhatWaitsForIt(t *testing.T) {
	e := newClaimEnv(t)
	e.importSettings(t, `{"version": 1, "environments": [{"name": "production", "require_review": true}]}`, false)
	e.dispatch(t)
	e.importSettings(t, `{"version": 1, "environments": []}`, true)
	var status string
	if err := e.db.QueryRow(`SELECT j.status FROM workflow_jobs j JOIN workflow_runs r ON r.id = j.run_id WHERE r.repo_id = $1 AND j.name = 'ship' ORDER BY j.id DESC LIMIT 1`, e.r.id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != string(model.CIStatusCancelled) {
		t.Errorf("the waiting deployment is %s", status)
	}
}

func TestImportSettings_KeepsWhatHangsOffAnItem(t *testing.T) {
	e := newClaimEnv(t)
	testutil.Exec(t, e.db, `INSERT INTO labels (repo_id, name, color, description) VALUES ($1, 'bug', '#d73a4a', '')`, e.r.id)
	testutil.Exec(t, e.db, `WITH i AS (INSERT INTO issues (repo_id, number, author_id, title) VALUES ($1, 1, $2, 'broken') RETURNING id)
		INSERT INTO issue_labels (issue_id, label_id) SELECT i.id, l.id FROM i, labels l WHERE l.repo_id = $1`, e.r.id, e.r.owner.id)
	e.importSettings(t, `{"version": 1, "labels": [{"name": "bug", "color": "#00ff00"}], "environments": [{"name": "PRODUCTION", "wait_minutes": 3}]}`, true)

	var color string
	var secrets, wait int
	if err := e.db.QueryRow(`SELECT l.color FROM issue_labels il JOIN labels l ON l.id = il.label_id WHERE l.repo_id = $1`, e.r.id).Scan(&color); err != nil || color != "#00ff00" {
		t.Errorf("label on the issue = %q, %v", color, err)
	}
	if err := e.db.QueryRow(`SELECT e.wait_minutes, COUNT(s.id) FROM ci_environments e JOIN ci_secrets s ON s.environment_id = e.id WHERE e.repo_id = $1 AND e.name = 'production' GROUP BY e.id`, e.r.id).
		Scan(&wait, &secrets); err != nil || wait != 3 || secrets != 2 {
		t.Errorf("environment waits %d with %d secrets, %v", wait, secrets, err)
	}
}

func TestImportSettings_RemovesOnlyWhenAsked(t *testing.T) {
	e := newActionsEnv(t)
	e.seedSettings(t)
	file := `{"version": 1, "branch_rules": [{"pattern": "main"}]}`
	before := e.exportSettings(t, e.r.path)
	e.importSettings(t, file, false)
	if got := e.exportSettings(t, e.r.path); got != before {
		t.Errorf("without the option = %s", got)
	}
	e.importSettings(t, file, true)
	var f model.RepoSettingsFile
	if err := json.Unmarshal([]byte(e.exportSettings(t, e.r.path)), &f); err != nil {
		t.Fatal(err)
	}
	if len(f.BranchRules) != 1 || f.BranchRules[0].Pattern != "main" || len(f.Labels) != 3 || len(f.Environments) != 1 {
		t.Errorf("with the option = %+v", f)
	}
}

func TestImportSettings_AuditsCountsAndRemovedNames(t *testing.T) {
	e := newActionsEnv(t)
	e.seedSettings(t)
	e.importSettings(t, `{"version": 1, "labels": [{"name": "fresh", "description": "private words"}, {"name": "zeta", "color": "#123456"}], "branch_rules": []}`, true)
	got := e.importAudits(t, e.r.id)
	if len(got) != 1 {
		t.Fatalf("audit events = %v", got)
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(got[0]), &meta); err != nil {
		t.Fatal(err)
	}
	want := `map[branch_rules:2 removed labels:1 new, 1 changed, 2 removed removed_branch_rules:[main *] removed_labels:[Bug bug]]`
	if fmt.Sprint(meta) != want {
		t.Errorf("metadata = %v, want %s", meta, want)
	}
}

func TestImportSettings_DisarmsAnAutoMergeItNoLongerAllows(t *testing.T) {
	e := newActionsEnv(t)
	id := seedOpenPull(t, e.db, e.r.seededRepo)
	testutil.Exec(t, e.db, `UPDATE pull_requests SET auto_merge_enabled = TRUE, auto_merge_strategy = 'squash', auto_merge_by = $2 WHERE id = $1`, id, e.r.owner.id)
	e.importSettings(t, `{"version": 1, "pull_requests": {"allow_squash_merge": false}}`, false)
	var armed bool
	if err := e.db.QueryRow(`SELECT auto_merge_enabled FROM pull_requests WHERE id = $1`, id).Scan(&armed); err != nil || armed {
		t.Errorf("auto-merge armed = %v, %v", armed, err)
	}
}

func TestImportSettings_TheRuleFormStillOpensOnAnEmptyList(t *testing.T) {
	e := newActionsEnv(t)
	e.seedSettings(t)
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM branch_protections WHERE repo_id = $1 AND pattern = 'main'`, e.r.id).Scan(&id); err != nil {
		t.Fatal(err)
	}
	rr := e.req(http.MethodPatch, fmt.Sprintf("/api/v1/repos%s/branches/protections/%d", e.r.path, id), e.r.owner.token,
		url.Values{"require_status_checks": {"ci"}, "push_allowlist": {""}, "merge_allowlist": {""}})
	if rr.Code >= 400 {
		t.Fatalf("save = %d %s", rr.Code, rr.Body.String())
	}
	var limited bool
	if err := e.db.QueryRow(`SELECT restrict_pushes FROM branch_protections WHERE id = $1`, id).Scan(&limited); err != nil || limited {
		t.Errorf("restrict_pushes = %v, %v", limited, err)
	}
}

func (e *actionsEnv) upload(t *testing.T, path, token, file string, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	if file != "" {
		part, err := mw.CreateFormFile("file", "my <b>.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(file)); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, e.r.path+"/settings/import"+path, &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("HX-Request", "true")
	r.Header.Set("HX-Current-URL", "http://localhost:8080"+e.r.path+"/settings")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, r)
	return rr
}

var digestField = regexp.MustCompile(`name="digest" value="([0-9a-f]+)"`)

func digestOf(t *testing.T, page string) string {
	t.Helper()
	m := digestField.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no digest in %s", page)
	}
	return m[1]
}

func TestImportSettingsPage_PreviewsThenApplies(t *testing.T) {
	e := newActionsEnv(t)
	e.seedSettings(t)
	file := `{"version": 1, "labels": [{"name": "<img src=x>", "description": "<script>"}], "branch_rules": [{"pattern": "main", "require_review_count": 1}, {"pattern": "<i>x"}]}`

	page := e.upload(t, "/preview", e.r.owner.token, file, nil).Body.String()
	mustContain(t, page, "my &lt;b&gt;.json", "&lt;img src=x&gt;", "&lt;i&gt;x", "Required reviews: 2 → 1", "Apply 3 changes", "Not in file",
		"Remove labels and branch rules that are not in the file", `data-toast="3 settings imported"`)
	mustNotContain(t, page, "<img", "<i>", "<b>", " checked")

	page = e.upload(t, "/preview", e.r.owner.token, file, map[string]string{"replace": "on"}).Body.String()
	mustContain(t, page, "Apply 3, remove 4", "Removed", "The branches it covers lose this protection.", " checked")

	before := e.exportSettings(t, e.r.path)
	stale := e.upload(t, "", e.r.owner.token, file, map[string]string{"digest": digestOf(t, page)})
	mustContain(t, stale.Body.String(), "The settings changed since this preview", "Apply 3 changes")
	if stale.Code != http.StatusOK || stale.Header().Get("HX-Retarget") != "#settings-import-repo-view" {
		t.Errorf("stale = %d %v", stale.Code, stale.Header())
	}
	if e.exportSettings(t, e.r.path) != before {
		t.Error("a preview or a stale import changed the settings")
	}

	done := e.upload(t, "", e.r.owner.token, file, map[string]string{"digest": digestOf(t, stale.Body.String())})
	if done.Code != http.StatusNoContent || done.Header().Get("HX-Refresh") != "true" {
		t.Fatalf("import = %d %v %s", done.Code, done.Header(), done.Body.String())
	}
	page = e.upload(t, "/preview", e.r.owner.token, file, nil).Body.String()
	mustContain(t, page, "Nothing to change.", "disabled")
}

func TestImportSettingsPage_BranchScope(t *testing.T) {
	e := newActionsEnv(t)
	page := e.upload(t, "/preview?only=branches", e.r.owner.token, `{"version": 1, "features": {"wiki": false}, "branch_rules": [{"pattern": "main"}]}`, nil).Body.String()
	mustContain(t, page, "Apply 1 rule", `data-toast="1 branch rule imported"`, "Remove branch rules that", "/settings/import?only=branches")
	mustNotContain(t, page, "Wiki")
}

func TestImportSettingsPage_SaysWhatIsWrong(t *testing.T) {
	e := newActionsEnv(t)
	for _, path := range []string{"/preview", ""} {
		for want, file := range map[string]string{
			"Line 2: ":                       "{\"version\": 1,\n nope}",
			"Choose a JSON file first.":      "",
			"The file is larger than 1 MB. ": strings.Repeat(" ", service.MaxSettingsFileBytes+1),
			"larger than 1 MB. Nothing":      strings.Repeat(" ", 2*service.MaxSettingsFileBytes),
		} {
			rr := e.upload(t, path+"?only=branches", e.r.owner.token, file, nil)
			if rr.Code != http.StatusOK {
				t.Errorf("%s = %d", want, rr.Code)
			}
			mustContain(t, rr.Body.String(), want, "be imported", "Only its branch rules are used.", "Choose file")
		}
	}
}

func TestImportSettingsPage_OnlyForAManager(t *testing.T) {
	e := newActionsEnv(t)
	const file = `{"version": 1, "features": {"wiki": false}}`
	for _, path := range []string{"/preview", ""} {
		for who, token := range map[string]string{"writer": e.writer.token, "reader": e.reader.token} {
			if rr := e.upload(t, path, token, file, nil); rr.Code != http.StatusForbidden {
				t.Errorf("a %s posted to import%s: %d", who, path, rr.Code)
			}
		}
		if rr := e.upload(t, path, "", file, nil); rr.Code < 300 && rr.Header().Get("HX-Redirect") == "" {
			t.Errorf("signed out = %d %v", rr.Code, rr.Header())
		}
	}
	mustContain(t, e.get(t, e.r.path+"/settings", e.r.owner.token, http.StatusOK), `id="settings-file"`, `id="settings-import-repo"`, `id="settings-import-branches"`,
		e.r.path+`/settings/export?only=branches"`)
	if rr := e.req(http.MethodGet, e.r.path+"/settings", e.writer.token, nil); strings.Contains(rr.Body.String(), "settings-import") {
		t.Errorf("a writer sees the import: %d", rr.Code)
	}
}
