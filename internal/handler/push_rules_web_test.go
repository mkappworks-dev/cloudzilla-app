package handler_test

import (
	"database/sql"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func setPushRules(t *testing.T, db *sql.DB, repoID int64, rules model.PushRules) {
	t.Helper()
	rules.RepoID = repoID
	if err := store.NewPushRuleStore(db).Save(t.Context(), &rules); err != nil {
		t.Fatal(err)
	}
}

func seedWriter(t *testing.T, db *sql.DB, repoID int64) signedInUser {
	t.Helper()
	u := seedSignedInUser(t, db)
	grantRepoRole(t, db, repoID, u.id, model.RoleWriter)
	return u
}

func assertRefused(t *testing.T, what string, code int, body, want string) {
	t.Helper()
	if code != http.StatusUnprocessableEntity || !strings.Contains(html.UnescapeString(strings.ReplaceAll(body, `\"`, `"`)), want) {
		t.Errorf("%s = %d %.400s, want 422 with %q", what, code, body, want)
	}
}

func TestPushRules_WebEditor(t *testing.T) {
	r := seedEditRepo(t)
	sha := r.blobSHA(t, "docs/guide.md")
	tip := branchHash(t, r.git, "main")
	big := strings.Repeat("a", 4096)
	type request struct {
		path string
		form url.Values
		file []byte
	}
	send := func(q request) (int, string) {
		if q.file != nil {
			rr := postUpload(t, r.api, r.owner.token, r.path+q.path, q.form, q.file)
			return rr.Code, rr.Body.String()
		}
		rr := send(t, r.api, http.MethodPost, r.owner.token, r.path+q.path, q.form, false)
		return rr.Code, rr.Body.String()
	}
	const guide = `protected path: docs/guide.md, changed in `
	paths := model.PushRules{ProtectedPaths: []string{"docs/**"}}
	size := model.PushRules{MaxFileBytes: 2048}
	message := model.PushRules{CommitMessagePattern: "^fix: "}

	for name, tt := range map[string]struct {
		rules model.PushRules
		do    request
		want  string
	}{
		"new":         {paths, request{"/new/main", url.Values{"path": {"docs/n.md"}, "content": {"n\n"}}, nil}, "protected path: docs/n.md"},
		"new, size":   {size, request{"/new/main", url.Values{"path": {"n.txt"}, "content": {big}}, nil}, "file too large: n.txt in "},
		"new, words":  {message, request{"/new/main", url.Values{"path": {"n.txt"}, "content": {"n"}, "message": {"wip"}}, nil}, `"wip" doesn't match`},
		"blank words": {message, request{"/new/main", url.Values{"path": {"n.txt"}, "content": {"n"}}, nil}, `"Create n.txt" doesn't match`},
		"edit":        {paths, request{"/edit/main/docs/guide.md", url.Values{"path": {"docs/guide.md"}, "content": {"x\n"}, "blob_sha": {sha}}, nil}, guide},
		"rename out":  {paths, request{"/edit/main/docs/guide.md", url.Values{"path": {"guide.md"}, "content": {"guide\n"}, "blob_sha": {sha}}, nil}, guide},
		"delete":      {paths, request{"/delete/main/docs/guide.md", url.Values{"blob_sha": {sha}}, nil}, guide},
		"upload":      {paths, request{"/upload/main", url.Values{"path": {"docs"}, "file_path": {"upload.bin"}}, []byte("u")}, "protected path: docs/upload.bin"},
		"upload size": {size, request{"/upload/main", url.Values{"file_path": {"upload.bin"}}, []byte(big)}, "file too large: upload.bin in "},
	} {
		setPushRules(t, r.db, r.id, tt.rules)
		code, body := send(tt.do)
		assertRefused(t, name, code, body, tt.want)
		if strings.HasPrefix(tt.do.path, "/delete/") {
			continue
		}
		tt.do.form.Set("target", "branch")
		tt.do.form.Set("new_branch", "topic")
		code, body = send(tt.do)
		assertRefused(t, name+" on a new branch", code, body, tt.want)
	}
	if got := branchHash(t, r.git, "main"); got != tip {
		t.Error("a refused commit moved main")
	}
	if r.branchExists("topic") {
		t.Error("a refused commit made a branch")
	}

	paths.Allowances = []model.BranchAllowance{{UserID: &r.owner.id}}
	setPushRules(t, r.db, r.id, paths)
	if code, body := send(request{"/new/main", url.Values{"path": {"docs/n.md"}, "content": {"n\n"}}, nil}); code != http.StatusSeeOther {
		t.Errorf("a listed person's file = %d %.300s", code, body)
	}
}

func TestPushRules_EditorPagesSayTheRules(t *testing.T) {
	r := seedEditRepo(t)
	page := func(path string) string {
		return html.UnescapeString(send(t, r.api, http.MethodGet, r.owner.token, r.path+path, nil, false).Body.String())
	}
	for _, p := range []string{"/new/main", "/edit/main/docs/guide.md", "/upload/main"} {
		if strings.Contains(page(p), "Must match") {
			t.Errorf("%s names a pattern without one", p)
		}
	}
	setPushRules(t, r.db, r.id, model.PushRules{CommitMessagePattern: "^(feat|fix): ", ProtectedPaths: []string{"docs/**"}})
	for _, p := range []string{"/new/main", "/edit/main/a.txt", "/upload/main"} {
		body := page(p)
		assertContains(t, body, "^(feat|fix): </code>")
		assertContains(t, body, `value="branch"`)
	}
	body := page("/edit/main/docs/guide.md")
	assertContains(t, body, `You can’t change this file: protected path: docs/guide.md matches "docs/**"`)
	if strings.Contains(body, `value="branch"`) {
		t.Error("a file no branch takes a change to is offered a new branch")
	}
	setPushRules(t, r.db, r.id, model.PushRules{ProtectedPaths: []string{"docs/**"}, AllowAdminBypass: true})
	if strings.Contains(page("/edit/main/docs/guide.md"), "You can’t change this file") {
		t.Error("an administrator who may bypass is told they can't change the file")
	}
	if n := countRows(t, r.db, `SELECT COUNT(*) FROM audit_log WHERE action = 'push_rules.bypass' AND target_id = $1`, r.id); n != 0 {
		t.Errorf("opening a page recorded %d bypasses", n)
	}
}

func TestPushRules_ProfileReadme(t *testing.T) {
	r := seedEditRepo(t)
	testutil.Exec(t, r.db, `UPDATE repositories SET name = owner_name WHERE id = $1`, r.id)
	profileDir := filepath.Join(filepath.Dir(r.gitDir), r.owner.name+".git")
	if err := os.CopyFS(profileDir, os.DirFS(r.gitDir)); err != nil {
		t.Fatal(err)
	}
	git, err := gogit.PlainOpen(profileDir)
	if err != nil {
		t.Fatal(err)
	}
	save := func(message string) string {
		t.Helper()
		before := branchHash(t, git, "main")
		rr := postForm(t, r.api, r.owner.token, "/settings/profile-readme", url.Values{"content": {before.String()}, "message": {message}})
		if refused := strings.Contains(rr.Header().Get("Location"), "readme_error"); refused != (branchHash(t, git, "main") == before) {
			t.Errorf("%q: location %q doesn't say whether main moved", message, rr.Header().Get("Location"))
		}
		_, code, _ := strings.Cut(rr.Header().Get("Location"), "readme_error=")
		return code
	}

	setPushRules(t, r.db, r.id, model.PushRules{CommitMessagePattern: "^fix: "})
	if got := save(""); got != "" {
		t.Errorf("the server's own wording = %q", got)
	}
	if got := save("wip"); got != "push_rule" {
		t.Errorf("a typed message = %q, want push_rule", got)
	}
	setPushRules(t, r.db, r.id, model.PushRules{ProtectedPaths: []string{"README.md"}})
	if got := save(""); got != "push_rule" {
		t.Errorf("a protected README = %q, want push_rule", got)
	}
	setPushRules(t, r.db, r.id, model.PushRules{})
	r.requirePullRequest(t, "main")
	if got := save(""); got != "branch_rule" {
		t.Errorf("a branch that needs a pull request = %q, want branch_rule", got)
	}
}

func TestPushRules_AppliedSuggestion(t *testing.T) {
	r := seedEditRepo(t)
	pullID := seedOpenPull(t, r.db, r.seededRepo)
	id := testutil.InsertLineComment(t, r.db, pullID, r.id, r.owner.id, r.owner.name, "f.txt", "right", 1, "try this", "uno")
	anchorThreadsToHead(t, r.db, r.raceRepo, pullID)
	apply := func() (int, string) {
		rr := requestAPI(r.api, http.MethodPost, "/api/v1/repos"+r.path+"/pulls/1/line_comments/"+strconv.FormatInt(id, 10)+"/apply", r.owner.token)
		return rr.Code, rr.Body.String()
	}

	setPushRules(t, r.db, r.id, model.PushRules{ProtectedPaths: []string{"f.txt"}})
	code, body := apply()
	assertRefused(t, "a protected file", code, body, "protected path: f.txt")
	setPushRules(t, r.db, r.id, model.PushRules{CommitMessagePattern: "^fix: "})
	if code, body := apply(); code != http.StatusNoContent {
		t.Errorf("the server's wording = %d %s", code, body)
	}
}

func TestPushRules_MergingTheBaseIn(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	r.commitMain(t, "ci.yml", "somebody listed\n")
	setPushRules(t, r.db, r.id, model.PushRules{ProtectedPaths: []string{"ci.yml", "f.txt"}, CommitMessagePattern: "^fix: "})
	if rr := requestAPI(r.api, http.MethodPost, "/api/v1/repos"+r.path+"/pulls/1/update-branch", r.owner.token); rr.Code != http.StatusOK {
		t.Errorf("update branch = %d %s", rr.Code, rr.Body)
	}

	r.commitMain(t, "f.txt", "conflicting\n")
	resolve := func(choice string) (int, string) {
		rr := requestAPIBody(r.api, http.MethodPost, "/api/v1/repos"+r.path+"/pulls/1/resolve-conflicts", r.owner.token,
			`{"base_sha":"`+branchHash(t, r.git, "main").String()+`","head_sha":"`+branchHash(t, r.git, "feature").String()+
				`","resolutions":[{"path":"f.txt","choice":"content","content":"`+choice+`"}]}`)
		return rr.Code, rr.Body.String()
	}
	code, body := resolve("mine")
	assertRefused(t, "resolving a protected file", code, body, "protected path: f.txt")
	setPushRules(t, r.db, r.id, model.PushRules{CommitMessagePattern: "^fix: "})
	if code, body := resolve("mine"); code != http.StatusOK {
		t.Errorf("resolving another file = %d %s", code, body)
	}
}

func TestPushRules_MergeFromThisRepository(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	setPushRules(t, r.db, r.id, model.PushRules{ProtectedPaths: []string{"f.txt"}, MaxFileBytes: 1, CommitMessagePattern: "^fix: "})
	tip := branchHash(t, r.git, "main")

	code, body := r.mergeVia(t, "squash")
	assertRefused(t, "the default squash title", code, body, "merge blocked: commit message: the squash commit's")
	assertRef(t, r.raceRepo, "main", tip)
	rr := requestAPIBody(r.api, http.MethodPatch, "/api/v1/repos"+r.path+"/pulls/1", r.owner.token,
		`{"state":"merged","merge_strategy":"squash","merge_title":"wip","merge_message":"fix: f"}`)
	assertRefused(t, "a match below the title", rr.Code, rr.Body.String(), `the squash commit's "wip"`)
	rr = requestAPIBody(r.api, http.MethodPatch, "/api/v1/repos"+r.path+"/pulls/1", r.owner.token,
		`{"state":"merged","merge_strategy":"squash","merge_title":"fix: f","merge_message":"why"}`)
	if rr.Code != http.StatusOK {
		t.Errorf("a squash title that fits = %d %s", rr.Code, rr.Body)
	}
}

func TestPushRules_MergeWithoutAHeadBranch(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	testutil.Exec(t, r.db, `UPDATE pull_requests SET head_branch = 'gone' WHERE repo_id = $1`, r.id)
	setPushRules(t, r.db, r.id, model.PushRules{MaxFileBytes: 1})
	code, body := r.mergeVia(t, "merge")
	assertRefused(t, "a missing head", code, body, "merge blocked: the head branch can't be read")
}

func TestPushRules_MergeCommitFromThisRepositoryIsNotJudged(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	setPushRules(t, r.db, r.id, model.PushRules{ProtectedPaths: []string{"f.txt"}, MaxFileBytes: 1, CommitMessagePattern: "^fix: "})
	if code, body := r.mergeVia(t, "merge"); code != http.StatusOK {
		t.Errorf("merge = %d %s", code, body)
	}
}

type forkPull struct {
	forkedRace
	db   *sql.DB
	api  http.Handler
	code *service.CodeService
}

func openForkedPull(t *testing.T) forkPull {
	t.Helper()
	db := testutil.OpenTestDB(t)
	root := t.TempDir()
	f := forkPull{db: db, api: newAPIRouterAt(t, db, root), code: service.NewCodeService(config.GitConfig{ReposRoot: root})}
	f.forkedRace = forkWithBranch(t, db, f.api, root)
	openForkPullViaAPI(t, f.api, f.forkedRace)
	return f
}

func (f forkPull) merge(t *testing.T, u signedInUser, strategy string) (int, string) {
	t.Helper()
	rr := requestAPIBody(f.api, http.MethodPatch, "/api/v1/repos"+f.path+"/pulls/1", u.token,
		`{"state":"merged","merge_strategy":"`+strategy+`"}`)
	return rr.Code, rr.Body.String()
}

func TestPushRules_MergeFromAFork(t *testing.T) {
	for _, strategy := range []string{"ff", "merge", "squash", "rebase"} {
		t.Run(strategy, func(t *testing.T) {
			f := openForkedPull(t)
			listed := seedWriter(t, f.db, f.id)
			testutil.Exec(t, f.db, `UPDATE repositories SET allow_rebase_merge = TRUE WHERE id = $1`, f.id)
			tip := branchHash(t, f.git, "main")
			rules := model.PushRules{ProtectedPaths: []string{"x.txt"}, Allowances: []model.BranchAllowance{{UserID: &listed.id}}}
			setPushRules(t, f.db, f.id, rules)

			code, body := f.merge(t, f.owner, strategy)
			assertRefused(t, "an unlisted writer", code, body, "merge blocked: protected path: x.txt, changed in ")
			assertRef(t, f.raceRepo, "main", tip)
			page := html.UnescapeString(requestAPI(f.api, http.MethodGet, f.path+"/pulls/1", f.owner.token).Body.String())
			assertContains(t, page, "Blocked by push rules")
			assertContains(t, page, `protected path: x.txt, changed in `)
			page = requestAPI(f.api, http.MethodGet, f.path+"/pulls/1", listed.token).Body.String()
			if strings.Contains(page, "Blocked by push rules") {
				t.Error("a listed writer's merge box says the push rules block it")
			}

			if code, body := f.merge(t, listed, strategy); code != http.StatusOK {
				t.Errorf("a listed writer = %d %s", code, body)
			}
		})
	}
}

func TestPushRules_SquashFromAForkJudgesTheNetChange(t *testing.T) {
	f := openForkedPull(t)
	for path, content := range map[string]string{"secret.lock": "x\n"} {
		if _, err := f.code.CommitFile(t.Context(), service.FullViewOf(f.forker.name, f.forkName), "fix-x", path, []byte(content), raceAuthor, "Add lock"); err != nil {
			t.Fatal(err)
		}
	}
	forkGit, err := gogit.PlainOpen(filepath.Join(filepath.Dir(filepath.Dir(f.gitDir)), f.forker.name, f.forkName+".git"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := forkGit.CommitObject(branchHash(t, forkGit, "fix-x"))
	if err != nil {
		t.Fatal(err)
	}
	file, err := c.File("secret.lock")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.code.DeleteFile(t.Context(), service.FullViewOf(f.forker.name, f.forkName), "fix-x", "secret.lock", file.Hash.String(), raceAuthor, "Remove lock"); err != nil {
		t.Fatal(err)
	}
	rr := requestAPIBody(f.api, http.MethodPatch, "/api/v1/repos"+f.path+"/pulls/1", f.owner.token, `{"state":"closed"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("close: %d %s", rr.Code, rr.Body)
	}
	openForkPullViaAPI(t, f.api, f.forkedRace)
	setPushRules(t, f.db, f.id, model.PushRules{ProtectedPaths: []string{"*.lock"}})
	merge := func(strategy string) (int, string) {
		rr := requestAPIBody(f.api, http.MethodPatch, "/api/v1/repos"+f.path+"/pulls/2", f.owner.token, `{"state":"merged","merge_strategy":"`+strategy+`"}`)
		return rr.Code, rr.Body.String()
	}
	code, body := merge("merge")
	assertRefused(t, "every commit", code, body, "protected path: secret.lock")
	page := requestAPI(f.api, http.MethodGet, f.path+"/pulls/2", f.owner.token).Body.String()
	if strings.Contains(page, "Blocked by push rules") {
		t.Error("the merge box is blocked though a squash passes")
	}
	if code, body := merge("squash"); code != http.StatusOK {
		t.Errorf("a squash = %d %s", code, body)
	}
}

func TestPushRules_AutoMergeLeavesARefusedForkPullOpen(t *testing.T) {
	f := openForkedPull(t)
	setPushRules(t, f.db, f.id, model.PushRules{MaxFileBytes: 1})
	testutil.Exec(t, f.db, `UPDATE pull_requests SET auto_merge_enabled = TRUE, auto_merge_strategy = 'merge', auto_merge_by = $2, auto_merge_head_sha = head_sha WHERE repo_id = $1`, f.id, f.owner.id)
	tip := branchHash(t, f.git, "main")
	var head string
	if err := f.db.QueryRow(`SELECT head_sha FROM pull_requests WHERE repo_id = $1`, f.id).Scan(&head); err != nil {
		t.Fatal(err)
	}
	rr := requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls/1/reviews", f.owner.token, `{"state":"approved","body":"ok"}`)
	if rr.Code >= 300 {
		t.Fatalf("approve: %d %s", rr.Code, rr.Body)
	}
	page := requestAPI(f.api, http.MethodGet, f.path+"/pulls/1", f.owner.token).Body.String()
	assertContains(t, page, "file too large: x.txt in "+head[:7])
	assertRef(t, f.raceRepo, "main", tip)
	if n := countRows(t, f.db, `SELECT COUNT(*) FROM pull_requests WHERE repo_id = $1 AND state = 'open'`, f.id); n != 1 {
		t.Error("the pull request didn't stay open")
	}
}

func TestPushRules_AutoMergeCarriesNobodysPermission(t *testing.T) {
	f := openForkedPull(t)
	setPushRules(t, f.db, f.id, model.PushRules{ProtectedPaths: []string{"x.txt"}, AllowAdminBypass: true})
	testutil.Exec(t, f.db, `INSERT INTO repo_push_rule_allowances (repo_id, user_id) VALUES ($1, $2)`, f.id, f.owner.id)
	tip := branchHash(t, f.git, "main")
	patch := func(body string) (int, string) {
		rr := requestAPIBody(f.api, http.MethodPatch, "/api/v1/repos"+f.path+"/pulls/1", f.owner.token, body)
		return rr.Code, rr.Body.String()
	}
	code, body := patch(`{"auto_merge":"enable","auto_merge_strategy":"merge"}`)
	assertRefused(t, "turning it on", code, body, "auto-merge can't merge this: protected path: x.txt")

	testutil.Exec(t, f.db, `UPDATE pull_requests SET auto_merge_enabled = TRUE, auto_merge_strategy = 'merge', auto_merge_by = $2, auto_merge_head_sha = head_sha WHERE repo_id = $1`, f.id, f.owner.id)
	if rr := requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls/1/reviews", f.owner.token, `{"state":"approved","body":"ok"}`); rr.Code >= 300 {
		t.Fatalf("approve: %d %s", rr.Code, rr.Body)
	}
	assertContains(t, requestAPI(f.api, http.MethodGet, f.path+"/pulls/1", f.owner.token).Body.String(), "Blocked by push rules")
	assertRef(t, f.raceRepo, "main", tip)
	if code, body := patch(`{"state":"merged","merge_strategy":"merge"}`); code != http.StatusOK {
		t.Errorf("merging by hand = %d %s", code, body)
	}
}

func TestPushRules_StackJudgesEverySquashTitle(t *testing.T) {
	f := newStackFixture(t)
	setPushRules(t, f.db, f.id, model.PushRules{ProtectedPaths: []string{"*.txt"}, CommitMessagePattern: "^fix: "})
	tip := branchHash(t, f.git, "main")
	code, body := f.patch(2, `{"state":"merged","merge_strategy":"squash","merge_title":"fix: b"}`)
	assertRefused(t, "the member below", code, body, "#1, below this one, can't merge: merge blocked: commit message: ")
	if branchHash(t, f.git, "main") != tip {
		t.Error("a refused stack moved main")
	}
	if got := f.merge(t, 2, "merge"); len(got) != 2 {
		t.Errorf("merged %v", got)
	}
}

func TestPushRules_Restack(t *testing.T) {
	f := newStackFixture(t)
	setPushRules(t, f.db, f.id, model.PushRules{ProtectedPaths: []string{"b.txt", "c.txt"}, CommitMessagePattern: "^fix: ", MaxFileBytes: 50})
	f.commit(t, "a", "a2.txt", "a2\n")
	if code, body := f.restack(2); code != http.StatusOK {
		t.Fatalf("an automatic restack = %d %s", code, body)
	}

	f.commit(t, "a", "b.txt", "from a\n")
	req := f.flagged(t)
	step := f.try(t, req)
	refused := func(what, want string, a answer) {
		t.Helper()
		r := req
		r.Commits = nil
		f.answer(&r, step, a)
		r.Apply = true
		code, body := f.resolve(t, r)
		assertRefused(t, what, code, body, want)
	}
	refused("a protected file", `protected path: b.txt matches "b.txt"`, content("b.txt", "both\n"))
	refused("the branch's side", `protected path: b.txt matches "b.txt"`, choose("b.txt", "head"))
	setPushRules(t, f.db, f.id, model.PushRules{MaxFileBytes: 50, CommitMessagePattern: "^fix: "})
	refused("a file over the limit", "file too large: b.txt is 60 B", content("b.txt", strings.Repeat("b", 60)))
	f.answer(&req, step, content("b.txt", "both\n"))
	f.apply(t, req)
}

func TestPushRules_SyncForkObeysTheForksRules(t *testing.T) {
	db := testutil.OpenTestDB(t)
	root := t.TempDir()
	api := newAPIRouterAt(t, db, root)
	f := forkWithBranch(t, db, api, root)
	var forkID int64
	if err := db.QueryRow(`SELECT id FROM repositories WHERE owner_name = $1 AND name = $2`, f.forker.name, f.forkName).Scan(&forkID); err != nil {
		t.Fatal(err)
	}
	if err := f.git.Storer.SetReference(plumbing.NewHashReference(mainRef, f.mainPushed)); err != nil {
		t.Fatal(err)
	}
	sync := func() (int, string) {
		rr := requestAPI(api, http.MethodPost, "/"+f.forkRepo+"/sync-fork", f.forker.token)
		return rr.Code, rr.Body.String()
	}
	setPushRules(t, db, f.id, model.PushRules{ProtectedPaths: []string{"**"}})
	setPushRules(t, db, forkID, model.PushRules{ProtectedPaths: []string{"pushed.txt"}})
	code, body := sync()
	assertRefused(t, "the fork's rule", code, body, "protected path: pushed.txt")
	setPushRules(t, db, forkID, model.PushRules{})
	if code, body := sync(); code >= 400 {
		t.Errorf("the parent's rule = %d %s", code, body)
	}
}

func TestPushRules_CreatingARefAtARefusedCommit(t *testing.T) {
	r := seedEditRepo(t)
	setPushRules(t, r.db, r.id, model.PushRules{ProtectedPaths: []string{"pushed.txt"}})
	from := r.featurePushed.String()
	const want = "protected path: pushed.txt"

	rr := r.sendJSON(t, http.MethodPost, r.owner.token, "/branches?name=b&from="+from, "")
	assertRefused(t, "a branch", rr.Code, rr.Body.String(), want)
	rr = r.sendJSON(t, http.MethodPost, r.owner.token, "/tags?name=t&from="+from, "")
	assertRefused(t, "a tag", rr.Code, rr.Body.String(), want)
	rr = r.sendJSON(t, http.MethodPost, r.owner.token, "/releases", `{"tag_name":"t","target_commitish":"`+from+`","target":"`+from+`","name":"t"}`)
	assertRefused(t, "a release", rr.Code, rr.Body.String(), want)
	if r.branchExists("b") || !r.tag(t, "refs/tags/t").IsZero() {
		t.Error("a refused commit got a ref")
	}

	setPushRules(t, r.db, r.id, model.PushRules{ProtectedPaths: []string{"**"}, CommitMessagePattern: "^never$"})
	if rr := r.sendJSON(t, http.MethodPost, r.owner.token, "/branches?name=b&from="+r.featureTip.String(), ""); rr.Code != http.StatusCreated {
		t.Errorf("a branch at a commit another holds = %d %s", rr.Code, rr.Body)
	}
}

func TestPushRules_Exempt(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	setPushRules(t, r.db, r.id, model.PushRules{ProtectedPaths: []string{"**"}, CommitMessagePattern: "^never$", MaxFileBytes: 1})

	r.seedMergedPull(t)
	if err := r.git.Storer.RemoveReference("refs/heads/feature"); err != nil {
		t.Fatal(err)
	}
	if got := r.headBranch(t, http.MethodPost, r.owner.token); got.code != http.StatusCreated {
		t.Errorf("restoring a merged branch = %d %s", got.code, got.body)
	}

	forker := seedSignedInUser(t, r.db)
	rr := requestAPIBody(r.api, http.MethodPost, "/api/v1/repos"+r.path+"/fork", forker.token, "{}")
	var forkID int64
	if err := r.db.QueryRow(`SELECT id FROM repositories WHERE owner_name = $1`, forker.name).Scan(&forkID); err != nil {
		t.Fatalf("fork = %d %s: %v", rr.Code, rr.Body, err)
	}
	rules, err := store.NewPushRuleStore(r.db).Get(t.Context(), forkID)
	if err != nil || rules.MaxFileBytes != 0 || len(rules.ProtectedPaths) != 0 || rules.CommitMessagePattern != "" {
		t.Errorf("a fork starts with rules %+v (%v)", rules, err)
	}
}

func TestPushRules_AHeadThatIsNoBranchIsJudged(t *testing.T) {
	for _, strategy := range []string{"ff", "merge", "squash", "rebase"} {
		t.Run(strategy, func(t *testing.T) {
			f := openForkedPull(t)
			testutil.Exec(t, f.db, `UPDATE repositories SET allow_rebase_merge = TRUE WHERE id = $1`, f.id)
			setPushRules(t, f.db, f.id, model.PushRules{ProtectedPaths: []string{"x.txt"}})
			tip := branchHash(t, f.git, "main")
			fork, err := f.git.Reference("refs/pull/1/head", true)
			if err != nil {
				t.Fatal(err)
			}
			for i, head := range []string{"refs/pull/1/head", fork.Hash().String()} {
				rr := requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls", f.owner.token,
					`{"title":"x","head_branch":"`+head+`","base_branch":"main"}`)
				if rr.Code != http.StatusCreated {
					t.Fatalf("open pull: %d %s", rr.Code, rr.Body)
				}
				rr = requestAPIBody(f.api, http.MethodPatch, "/api/v1/repos"+f.path+"/pulls/"+strconv.Itoa(i+2), f.owner.token,
					`{"state":"merged","merge_strategy":"`+strategy+`"}`)
				assertRefused(t, head, rr.Code, rr.Body.String(), "merge blocked: protected path: x.txt, changed in ")
			}
			assertRef(t, f.raceRepo, "main", tip)
		})
	}
}

func TestPushRules_RestoringAHeadThatWasNoBranch(t *testing.T) {
	for _, kind := range []string{"pull ref", "commit"} {
		t.Run(kind, func(t *testing.T) {
			f := openForkedPull(t)
			setPushRules(t, f.db, f.id, model.PushRules{CommitMessagePattern: "^squashed"})
			head := "refs/pull/1/head"
			if kind == "commit" {
				ref, err := f.git.Reference("refs/pull/1/head", true)
				if err != nil {
					t.Fatal(err)
				}
				head = ref.Hash().String()
			}
			rr := requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls", f.owner.token,
				`{"title":"squashed","head_branch":"`+head+`","base_branch":"main"}`)
			if rr.Code != http.StatusCreated {
				t.Fatalf("open pull: %d %s", rr.Code, rr.Body)
			}
			rr = requestAPIBody(f.api, http.MethodPatch, "/api/v1/repos"+f.path+"/pulls/2", f.owner.token, `{"state":"merged","merge_strategy":"squash"}`)
			if rr.Code != http.StatusOK {
				t.Fatalf("squash: %d %s", rr.Code, rr.Body)
			}
			rr = requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls/2/head-branch", f.owner.token, "")
			assertRefused(t, "restoring it", rr.Code, rr.Body.String(), "commit message: ")
			if f.code.HasBranch(t.Context(), service.FullViewOf(f.owner.name, f.name), head) {
				t.Error("the refused branch exists")
			}
		})
	}
}
