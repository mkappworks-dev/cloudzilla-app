package router_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// put commits content to a file on a branch of r as its owner.
func (m *maintained) put(r *privateRepo, branch, file, content string) string {
	m.t.Helper()
	upd, err := m.svc.Code.CommitFile(context.Background(), service.FullView(r.repo), branch, file, []byte(content), service.GitAuthor{Name: "T", Email: "t@example.com"}, "Change "+file)
	if err != nil {
		m.t.Fatal(err)
	}
	return upd.New.String()
}

// pushed is put on the head branch, with what a push does afterwards.
func (m *maintained) pushed(file, content string) string {
	m.t.Helper()
	old := m.fork.tip("topic")
	sha := m.put(m.fork, "topic", file, content)
	m.svc.Push.AfterWebCommit(context.Background(), m.fork.repo, service.CloseActor{UserID: m.authorID, Username: m.username(m.authorID)},
		service.RefUpdate{Branch: "topic", Old: plumbing.NewHash(old), New: plumbing.NewHash(sha)})
	testutil.WaitForBackground(m.t)
	return sha
}

func (m *maintained) inFork(sha string) bool {
	m.t.Helper()
	git, err := gogit.PlainOpen(m.gitDir(m.fork.repo))
	if err != nil {
		m.t.Fatal(err)
	}
	return git.Storer.HasEncodedObject(plumbing.NewHash(sha)) == nil
}

func (p *privateRepo) fileAt(branch, path string) string {
	p.t.Helper()
	f, err := p.svc.Code.GetBranchFile(context.Background(), service.FullView(p.repo), branch, path, 1<<20)
	if err != nil {
		p.t.Fatal(err)
	}
	return string(f.Content)
}

func (m *maintained) form(path string, who *http.Cookie, form url.Values) *httptest.ResponseRecorder {
	m.t.Helper()
	form.Set("csrf_token", testCSRF)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-CSRF-Token", testCSRF)
	return serve(m.h, req, &http.Cookie{Name: "csrf_token", Value: testCSRF}, who)
}

func (m *maintained) maintainerPushes() int {
	m.t.Helper()
	testutil.WaitForBackground(m.t)
	return m.scan(`SELECT COUNT(*) FROM audit_log WHERE action = 'pull.maintainer_push' AND target_id = $1`, m.fork.repo.ID)
}

func TestMaintainerCommits_UpdateBranch(t *testing.T) {
	m := newMaintained(t, false)
	baseTip := m.put(m.privateRepo, "main", "base.txt", "base\n")
	update := func() *httptest.ResponseRecorder {
		return m.send(http.MethodPost, m.api("/pulls/%d/update-branch", m.number), nil, m.stranger)
	}
	if rr := update(); rr.Code != http.StatusUnprocessableEntity || m.inFork(baseTip) {
		t.Fatalf("without the switch: %d %s", rr.Code, rr.Body)
	}
	m.allow()

	testutil.Exec(t, m.db, `UPDATE repositories SET private = TRUE WHERE id = $1`, m.repo.ID)
	if rr := update(); rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), service.ErrBaseCommitsPrivate.Error()) {
		t.Errorf("a private base and a public fork: %d %s", rr.Code, rr.Body)
	}
	testutil.Exec(t, m.db, `UPDATE repositories SET private = TRUE WHERE id = $1`, m.fork.repo.ID)
	if rr := update(); rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), service.ErrBaseCommitsPrivate.Error()) {
		t.Errorf("an author who can't read the base: %d %s", rr.Code, rr.Body)
	}
	if m.inFork(baseTip) {
		t.Error("a refusal left the base's commit in the fork")
	}
	testutil.Exec(t, m.db, `UPDATE repositories SET private = FALSE WHERE id = $1`, m.repo.ID)

	if rr := update(); rr.Code != http.StatusOK {
		t.Fatalf("with the switch: %d %s", rr.Code, rr.Body)
	}
	if !m.inFork(baseTip) || m.fork.tip("topic") == m.first {
		t.Error("the fork's branch didn't get the base's commit")
	}
	if n := m.maintainerPushes(); n != 1 {
		t.Errorf("audit entries: %d", n)
	}
	if got := m.pull(m.number).HeadSHA; got != m.fork.tip("topic") {
		t.Errorf("the pull request is at %s", got)
	}
	if rr := update(); rr.Code != http.StatusConflict {
		t.Errorf("again: %d %s", rr.Code, rr.Body)
	}
}

func TestMaintainerCommits_APrivateBaseBranchStaysOutOfTheFork(t *testing.T) {
	m := newMaintained(t, false)
	m.allow()
	testutil.Exec(t, m.db, `UPDATE pull_requests SET base_branch = $1 WHERE repo_id = $2 AND number = $3`, hiddenBranch, m.repo.ID, m.number)
	if err := m.svc.HeadGrant.CheckBaseCommits(context.Background(), m.repo, m.pull(m.number), m.fork.repo); err != service.ErrBaseCommitsPrivateBranch {
		t.Errorf("err = %v", err)
	}
}

