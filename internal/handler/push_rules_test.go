package handler_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/storage/filesystem"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const protectedFile = ".cloudzilla/workflows/ci.yml"

type pushRuleEnv struct {
	*ciPushEnv
	t *testing.T
	c *testutil.PushClient
}

func newPushRuleEnv(t *testing.T, rules model.PushRules) *pushRuleEnv {
	t.Helper()
	e := &pushRuleEnv{ciPushEnv: newCIPushEnv(t), t: t}
	e.c = testutil.NewPushClient(t, e.r.git)
	e.set(rules)
	return e
}

func (e *pushRuleEnv) set(rules model.PushRules) {
	e.t.Helper()
	rules.RepoID = e.r.id
	if err := e.svcs.PushRule.Save(e.t.Context(), &rules); err != nil {
		e.t.Fatal(err)
	}
}

// try pushes to a new ref and reports its status, with the pushed commit's short hash as <sha>.
func (e *pushRuleEnv) try(ref plumbing.ReferenceName, to plumbing.Hash) string {
	e.t.Helper()
	status := receivePackOf(e.t, e.h, e.r, e.c.Pack(), &packp.Command{Name: ref, New: to})[ref]
	return strings.ReplaceAll(status, to.String()[:7], "<sha>")
}

func (e *pushRuleEnv) want(what, got, want string) {
	e.t.Helper()
	if got != want {
		e.t.Errorf("%s = %q, want %q", what, got, want)
	}
}

func TestPushRules_FileSize(t *testing.T) {
	e := newPushRuleEnv(t, model.PushRules{MaxFileBytes: 2048})
	base := e.r.mainTip
	refusal := func(path, size, more string) string {
		return "file too large: " + path + " in <sha> is " + size + ", over this repository's limit of 2 KB" + more + "; remove it from the commit or use Git LFS"
	}

	big := e.c.Commit(base, map[string]string{"assets/demo.mp4": strings.Repeat("a", 5000)}, "add")
	e.want("too large", e.try("refs/heads/a", big), refusal("assets/demo.mp4", "4.9 KB", ""))
	two := e.c.Commit(base, map[string]string{"a/1": strings.Repeat("a", 4096), "a/2": strings.Repeat("b", 4096), "a/3": strings.Repeat("c", 4096)}, "add")
	e.want("three", e.try("refs/heads/a", two), refusal("a/1", "4 KB", " (and 2 more)"))
	e.want("exactly the limit", e.try("refs/heads/fits", e.c.Commit(base, map[string]string{"fits": strings.Repeat("a", 2048)}, "add")), "ok")
	over := e.c.Commit(base, map[string]string{"over": strings.Repeat("a", 2049)}, "add")
	e.want("a byte over", e.try("refs/heads/a", over),
		"file too large: over in <sha> is 2049 bytes, over this repository's limit of 2048 bytes; remove it from the commit or use Git LFS")

	added := e.c.Commit(base, map[string]string{"gone.bin": strings.Repeat("g", 4096)}, "add")
	removed := e.c.Commit(added, map[string]string{"gone.bin": ""}, "remove")
	if got := e.try("refs/heads/a", removed); !strings.HasPrefix(got, "file too large: gone.bin in "+added.String()[:7]) {
		t.Errorf("added and removed = %q", got)
	}
	blob := e.c.Blob(strings.Repeat("t", 4096))
	e.want("a tagged blob", e.try("refs/tags/blob", blob), "file too large: the file <sha> is 4 KB, over this repository's limit of 2 KB; remove it from the commit or use Git LFS")
	if _, err := e.r.git.Reference("refs/heads/a", true); err == nil {
		t.Error("a refused branch exists")
	}
}

