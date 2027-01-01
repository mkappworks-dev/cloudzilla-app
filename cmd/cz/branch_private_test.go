package main

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/cli"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const privatePullJSON = `{"number":7,"title":"Quiet","state":"open","head_branch":"quiet","base_branch":"main","author_name":"bob","private":true}`

func TestPrivateBranchesAreMarked(t *testing.T) {
	h := newRepoHarness(t, routes{
		"GET /api/v1/repos/ada/demo/branches":              reply(200, `[{"name":"main","sha":"abcdef1234","default":true},{"name":"quiet","sha":"abcdef1234","protected":true,"private":true,"invite_list_id":3}]`),
		"GET /api/v1/repos/ada/demo/pulls/":                reply(200, `[`+privatePullJSON+`]`),
		"GET /api/v1/repos/ada/demo/pulls/7":               reply(200, privatePullJSON),
		"GET /api/v1/repos/ada/demo/pulls/7/reviews":       reply(200, `[]`),
		"GET /api/v1/repos/ada/demo/pulls/7/line_comments": reply(200, `[]`),
	})
	h.app.stdoutTTY = true
	for want, args := range map[string][]string{
		"protected, private":   {"branch", "list"},
		"open, private":        {"pr", "list"},
		"open · private · bob": {"pr", "view", "7"},
	} {
		if err := h.run(append(args, "-R", "ada/demo")...); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(h.out.String(), want) {
			t.Errorf("%v lacks %q:\n%s", args, want, h.out)
		}
	}
}

func TestPRMergeOfPrivateCommitsNeedsPublish(t *testing.T) {
	h := mergeHarness(t, 409, `{"error":"this merge shows private commits to more people; confirm it with publish_private"}`)
	if err := h.run("pr", "merge", "7", "-R", "ada/demo"); err == nil || !strings.Contains(err.Error(), "add --publish") {
		t.Errorf("err = %v", err)
	}
	if _, set := sent(t, h, "PATCH /api/v1/repos/ada/demo/pulls/7")["publish_private"]; set {
		t.Error("sent publish_private without the flag")
	}
	h = mergeHarness(t, 200, privatePullJSON)
	if err := h.run("pr", "merge", "7", "-R", "ada/demo", "--publish"); err != nil {
		t.Fatal(err)
	}
	if body := sent(t, h, "PATCH /api/v1/repos/ada/demo/pulls/7"); body["publish_private"] != true {
		t.Errorf("body = %v", body)
	}
}

func TestPrivateBranchOnAnOlderServerCreatesNothing(t *testing.T) {
	h := newRepoHarness(t, routes{
		"GET /api/v1/repos/ada/demo":                reply(200, repoJSON),
		"GET /api/v1/repos/ada/demo/branches/quiet": reply(200, `{"name":"quiet","sha":"abc"}`),
		"POST /api/v1/repos/ada/demo/branches":      reply(201, `{"name":"quiet"}`),
	})
	if err := h.run("branch", "create", "quiet", "--private", "-R", "ada/demo"); err == nil || !strings.Contains(err.Error(), "v0.14.0") {
		t.Errorf("err = %v", err)
	}
	if err := h.run("branch", "invite", "quiet", "bob", "-R", "ada/demo"); err == nil || !strings.Contains(err.Error(), "isn't private") {
		t.Errorf("err = %v", err)
	}
	for _, r := range h.reqs {
		if !strings.HasPrefix(r, "GET ") {
			t.Errorf("sent %s", r)
		}
	}
	if err := h.run("branch", "create", "quiet", "-R", "ada/demo"); err != nil {
		t.Errorf("an ordinary branch: %v", err)
	}
}

// as runs cz for somebody else with write access to the repository.
func (e *stackE2E) as(name string, use func()) (username string) {
	e.t.Helper()
	ctx := context.Background()
	suffix := name + testutil.UniqueSuffix(e.t)
	id := testutil.SeedUser(e.t, e.db, suffix)
	repo, err := e.svc.Repo.Get(ctx, e.repo.Owner, e.repo.Name)
	if err != nil {
		e.t.Fatal(err)
	}
	if err := store.NewRepoStore(e.db).AddPermission(ctx, repo.ID, id, string(model.RoleWriter)); err != nil {
		e.t.Fatal(err)
	}
	return e.asUser(id, "testuser_"+suffix, use)
}