func TestMaintainerCommits_ResolveConflicts(t *testing.T) {
	m := newMaintained(t, false)
	baseTip := m.put(m.privateRepo, "main", "both.txt", "from base\n")
	headTip := m.pushed("both.txt", "from head\n")
	page := m.path + "/pulls/" + strconv.Itoa(m.number) + "/resolve-conflicts"
	body := map[string]any{"base_sha": baseTip, "head_sha": headTip,
		"resolutions": []map[string]string{{"path": "both.txt", "choice": "content", "content": "settled\n"}}}
	resolve := func(body map[string]any) *httptest.ResponseRecorder {
		return m.send(http.MethodPost, m.api("/pulls/%d/resolve-conflicts", m.number), body, m.stranger)
	}
	if rr := resolve(body); rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("without the switch: %d %s", rr.Code, rr.Body)
	}
	if rr := m.get(page, m.stranger); rr.Code != http.StatusSeeOther {
		t.Errorf("the page without the switch: %d", rr.Code)
	}
	m.allow()
	if rr := m.get(page, m.stranger); rr.Code != http.StatusOK {
		t.Errorf("the page with the switch: %d", rr.Code)
	}
	if rr := resolve(map[string]any{"base_sha": baseTip, "head_sha": headTip, "resolutions": []map[string]string{}}); rr.Code != http.StatusUnprocessableEntity || m.inFork(baseTip) {
		t.Errorf("no resolution: %d %s, base commit in the fork: %v", rr.Code, rr.Body, m.inFork(baseTip))
	}
	if rr := resolve(body); rr.Code != http.StatusOK {
		t.Fatalf("with the switch: %d %s", rr.Code, rr.Body)
	}
	if got := m.fork.fileAt("topic", "both.txt"); got != "settled\n" {
		t.Errorf("both.txt is %q", got)
	}
	if n := m.maintainerPushes(); n != 1 {
		t.Errorf("audit entries: %d", n)
	}
}

func TestMaintainerCommits_Suggestions(t *testing.T) {
	m := newMaintained(t, true)
	m.pushed("code.txt", "one\ntwo\n")
	suggest := func(line int, text string) int64 {
		rr := m.send(http.MethodPost, m.api("/pulls/%d/line_comments", m.number), map[string]any{"path": "code.txt", "line": line,
			"diff_side": "right", "body": "```suggestion\n" + text + "\n```"}, m.stranger)
		if rr.Code != http.StatusCreated && rr.Code != http.StatusOK {
			t.Fatalf("suggest: %d %s", rr.Code, rr.Body)
		}
		return int64(m.scan(`SELECT MAX(id) FROM pull_line_comments`))
	}
	first, second := suggest(1, "ONE"), suggest(2, "TWO")
	apply := m.api("/pulls/%d/line_comments/%d/apply", m.number, first)
	batch := func() *httptest.ResponseRecorder {
		return m.send(http.MethodPost, m.api("/pulls/%d/suggestions/apply", m.number), map[string]any{"ids": []int64{second}}, m.stranger)
	}
	if rr := m.send(http.MethodPost, apply, nil, m.stranger); rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("without the switch: %d %s", rr.Code, rr.Body)
	}
	if rr := batch(); rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("a batch without the switch: %d %s", rr.Code, rr.Body)
	}
	m.allow()
	if rr := m.send(http.MethodPost, apply, nil, m.stranger); rr.Code != http.StatusNoContent {
		t.Fatalf("apply: %d %s", rr.Code, rr.Body)
	}
	if got := m.fork.fileAt("topic", "code.txt"); got != "ONE\ntwo\n" {
		t.Errorf("code.txt is %q", got)
	}
	if rr := m.send(http.MethodPost, m.api("/pulls/%d/line_comments/%d/apply", m.number, suggest(2, "2")), nil, m.stranger); rr.Code != http.StatusNoContent {
		t.Errorf("another one at once: %d %s", rr.Code, rr.Body)
	}

	// The copy of the head in the base is behind, so the lines may not be the ones the suggestion is for.
	testutil.WaitForBackground(t)
	m.put(m.fork, "topic", "code.txt", "zero\nONE\ntwo\n")
	third := suggest(1, "uno")
	rr := m.send(http.MethodPost, m.api("/pulls/%d/line_comments/%d/apply", m.number, third), nil, m.stranger)
	if rr.Code != http.StatusConflict || m.fork.fileAt("topic", "code.txt") != "zero\nONE\ntwo\n" {
		t.Errorf("a branch that moved: %d %s", rr.Code, rr.Body)
	}
}