func TestPushRules_OldFilesAreNotJudgedAgain(t *testing.T) {
	e := newPushRuleEnv(t, model.PushRules{})
	old := e.c.Commit(e.r.mainTip, map[string]string{"old.bin": strings.Repeat("o", 4096)}, "bad words")
	e.want("before the rules", e.try("refs/heads/old", old), "ok")
	e.set(model.PushRules{MaxFileBytes: 2048, ProtectedPaths: []string{"*.bin"}, CommitMessagePattern: "^fix: "})

	e.want("another branch at it", e.try("refs/heads/again", old), "ok")
	e.want("a commit on top", e.try("refs/heads/top", e.c.Commit(old, map[string]string{"n.txt": "n\n"}, "fix: n")), "ok")

	fork := e.c.Commit(e.r.mainTip, map[string]string{"theirs.bin": strings.Repeat("f", 4096)}, "from a fork")
	e.set(model.PushRules{})
	e.want("store the fork's commit", e.try("refs/heads/theirs", fork), "ok")
	if err := e.r.git.Storer.SetReference(plumbing.NewHashReference("refs/pull/9/head", fork)); err != nil {
		t.Fatal(err)
	}
	if err := e.r.git.Storer.RemoveReference("refs/heads/theirs"); err != nil {
		t.Fatal(err)
	}
	e.set(model.PushRules{MaxFileBytes: 2048})
	if got := e.try("refs/heads/taken", fork); !strings.HasPrefix(got, "file too large: theirs.bin") {
		t.Errorf("a commit only refs/pull holds = %q", got)
	}
}

func TestPushRules_ProtectedPaths(t *testing.T) {
	e := newPushRuleEnv(t, model.PushRules{})
	base := e.c.Commit(e.r.mainTip, map[string]string{protectedFile: pushedWorkflow, "ci.yml": "x\n", "src/a.go": "a\n"}, "base")
	e.push(t, e.c, &packp.Command{Name: mainRef, Old: e.r.mainTip, New: base})
	rules := model.PushRules{ProtectedPaths: []string{".cloudzilla/**", "*.lock"}}
	e.set(rules)

	refused := func(path, pattern string) string {
		return "protected path: " + path + ", changed in <sha>, matches \"" + pattern + "\""
	}
	for name, tt := range map[string]struct {
		commit plumbing.Hash
		want   string
	}{
		"edit":       {e.c.Commit(base, map[string]string{protectedFile: "edited\n"}, "x"), refused(protectedFile, ".cloudzilla/**")},
		"add":        {e.c.Commit(base, map[string]string{"go.lock": "x\n"}, "x"), refused("go.lock", "*.lock")},
		"delete":     {e.c.Commit(base, map[string]string{protectedFile: ""}, "x"), refused(protectedFile, ".cloudzilla/**")},
		"rename in":  {e.c.Commit(base, map[string]string{"ci.yml": "", ".cloudzilla/x.yml": "x\n"}, "x"), refused(".cloudzilla/x.yml", ".cloudzilla/**")},
		"rename out": {e.c.Commit(base, map[string]string{protectedFile: "", "old.yml": pushedWorkflow}, "x"), refused(protectedFile, ".cloudzilla/**")},
		"mode":       {e.c.MakeExecutable(base, protectedFile, "x"), refused(protectedFile, ".cloudzilla/**")},
		"folder to file": {e.c.Commit(base, map[string]string{protectedFile: "", ".cloudzilla": "x\n"}, "x"),
			refused(protectedFile, ".cloudzilla/**")},
		"root commit":        {e.c.Commit(plumbing.ZeroHash, map[string]string{protectedFile: "x\n"}, "x"), refused(protectedFile, ".cloudzilla/**")},
		"below a folder":     {e.c.Commit(base, map[string]string{"src/go.lock": "x\n"}, "x"), "ok"},
		"another file":       {e.c.Commit(base, map[string]string{"src/a.go": "b\n"}, "x"), "ok"},
		"another executable": {e.c.MakeExecutable(base, "src/a.go", "x"), "ok"},
	} {
		e.want(name, e.try(plumbing.NewBranchReferenceName("t/"+strings.ReplaceAll(name, " ", "-")), tt.commit), tt.want)
	}

	edit := e.c.Commit(base, map[string]string{protectedFile: "listed\n"}, "x")
	e.want("as a tag", e.try("refs/tags/v1", edit), refused(protectedFile, ".cloudzilla/**"))
	rules.Allowances = []model.BranchAllowance{{UserID: &e.r.owner.id}}
	e.set(rules)
	e.want("a listed pusher", e.try("refs/heads/listed", edit), "ok")
}