func (e *stackE2E) asUser(id int64, username string, use func()) string {
	e.t.Helper()
	token, _, err := e.svc.AccessToken.Generate(context.Background(), id, "cz", []string{model.ScopeRepoWrite}, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	mine := e.env["CZ_TOKEN"]
	e.env["CZ_TOKEN"] = token
	defer func() { e.env["CZ_TOKEN"] = mine }()
	use()
	return username
}

func TestPrivateStack_EndToEnd(t *testing.T) {
	e := newStackE2E(t)
	for _, b := range []string{"a", "b"} {
		e.cz("stack", "create", b)
		e.commit(b+".txt", b+"\n", "Add "+b)
	}
	e.cz("stack", "submit", "--private")
	e.cz("stack", "create", "c")
	e.commit("c.txt", "c\n", "Add c")
	e.cz("stack", "submit")
	e.wantStack(1, 1, 2, 3)
	if out := e.cz("stack", "view"); strings.Count(out, "open · private") != 3 {
		t.Errorf("view:\n%s", out)
	}
	e.refused("on origin already", "stack", "submit", "--private")
	if got := e.git("config", "--local", "--get-regexp", "proactiveauth"); !strings.HasSuffix(got, " basic") {
		t.Errorf("proactiveAuth = %q", got)
	}

	e.git("switch", "-q", "a")
	e.commit("a2.txt", "a2\n", "More a")
	e.cz("stack", "submit")
	if out := e.cz("stack", "sync"); !strings.Contains(out, "Rebased b") || !strings.Contains(out, "Pushed c") {
		t.Errorf("sync:\n%s", out)
	}

	clone := func() (dir, branches string) {
		dir = filepath.Join(t.TempDir(), "theirs")
		e.app.runGit = nil
		e.cz("repo", "clone", e.repo.String(), dir)
		out, err := exec.Command("git", "-C", dir, "branch", "-r").CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return dir, string(out)
	}
	setting := func(dir string) string {
		out, _ := exec.Command("git", "-C", dir, "config", "--local", "--get-regexp", "proactiveauth").Output()
		return strings.TrimSpace(string(out))
	}
	bob := e.as("bob", func() {
		dir, branches := clone()
		if strings.Contains(branches, "origin/a") || setting(dir) != "" {
			t.Errorf("an uninvited clone has %q and %q", branches, setting(dir))
		}
		if out := e.cz("pr", "list", "-R", e.repo.String()); !strings.Contains(out, "No pull requests") {
			t.Errorf("an uninvited list:\n%s", out)
		}
		e.refused("404", "branch", "invite", "a", "ada", "-R", e.repo.String())
	})
	if out := e.cz("branch", "invite", "b", "@"+bob); out != "Invited "+bob+" to a, b, c\n" {
		t.Errorf("invite: %q", out)
	}
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM users WHERE username = $1`, bob).Scan(&id); err != nil {
		t.Fatal(err)
	}
	e.asUser(id, bob, func() {
		dir, branches := clone()
		if !strings.Contains(branches, "origin/a") || !strings.Contains(setting(dir), "basic") {
			t.Errorf("an invited clone has %q and %q", branches, setting(dir))
		}
	})
	if out := e.cz("branch", "uninvite", "a", bob); !strings.HasPrefix(out, "Removed "+bob) {
		t.Errorf("uninvite: %q", out)
	}

	e.refused("add --publish", "pr", "merge", "1")
	e.cz("pr", "merge", "1", "--publish")
	if out := e.cz("stack", "sync"); !strings.Contains(out, "Deleted a") {
		t.Errorf("sync after the merge:\n%s", out)
	}
	for _, b := range []string{"b", "c"} {
		if e.git("rev-parse", b) != e.git("rev-parse", "origin/"+b) || e.git("merge-base", "origin/main", b) != e.git("rev-parse", "origin/main") {
			t.Errorf("%s isn't what origin has on top of main", b)
		}
	}
}

func TestBranchCreate_Private(t *testing.T) {
	e := newStackE2E(t)
	if out := e.cz("branch", "create", "feat/quiet", "--private"); !strings.HasPrefix(out, "Created feat/quiet, private\n") {
		t.Errorf("create: %q", out)
	}
	b, err := e.api.GetBranch(context.Background(), e.repo, "feat/quiet")
	if err != nil || !b.Private || b.InviteListID == 0 {
		t.Errorf("branch = %+v, %v", b, err)
	}
	if out := e.cz("branch", "create", "open"); out != "Created open\n" {
		t.Errorf("create: %q", out)
	}
	if _, err := e.api.InviteLists(context.Background(), cli.Repo{Owner: e.repo.Owner, Name: "nowhere"}); err == nil || err == cli.ErrNoPrivateBranches {
		t.Errorf("a missing repository: %v", err)
	}
}

const inviteListJSON = `{"id":3,"can_manage":true,"open_pulls":[7,9],"branches":[{"name":"above","pulls":[9]},{"name":"quiet","pulls":[7]}],` +
	`"members":[{"username":"ada","creator":true,"has_access":true},{"username":"bob","creator":false,"invited_by":"ada","has_access":false}]}`

func TestBranchMakeVisible_AsksFirst(t *testing.T) {
	const post = "POST /api/v1/repos/ada/demo/invite-lists/3/make-visible"
	for name, tc := range map[string]struct {
		terminal bool
		stdin    string
		flags    []string
		err      string
	}{
		"no terminal":           {err: "add --publish"},
		"no terminal, answered": {stdin: "y\n", err: "add --publish"},
		"no terminal, flag":     {flags: []string{"--publish"}},
		"terminal, yes":         {terminal: true, stdin: "y\n"},
		"terminal, flag":        {terminal: true, flags: []string{"--publish"}},
		"terminal, no":          {terminal: true, stdin: "n\n", err: "nothing was changed"},
		"terminal, empty":       {terminal: true, stdin: "\n", err: "nothing was changed"},
		"terminal, end":         {terminal: true, err: "nothing was changed"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newRepoHarness(t, routes{
				"GET /api/v1/repos/ada/demo/branches/quiet": reply(200, `{"name":"quiet","sha":"abc","private":true,"invite_list_id":3}`),
				"GET /api/v1/repos/ada/demo/invite-lists/3": reply(200, inviteListJSON),
				post: reply(200, `{"branches":["above","quiet"]}`),
			})
			h.app.stdinTTY, h.app.stdoutTTY, h.stdin = tc.terminal, tc.terminal, tc.stdin
			err := h.run(append([]string{"branch", "make-visible", "quiet", "-R", "ada/demo"}, tc.flags...)...)
			if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
				t.Errorf("err = %v, want %q", err, tc.err)
			}
			if slices.Contains(h.reqs, post) != (tc.err == "") {
				t.Errorf("sent %v", h.reqs)
			}
			if said := h.errOut.String(); len(tc.flags) == 0 {
				for _, want := range []string{"ada/demo", "above", "quiet", "#7, #9", "can't be undone"} {
					if !strings.Contains(said, want) {
						t.Errorf("the warning lacks %q:\n%s", want, said)
					}
				}
			}
		})
	}
}

func TestPRReveal_AsksFirst(t *testing.T) {
	const post = "POST /api/v1/repos/ada/demo/pulls/7/reveal"
	closed := strings.Replace(privatePullJSON, `"open"`, `"closed"`, 1)
	for name, tc := range map[string]struct {
		pull  string
		flags []string
		err   string
	}{
		"no flag": {closed, nil, "add --publish"},
		"flag":    {closed, []string{"--publish"}, ""},
		"open":    {privatePullJSON, []string{"--publish"}, "#7 is open"},
		"visible": {strings.Replace(closed, `"private":true`, `"private":false`, 1), []string{"--publish"}, "#7 isn't private"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newRepoHarness(t, routes{"GET /api/v1/repos/ada/demo/pulls/7": reply(200, tc.pull), post: reply(200, closed)})
			err := h.run(append([]string{"pr", "reveal", "7", "-R", "ada/demo"}, tc.flags...)...)
			if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
				t.Errorf("err = %v, want %q", err, tc.err)
			}
			if slices.Contains(h.reqs, post) != (tc.err == "") {
				t.Errorf("sent %v", h.reqs)
			}
			if name == "no flag" && !strings.Contains(h.errOut.String(), "conversation") {
				t.Errorf("the warning:\n%s", h.errOut)
			}
		})
	}
}

func TestConfirm_CtrlCEndsTheQuestion(t *testing.T) {
	h := newHarness(t)
	h.app.stdinTTY, h.app.stdoutTTY = true, true
	r, w := io.Pipe()
	t.Cleanup(func() { _ = w.Close() })
	h.app.stdin = r
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := h.app.confirmPublish(ctx, "Everybody sees it."); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
}

func TestBranchInvites(t *testing.T) {
	h := newRepoHarness(t, routes{
		"GET /api/v1/repos/ada/demo/branches/quiet": reply(200, `{"name":"quiet","sha":"abc","private":true,"invite_list_id":3}`),
		"GET /api/v1/repos/ada/demo/branches/main":  reply(200, `{"name":"main","sha":"abc"}`),
		"GET /api/v1/repos/ada/demo/invite-lists/3": reply(200, inviteListJSON),
	})
	if err := h.run("branch", "invites", "quiet", "-R", "ada/demo"); err != nil || strings.TrimSpace(h.out.String()) != inviteListJSON {
		t.Errorf("%v, piped output %s", err, h.out)
	}
	h.app.stdoutTTY = true
	if err := h.run("branch", "invites", "quiet", "-R", "ada/demo"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"above, quiet", "creator", "invited by ada, can't read the repository now"} {
		if !strings.Contains(h.out.String(), want) {
			t.Errorf("no %q in\n%s", want, h.out)
		}
	}
	if err := h.run("branch", "invites", "main", "-R", "ada/demo"); err == nil || !strings.Contains(err.Error(), "isn't private") {
		t.Errorf("err = %v", err)
	}
}

func TestPrivateBranchCommands_EndToEnd(t *testing.T) {
	e := newStackE2E(t)
	repo := e.repo.String()
	for _, b := range []string{"a", "b"} {
		e.cz("stack", "create", b)
		e.commit(b+".txt", b+"\n", "Add "+b)
	}
	e.cz("stack", "submit")

	e.refused("default branch", "branch", "make-private", "main")
	if out := e.cz("branch", "make-private", "a"); !strings.HasPrefix(out, "Made a, b private\n") {
		t.Errorf("make private: %q", out)
	}
	e.refused("already private", "branch", "make-private", "a")
	if out := e.cz("branch", "invites", "b"); !strings.Contains(out, "a, b") || !strings.Contains(out, e.repo.Owner) {
		t.Errorf("invites:\n%s", out)
	}

	outsiders := []string{"branch invites", "branch make-private", "branch make-visible --publish"}
	sameAsMissing := func(who string) {
		t.Helper()
		said := func(cmd, name string) string {
			err := e.run(append(strings.Fields(cmd), name, "-R", repo)...)
			if err == nil {
				t.Errorf("%s: %s %s works", who, cmd, name)
				return ""
			}
			return strings.ReplaceAll(err.Error()+e.out.String()+e.errOut.String(), name, "NAME")
		}
		for _, cmd := range outsiders {
			if hidden, missing := said(cmd, "a"), said(cmd, "zz"); hidden != missing {
				t.Errorf("%s: %s answers %q for a hidden branch and %q for a missing one", who, cmd, hidden, missing)
			}
		}
		if hidden, missing := said("pr reveal --publish", "1"), said("pr reveal --publish", "99"); hidden != missing {
			t.Errorf("%s: reveal answers %q for a hidden pull request and %q for a missing one", who, hidden, missing)
		}
	}
	e.as("writer", func() { sameAsMissing("an uninvited writer") })
	reader := testutil.SeedUser(t, e.db, "r"+testutil.UniqueSuffix(t))
	e.asUser(reader, "", func() { sameAsMissing("a reader") })

	invited := e.as("invited", func() {})
	e.cz("branch", "invite", "a", invited)
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM users WHERE username = $1`, invited).Scan(&id); err != nil {
		t.Fatal(err)
	}
	e.asUser(id, invited, func() {
		e.cz("branch", "invites", "a", "-R", repo)
		e.refused("only the person who made this list", "branch", "make-visible", "a", "--publish", "-R", repo)
	})

	e.cz("pr", "close", "2")
	e.asUser(id, invited, func() {
		e.refused("only the person who made this list", "pr", "reveal", "2", "--publish", "-R", repo)
	})
	e.refused("add --publish", "branch", "make-visible", "a")
	if said := e.errOut.String(); !strings.Contains(said, "#1") || strings.Contains(said, "#2") {
		t.Errorf("the warning:\n%s", said)
	}
	if out := e.cz("branch", "make-visible", "a", "--publish"); out != "Made a, b visible\n" {
		t.Errorf("make visible: %q", out)
	}
	e.refused("isn't private", "branch", "make-visible", "a", "--publish")
	e.refused("isn't private", "pr", "reveal", "1", "--publish")
	if out := e.cz("pr", "reveal", "2", "--publish"); out != "Revealed #2\n" {
		t.Errorf("reveal: %q", out)
	}
	e.as("later", func() { e.cz("pr", "view", "2", "-R", repo) })
}

func TestPrivateBranchCommands_Scopes(t *testing.T) {
	e := newStackE2E(t)
	e.cz("stack", "create", "quiet")
	e.commit("q.txt", "q\n", "Add q")
	e.cz("stack", "submit", "--private")
	e.cz("pr", "close", "1")
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM users WHERE username = $1`, e.repo.Owner).Scan(&id); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{model.ScopeRepoRead, model.ScopePullsWrite} {
		token, _, err := e.svc.AccessToken.Generate(context.Background(), id, "cz", []string{scope}, nil)
		if err != nil {
			t.Fatal(err)
		}
		e.env["CZ_TOKEN"] = token
		e.cz("branch", "invites", "quiet")
		for _, args := range [][]string{{"branch", "make-private", "main"}, {"branch", "make-visible", "quiet", "--publish"}, {"pr", "reveal", "1", "--publish"}} {
			e.refused(`lacks scope "repo:write"`, args...)
		}
	}
}