func TestMaintainerCommits_FileEditor(t *testing.T) {
	m := newMaintained(t, false)
	edit := m.fork.path + "/edit/topic/README.md"
	if rr := m.get(edit, m.stranger); rr.Code != http.StatusForbidden {
		t.Fatalf("without the switch: %d", rr.Code)
	}
	m.allow()
	rr := m.get(edit, m.stranger)
	if body := rr.Body.String(); rr.Code != http.StatusOK || strings.Contains(body, `value="branch"`) || !strings.Contains(body, "allows edits by maintainers") {
		t.Errorf("the editor: %d, or it offers a new branch", rr.Code)
	}
	for _, path := range []string{"/edit/main/README.md", "/edit/unshared/README.md", "/new/main", "/upload/unshared"} {
		if rr := m.get(m.fork.path+path, m.stranger); rr.Code != http.StatusForbidden {
			t.Errorf("GET %s: %d", path, rr.Code)
		}
	}
	for _, path := range []string{"/new/topic", "/upload/topic"} {
		if rr := m.get(m.fork.path+path, m.stranger); rr.Code != http.StatusOK {
			t.Errorf("GET %s: %d", path, rr.Code)
		}
	}
	if body := m.get(m.fork.path+"/blob/topic/README.md", m.stranger).Body.String(); !strings.Contains(body, edit) {
		t.Error("the file page has no edit link")
	}
	if body := m.get(m.fork.path+"/blob/main/README.md", m.stranger).Body.String(); strings.Contains(body, m.fork.path+"/edit/") {
		t.Error("another branch has an edit link")
	}

	file := url.Values{"path": {"new.txt"}, "content": {"new\n"}, "target": {"direct"}}
	if rr := m.form(m.fork.path+"/new/topic", m.stranger, file); rr.Code != http.StatusSeeOther {
		t.Fatalf("a new file: %d %s", rr.Code, rr.Body)
	}
	if got := m.fork.fileAt("topic", "new.txt"); got != "new\n" {
		t.Errorf("new.txt is %q", got)
	}
	file.Set("path", "other.txt")
	if rr := m.form(m.fork.path+"/new/unshared", m.stranger, file); rr.Code != http.StatusForbidden {
		t.Errorf("another branch: %d", rr.Code)
	}
	file.Set("target", "branch")
	file.Set("new_branch", "mine")
	if rr := m.form(m.fork.path+"/new/topic", m.stranger, file); rr.Code != http.StatusForbidden || m.fork.tip("mine") != "" {
		t.Errorf("a new branch: %d", rr.Code)
	}
	workflow := url.Values{"path": {".cloudzilla/workflows/x.yml"}, "content": {"on: push\n"}, "target": {"direct"}}
	if rr := m.form(m.fork.path+"/new/topic", m.stranger, workflow); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("a workflow file: %d", rr.Code)
	}
	if n := m.maintainerPushes(); n != 1 {
		t.Errorf("audit entries: %d", n)
	}
	if n := m.scan(`SELECT COUNT(*) FROM workflow_runs WHERE repo_id = $1`, m.fork.repo.ID); n != 0 {
		t.Errorf("Runs in the fork: %d", n)
	}
}

func TestMaintainerCommits_RevertAndCherryPickStayOutOfTheFork(t *testing.T) {
	testutil.Parallel(t)
	for _, private := range []bool{false, true} {
		m := newMaintained(t, private)
		m.allow()
		sha := m.pushed("more.txt", "x\n")
		before := len(m.branches(m.fork))
		refusal := map[bool]int{false: http.StatusForbidden, true: http.StatusNotFound}[private]
		for _, action := range []string{"revert", "cherry-pick"} {
			for _, target := range []string{"topic", "main"} {
				rr := m.send(http.MethodPost, m.fork.api("/commits/%s/%s", sha, action), map[string]any{"base_branch": target}, m.stranger)
				m.want(rr, refusal, action+" onto "+target)
			}
		}
		if got := len(m.branches(m.fork)); got != before {
			t.Errorf("the fork has %d branches, had %d", got, before)
		}
	}
}

func TestMaintainerSwitch_ARevertHasNone(t *testing.T) {
	testutil.Parallel(t)
	m := newMaintained(t, false)
	m.allow()
	m.want(m.merge(m.number, "squash", false, m.stranger), http.StatusOK, "merge")
	testutil.WaitForBackground(t)
	pr := m.opened("revert", m.send(http.MethodPost, m.api("/pulls/%d/revert", m.number), map[string]any{}, m.stranger))
	testutil.WaitForBackground(t)
	if got := m.pull(pr.Number); got.CrossRepo || got.MaintainerEditsBy != nil {
		t.Errorf("the revert is from a fork: %v, switched on by %v", got.CrossRepo, got.MaintainerEditsBy)
	}
	m.want(m.send(http.MethodPatch, m.api("/pulls/%d", pr.Number), map[string]any{"allow_maintainer_edits": true}, m.stranger), http.StatusUnprocessableEntity, "the switch of a revert")
	if body := m.get(m.path+"/pulls/"+strconv.Itoa(pr.Number), m.stranger).Body.String(); strings.Contains(body, "Edits by maintainers") {
		t.Error("the revert's page has the switch")
	}
}

func (m *maintained) branches(r *privateRepo) []string {
	m.t.Helper()
	git, err := gogit.PlainOpen(m.gitDir(r.repo))
	if err != nil {
		m.t.Fatal(err)
	}
	refs, err := git.Branches()
	if err != nil {
		m.t.Fatal(err)
	}
	var out []string
	if err := refs.ForEach(func(ref *plumbing.Reference) error { out = append(out, ref.Name().Short()); return nil }); err != nil {
		m.t.Fatal(err)
	}
	return out
}