func TestPushRules_MergeCommits(t *testing.T) {
	e := newPushRuleEnv(t, model.PushRules{})
	base := e.c.Commit(e.r.mainTip, map[string]string{protectedFile: "one\n", "app.txt": "a\n"}, "base")
	upstream := e.c.Commit(base, map[string]string{protectedFile: "two\n"}, "somebody listed")
	topic := e.c.Commit(base, map[string]string{"topic.txt": "t\n"}, "topic")
	e.push(t, e.c, &packp.Command{Name: mainRef, Old: e.r.mainTip, New: upstream}, &packp.Command{Name: topicRef, New: topic})
	e.set(model.PushRules{ProtectedPaths: []string{".cloudzilla/**"}, CommitMessagePattern: "^fix: "})
	parents := []plumbing.Hash{topic, upstream}

	for name, tt := range map[string]struct {
		file string
		ok   bool
	}{"brings": {"two\n", true}, "drops": {"one\n", false}, "rewrites": {"three\n", false}, "deletes": {"", false}} {
		got := e.try(plumbing.NewBranchReferenceName("m-"+name), e.c.Merge(parents, map[string]string{protectedFile: tt.file}, "Merge main"))
		if tt.ok && got != "ok" || !tt.ok && !strings.HasPrefix(got, "protected path: "+protectedFile+", changed in <sha>") {
			t.Errorf("a merge that %s the change = %q", name, got)
		}
	}
	other := e.c.Commit(plumbing.ZeroHash, map[string]string{"z.txt": "z\n"}, "fix: unrelated")
	e.want("an unrelated history", e.try("refs/heads/unrelated", e.c.Merge([]plumbing.Hash{upstream, other}, nil, "Merge")), "ok")
	octopus := e.c.Merge([]plumbing.Hash{upstream, topic, other}, nil, "Merge")
	if got := e.try("refs/heads/octopus", octopus); !strings.HasPrefix(got, "protected path: ") {
		t.Errorf("an octopus whose parents disagree = %q", got)
	}
}

func TestPushRules_CommitMessage(t *testing.T) {
	e := newPushRuleEnv(t, model.PushRules{CommitMessagePattern: `^(feat|fix): .+$`})
	commit := func(msg string) plumbing.Hash { return e.c.Commit(e.r.mainTip, map[string]string{"n.txt": msg}, msg) }

	e.want("no match", e.try("refs/heads/a", commit("wip\x1b[31m\n\nbody")), `commit message: <sha> "wip[31m" doesn't match this repository's pattern ^(feat|fix): .+$`)
	e.want("with a body", e.try("refs/heads/b", commit("feat: n\n\nWhy it matters.\n")), "ok")
	first := commit("nope")
	second := e.c.Commit(first, map[string]string{"m.txt": "m\n"}, "fix: m")
	if got := e.try("refs/heads/a", second); !strings.Contains(got, first.String()[:7]+` "nope"`) {
		t.Errorf("an older commit = %q", got)
	}
}

func TestPushRules_AdminBypassIsAudited(t *testing.T) {
	e := newPushRuleEnv(t, model.PushRules{CommitMessagePattern: "^fix: ", AllowAdminBypass: true})
	count := func() (n int) {
		if err := e.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'push_rules.bypass' AND target_id = $1`, e.r.id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	e.want("allowed", e.try("refs/heads/a", e.c.Commit(e.r.mainTip, map[string]string{"a": "a"}, "fix: a")), "ok")
	if count() != 0 {
		t.Error("a push no rule refused recorded a bypass")
	}
	e.want("bypassed", e.try("refs/heads/b", e.c.Commit(e.r.mainTip, map[string]string{"b": "b"}, "b")), "ok")
	if count() != 1 {
		t.Errorf("%d bypasses, want 1", count())
	}
}

func TestPushRules_FailClosed(t *testing.T) {
	const internal = "internal error checking repository rules"
	t.Run("an expression that no longer compiles", func(t *testing.T) {
		e := newPushRuleEnv(t, model.PushRules{CommitMessagePattern: "x"})
		testutil.Exec(t, e.db, `UPDATE repo_push_rules SET commit_message_pattern = '(' WHERE repo_id = $1`, e.r.id)
		e.want("push", e.try("refs/heads/a", e.c.Commit(e.r.mainTip, nil, "x")), internal)
	})
	t.Run("an unreadable parent", func(t *testing.T) {
		e := newPushRuleEnv(t, model.PushRules{MaxFileBytes: 1024})
		child := e.c.Commit(e.r.mainTip, map[string]string{"a": "a"}, "x")
		pack := e.c.Pack()
		tree := treeOf(t, e.r, e.r.mainTip).String()
		loose := filepath.Join(gitDir(t, e.r.git), "objects", tree[:2], tree[2:])
		if err := os.Remove(loose); err != nil {
			t.Skipf("the base tree isn't loose: %v", err)
		}
		got := receivePackOf(t, e.h, e.r, pack, &packp.Command{Name: "refs/heads/a", New: child})["refs/heads/a"]
		if got == "ok" || strings.Contains(got, "objects") {
			t.Errorf("push = %q", got)
		}
	})
	t.Run("a folder listed twice", func(t *testing.T) {
		e := newPushRuleEnv(t, model.PushRules{ProtectedPaths: []string{".cloudzilla/**"}})
		blob := e.c.Blob("x\n")
		dup := object.TreeEntry{Name: "dup", Mode: filemode.Regular, Hash: blob}
		commit := e.c.CommitTree(e.r.mainTip, e.c.Tree(dup, dup), "x")
		e.want("push", e.try("refs/heads/a", commit), "malformed commit: <sha> lists dup twice")
	})
}

func TestPushRules_ARefusedPushFilesNoSecretAlert(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)
	if err := e.svcs.PushRule.Save(t.Context(), &model.PushRules{RepoID: e.r.id, CommitMessagePattern: "^fix: "}); err != nil {
		t.Fatal(err)
	}
	c := testutil.NewPushClient(t, e.r.git)
	bad := c.Commit(e.r.mainTip, map[string]string{"deploy.env": "AWS_ACCESS_KEY_ID=" + awsKey + "\n"}, "add key")
	refs := receivePackOf(t, e.h, e.r, c.Pack(), &packp.Command{Name: topicRef, New: bad})
	if got := refs[topicRef]; !strings.HasPrefix(got, "commit message: ") {
		t.Errorf("status = %q", got)
	}
	if alerts, _, err := e.svcs.SecretAlert.List(t.Context(), service.FullView(&model.Repository{ID: e.r.id}), "", "", 1); err != nil || len(alerts) != 0 {
		t.Errorf("alerts = %v, %v", alerts, err)
	}
}

func gitDir(t *testing.T, repo *gogit.Repository) string {
	t.Helper()
	st, ok := repo.Storer.(*filesystem.Storage)
	if !ok {
		t.Fatalf("storer is %T", repo.Storer)
	}
	return st.Filesystem().Root()
}

func TestPushRules_RenamingABranchInOnePushIsNotNewHistory(t *testing.T) {
	e := newPushRuleEnv(t, model.PushRules{})
	old := e.c.Commit(e.r.mainTip, map[string]string{"old.bin": strings.Repeat("o", 4096)}, "wip")
	e.want("before the rules", e.try("refs/heads/old", old), "ok")
	e.set(model.PushRules{MaxFileBytes: 2048, ProtectedPaths: []string{"*.bin"}, CommitMessagePattern: "^fix: "})

	refs := receivePackOf(t, e.h, e.r, e.c.Pack(),
		&packp.Command{Name: "refs/heads/old", Old: old}, &packp.Command{Name: "refs/heads/new", New: old})
	e.want("the delete", refs["refs/heads/old"], "ok")
	e.want("the create", refs["refs/heads/new"], "ok")
}

func TestPushRules_AnUnreadableTipFailsOnlyItsOwnRef(t *testing.T) {
	e := newPushRuleEnv(t, model.PushRules{MaxFileBytes: 2048})
	broken := e.c.CommitTree(missingCommit, e.c.Tree(), "orphan")
	fits := e.c.Commit(e.r.mainTip, map[string]string{"a": "a"}, "a")
	large := e.c.Commit(e.r.mainTip, map[string]string{"b": strings.Repeat("b", 4096)}, "b")

	refs := receivePackOf(t, e.h, e.r, e.c.Pack(), &packp.Command{Name: "refs/heads/broken", New: broken},
		&packp.Command{Name: "refs/heads/fits", New: fits}, &packp.Command{Name: "refs/heads/large", New: large})
	e.want("the broken ref", refs["refs/heads/broken"], gittransport.ErrMissingObjects.Error())
	e.want("a good ref", refs["refs/heads/fits"], "ok")
	if got := refs["refs/heads/large"]; !strings.HasPrefix(got, "file too large: b in ") {
		t.Errorf("a refused ref = %q", got)
	}
}

func TestPushRules_AFolderListedAsSomethingElse(t *testing.T) {
	for name, rules := range map[string]model.PushRules{
		"paths": {ProtectedPaths: []string{".cloudzilla/**"}},
		"size":  {MaxFileBytes: 2048},
	} {
		for kind, mode := range map[string]filemode.FileMode{"file": filemode.Regular, "symlink": filemode.Symlink, "submodule": filemode.Submodule} {
			t.Run(name+" "+kind, func(t *testing.T) {
				e := newPushRuleEnv(t, rules)
				inner := e.c.Tree(object.TreeEntry{Name: "ci.yml", Mode: filemode.Regular, Hash: e.c.Blob(strings.Repeat("x", 4096))})
				root := e.c.Tree(object.TreeEntry{Name: ".cloudzilla", Mode: mode, Hash: inner})
				e.want("push", e.try("refs/heads/a", e.c.CommitTree(e.r.mainTip, root, "x")),
					"malformed commit: <sha> lists the folder .cloudzilla as something else")
			})
		}
	}
	e := newPushRuleEnv(t, model.PushRules{MaxFileBytes: 2048, ProtectedPaths: []string{".cloudzilla/**"}})
	stand := e.c.Tree(object.TreeEntry{Name: ".cloudzilla", Mode: filemode.Submodule, Hash: missingCommit})
	e.want("a submodule in front of a protected folder", e.try("refs/heads/a", e.c.CommitTree(e.r.mainTip, stand, "x")),
		`protected path: the submodule .cloudzilla in <sha> stands in for ".cloudzilla/**"`)
	root := e.c.Tree(object.TreeEntry{Name: "lib", Mode: filemode.Submodule, Hash: missingCommit})
	e.want("a real submodule", e.try("refs/heads/a", e.c.CommitTree(e.r.mainTip, root, "x")), "ok")
}

func TestPushRules_MovingAnOldLargeFile(t *testing.T) {
	e := newPushRuleEnv(t, model.PushRules{})
	large := strings.Repeat("o", 4096)
	old := e.c.Commit(e.r.mainTip, map[string]string{"a/old.bin": large}, "add")
	e.want("before the limit", e.try("refs/heads/old", old), "ok")
	e.set(model.PushRules{MaxFileBytes: 2048})

	moved := e.c.Commit(old, map[string]string{"a/old.bin": "", "b/new.bin": large}, "move")
	e.want("a move", e.try("refs/heads/moved", moved), "ok")
	if got := e.try("refs/heads/changed", e.c.Commit(old, map[string]string{"b/new.bin": large + "o"}, "change")); !strings.HasPrefix(got, "file too large: b/new.bin") {
		t.Errorf("a changed copy = %q", got)
	}
}

func TestPush_ServerRefsAreRefused(t *testing.T) {
	e := newPushRuleEnv(t, model.PushRules{})
	e.want("a pull request's head", e.try("refs/pull/1/head", e.r.mainTip), "refs/pull/ is reserved for pull requests")
	e.want("a queue commit", e.try("refs/queue/1", e.r.mainTip), "refs/queue/ is reserved for merge queues")
	e.want("another spelling", e.try("refs/QUEUE/1", e.r.mainTip), "refs/queue/ is reserved for merge queues")
	if got := e.try("refs/heads/../queue/1", e.r.mainTip); got == "ok" {
		t.Error("a path to the queue's refs was accepted")
	}
}
