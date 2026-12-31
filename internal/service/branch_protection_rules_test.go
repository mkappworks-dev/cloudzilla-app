package service_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type rulesEnv struct {
	t   *testing.T
	ctx context.Context
	db  *sql.DB
	// signing commits with an instance key; plain shares its database and repositories but has no key, so its commits
	// are unsigned and it can't sign a merge, yet it still trusts the key that signed the others.
	signing, plain *service.Services
	repo           *model.Repository
	orgID          int64
	org            string
	admin, writer  int64
	alice, carol   int64
	coreTeamID     int64
	gitDir         string
}

func newRulesEnv(t *testing.T) *rulesEnv {
	t.Helper()
	db := testutil.OpenFreshTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	root := t.TempDir()
	cfg := func(key string) *config.Config {
		return &config.Config{Git: config.GitConfig{ReposRoot: root}, Security: config.SecurityConfig{SecretKey: key}}
	}
	e := &rulesEnv{
		t: t, ctx: context.Background(), db: db, org: "org" + suffix,
		signing: service.New(store.New(db), cfg(strings.Repeat("k", 32))),
		plain:   service.New(store.New(db), cfg("")),
		admin:   testutil.SeedUser(t, db, "adm"+suffix),
		writer:  testutil.SeedUser(t, db, "wri"+suffix),
		alice:   testutil.SeedUser(t, db, "ali"+suffix),
		carol:   testutil.SeedUser(t, db, "car"+suffix),
	}
	var repoID int64
	if err := db.QueryRow(`INSERT INTO organizations (name) VALUES ($1) RETURNING id`, e.org).Scan(&e.orgID); err != nil {
		t.Fatal(err)
	}
	testutil.DeleteOrgOnCleanup(t, db, e.orgID)
	testutil.Exec(t, db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'owner'), ($1, $3, 'member'), ($1, $4, 'member'), ($1, $5, 'member')`,
		e.orgID, e.admin, e.writer, e.alice, e.carol)
	if err := db.QueryRow(`INSERT INTO repositories (owner_name, org_id, name) VALUES ($1, $2, 'app') RETURNING id`, e.org, e.orgID).Scan(&repoID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM repositories WHERE id = $1`, repoID) })
	testutil.Exec(t, db, `INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'writer')`, repoID, e.writer)
	if err := db.QueryRow(`INSERT INTO teams (org_id, name, slug) VALUES ($1, 'core', 'core') RETURNING id`, e.orgID).Scan(&e.coreTeamID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `INSERT INTO team_members (team_id, user_id) VALUES ($1, $2)`, e.coreTeamID, e.carol)

	var err error
	if e.repo, err = store.NewRepoStore(db).GetByID(e.ctx, repoID); err != nil {
		t.Fatal(err)
	}
	if e.gitDir, err = service.RepoDir(root, e.org, "app.git"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(e.gitDir), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.InitBareRepo(t, e.gitDir)
	return e
}

func (e *rulesEnv) rule(bp *model.BranchProtection) *model.BranchProtection {
	e.t.Helper()
	bp.RepoID = e.repo.ID
	if err := e.signing.BranchProtection.Create(e.ctx, bp); err != nil {
		e.t.Fatalf("create rule: %v", err)
	}
	return bp
}

func (e *rulesEnv) commit(svcs *service.Services, branch, path, content string) plumbing.Hash {
	e.t.Helper()
	upd, err := svcs.Code.CommitFile(context.Background(), service.FullViewOf(e.org, "app"), branch, path, []byte(content), service.GitAuthor{Name: "T", Email: "t@test.invalid"}, "edit "+path)
	if err != nil {
		e.t.Fatalf("commit %s on %s: %v", path, branch, err)
	}
	return upd.New
}

func (e *rulesEnv) branch(name, from string) {
	e.t.Helper()
	if err := e.signing.Code.CreateBranch(context.Background(), service.FullViewOf(e.org, "app"), name, from); err != nil {
		e.t.Fatalf("create branch %s: %v", name, err)
	}
}

func (e *rulesEnv) gitRepo() *gogit.Repository {
	e.t.Helper()
	r, err := gogit.PlainOpen(e.gitDir)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *rulesEnv) pull(head plumbing.Hash) *model.PullRequest {
	e.t.Helper()
	pr := &model.PullRequest{BaseBranch: "main", HeadBranch: "feature", Number: 1}
	if err := e.db.QueryRow(
		`INSERT INTO pull_requests (repo_id, number, author_id, title, body, state, head_branch, base_branch, head_sha)
		 VALUES ($1, 1, $2, 't', '', 'open', 'feature', 'main', $3) RETURNING id`,
		e.repo.ID, e.writer, head.String()).Scan(&pr.ID); err != nil {
		e.t.Fatalf("seed pull request: %v", err)
	}
	e.t.Cleanup(func() {
		testutil.Exec(e.t, e.db, `DELETE FROM pull_reviews WHERE pull_id = $1`, pr.ID)
		testutil.Exec(e.t, e.db, `DELETE FROM pull_requests WHERE id = $1`, pr.ID)
	})
	return pr
}

func (e *rulesEnv) approve(reviewer int64) {
	e.t.Helper()
	if _, err := e.signing.PullReview.SubmitReview(e.ctx, e.org, "app", 1, reviewer, "rev", "approved", "", ""); err != nil {
		e.t.Fatalf("approve: %v", err)
	}
}

func (e *rulesEnv) checkMerge(pr *model.PullRequest, head plumbing.Hash, by int64, strategy string) error {
	return e.signing.BranchProtection.CheckMerge(e.ctx, e.repo.ID, pr, head.String(), service.MergeBy{UserID: by, Strategy: strategy})
}

func TestPushAllowlist_UsersTeamsAndEmptyList(t *testing.T) {
	e := newRulesEnv(t)
	svc := e.signing.BranchProtection
	e.rule(&model.BranchProtection{Pattern: "locked", PushAllowances: []model.BranchAllowance{{UserID: &e.alice}}})
	e.rule(&model.BranchProtection{Pattern: "team", PushAllowances: []model.BranchAllowance{{TeamID: &e.coreTeamID}}})
	e.rule(&model.BranchProtection{Pattern: "open"})

	for _, tc := range []struct {
		branch string
		user   int64
		want   error
	}{
		{"locked", e.alice, nil},
		{"locked", e.carol, service.ErrPushNotAllowed},
		{"locked", 0, service.ErrPushNotAllowed},
		{"team", e.carol, nil},
		{"team", e.alice, service.ErrPushNotAllowed},
		{"open", e.alice, nil},
		{"open", 0, nil},
		{"unprotected", e.alice, nil},
	} {
		if err := svc.CheckPush(e.ctx, e.repo.ID, tc.user, tc.branch, false); !errors.Is(err, tc.want) {
			t.Errorf("CheckPush(%s, user %d) = %v, want %v", tc.branch, tc.user, err, tc.want)
		}
	}
	if err := svc.CheckDelete(e.ctx, e.repo.ID, e.carol, "locked"); !errors.Is(err, service.ErrPushNotAllowed) {
		t.Errorf("CheckDelete by an unlisted user = %v, want ErrPushNotAllowed", err)
	}
	if err := svc.CheckWebCommit(e.ctx, e.repo.ID, e.carol, "locked"); !errors.Is(err, service.ErrPushNotAllowed) {
		t.Errorf("CheckWebCommit by an unlisted user = %v, want ErrPushNotAllowed", err)
	}

	testutil.Exec(t, e.db, `DELETE FROM team_members WHERE team_id = $1`, e.coreTeamID)
	if err := svc.CheckPush(e.ctx, e.repo.ID, e.carol, "team", false); !errors.Is(err, service.ErrPushNotAllowed) {
		t.Errorf("after leaving the team: %v, want ErrPushNotAllowed", err)
	}
}

func TestPushAllowlist_AppliesToReceivePackCommands(t *testing.T) {
	e := newRulesEnv(t)
	tip := e.commit(e.signing, "main", "a.txt", "a")
	e.rule(&model.BranchProtection{Pattern: "main", PushAllowances: []model.BranchAllowance{{UserID: &e.alice}}})
	cmd := &packp.Command{Name: plumbing.NewBranchReferenceName("main"), Old: tip, New: tip}

	if err := e.signing.BranchProtection.CheckPushCommand(e.ctx, e.repo.ID, e.carol, e.gitRepo(), cmd); !errors.Is(err, service.ErrPushNotAllowed) {
		t.Errorf("unlisted pusher = %v, want ErrPushNotAllowed", err)
	}
	if err := e.signing.BranchProtection.CheckPushCommand(e.ctx, e.repo.ID, e.alice, e.gitRepo(), cmd); err != nil {
		t.Errorf("listed pusher = %v, want nil", err)
	}
}

func TestMergeAllowlist(t *testing.T) {
	e := newRulesEnv(t)
	e.rule(&model.BranchProtection{Pattern: "main", MergeAllowances: []model.BranchAllowance{{UserID: &e.alice}, {TeamID: &e.coreTeamID}}})
	pr := &model.PullRequest{ID: -1, BaseBranch: "main"}
	for _, tc := range []struct {
		user int64
		want error
	}{{e.alice, nil}, {e.carol, nil}, {e.writer, service.ErrMergeNotAllowed}, {0, service.ErrMergeNotAllowed}} {
		if err := e.checkMerge(pr, plumbing.ZeroHash, tc.user, "ff"); !errors.Is(err, tc.want) {
			t.Errorf("merge by %d = %v, want %v", tc.user, err, tc.want)
		}
	}
	e.rule(&model.BranchProtection{Pattern: "dev"})
	if err := e.checkMerge(&model.PullRequest{ID: -1, BaseBranch: "dev"}, plumbing.ZeroHash, e.writer, "ff"); err != nil {
		t.Errorf("empty merge list = %v, want anyone", err)
	}
}

func TestAdminBypass(t *testing.T) {
	e := newRulesEnv(t)
	svc := e.signing.BranchProtection
	on := e.rule(&model.BranchProtection{Pattern: "main", RequirePullRequest: true, AllowAdminBypass: true,
		MergeAllowances: []model.BranchAllowance{{UserID: &e.alice}}})
	e.rule(&model.BranchProtection{Pattern: "strict", RequirePullRequest: true})
	pr := &model.PullRequest{ID: -1, BaseBranch: "main"}
	audited := func() int {
		var n int
		if err := e.db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND actor_id = $2`,
			model.AuditActionBranchProtectionBypass, e.admin).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	if err := svc.CheckPush(e.ctx, e.repo.ID, e.admin, "main", false); err != nil {
		t.Errorf("admin push with bypass on = %v, want nil", err)
	}
	if audited() != 1 {
		t.Errorf("audit rows after a bypassed push = %d, want 1", audited())
	}
	if err := e.checkMerge(pr, plumbing.ZeroHash, e.admin, "ff"); err != nil {
		t.Errorf("admin merge with bypass on = %v, want nil", err)
	}
	if err := svc.CheckPush(e.ctx, e.repo.ID, e.writer, "main", false); !errors.Is(err, service.ErrPushRequiresPR) {
		t.Errorf("non-admin push with bypass on = %v, want ErrPushRequiresPR", err)
	}
	if err := svc.CheckPush(e.ctx, e.repo.ID, e.admin, "strict", false); !errors.Is(err, service.ErrPushRequiresPR) {
		t.Errorf("admin push with bypass off = %v, want ErrPushRequiresPR", err)
	}

	before := audited()
	if err := svc.CheckPush(e.ctx, e.repo.ID, e.admin, "unprotected", false); err != nil || audited() != before {
		t.Errorf("an allowed push recorded a bypass (err %v)", err)
	}

	on.AllowAdminBypass = false
	if err := svc.Update(e.ctx, e.repo.ID, on); err != nil {
		t.Fatal(err)
	}
	if err := e.checkMerge(pr, plumbing.ZeroHash, e.admin, "ff"); !errors.Is(err, service.ErrMergeNotAllowed) {
		t.Errorf("admin merge after turning bypass off = %v, want ErrMergeNotAllowed", err)
	}
}

func TestSignedCommits_PushNamesTheUnsignedCommit(t *testing.T) {
	e := newRulesEnv(t)
	e.commit(e.signing, "main", "a.txt", "a")
	e.rule(&model.BranchProtection{Pattern: "release*", RequireSignedCommits: true})
	e.branch("release-1", "main")
	signed := e.commit(e.signing, "release-1", "b.txt", "b")
	unsigned := e.commit(e.plain, "release-1", "c.txt", "c")
	later := e.commit(e.plain, "release-1", "d.txt", "d")
	svc := e.signing.BranchProtection
	push := func(from, to plumbing.Hash, branch string) error {
		cmd := &packp.Command{Name: plumbing.NewBranchReferenceName(branch), Old: from, New: to}
		return svc.CheckPushCommand(e.ctx, e.repo.ID, e.alice, e.gitRepo(), cmd)
	}

	if err := push(plumbing.ZeroHash, signed, "release-2"); err != nil {
		t.Errorf("new branch of verified commits = %v, want nil", err)
	}
	err := push(signed, later, "release-1")
	if !errors.Is(err, service.ErrUnsignedCommit) || !strings.Contains(err.Error(), unsigned.String()) {
		t.Errorf("push of unsigned commits = %v, want ErrUnsignedCommit naming the first, %s", err, unsigned)
	}
	if err := push(plumbing.ZeroHash, later, "topic"); err != nil {
		t.Errorf("unprotected branch = %v, want nil", err)
	}
	if err := svc.CheckDelete(e.ctx, e.repo.ID, e.alice, "release-1"); err != nil {
		t.Errorf("delete needs no signatures = %v, want nil", err)
	}
}

func TestSignedCommits_WebCommitsNeedAnInstanceKey(t *testing.T) {
	e := newRulesEnv(t)
	e.rule(&model.BranchProtection{Pattern: "main", RequireSignedCommits: true})
	if err := e.signing.BranchProtection.CheckWebCommit(e.ctx, e.repo.ID, e.alice, "main"); err != nil {
		t.Errorf("with an instance key = %v, want nil", err)
	}
	if err := e.plain.BranchProtection.CheckWebCommit(e.ctx, e.repo.ID, e.alice, "main"); !errors.Is(err, service.ErrUnsignedCommit) {
		t.Errorf("without an instance key = %v, want ErrUnsignedCommit", err)
	}
}

func TestSignedCommits_MergeNeedsVerifiedCommitsAndAKeyForServerCommits(t *testing.T) {
	e := newRulesEnv(t)
	e.commit(e.signing, "main", "a.txt", "a")
	e.rule(&model.BranchProtection{Pattern: "main", RequireSignedCommits: true})
	e.branch("feature", "main")
	verified := e.commit(e.signing, "feature", "b.txt", "b")
	pr := e.pull(verified)

	if err := e.checkMerge(pr, verified, e.alice, "ff"); err != nil {
		t.Fatalf("verified commits, fast-forward = %v, want nil", err)
	}
	if err := e.checkMerge(pr, verified, e.alice, "squash"); err != nil {
		t.Errorf("verified commits, squash with a key = %v, want nil", err)
	}
	for _, strategy := range []string{"merge", "squash"} {
		err := e.plain.BranchProtection.CheckMerge(e.ctx, e.repo.ID, pr, verified.String(), service.MergeBy{UserID: e.alice, Strategy: strategy})
		if !errors.Is(err, service.ErrUnsignedCommit) || !strings.Contains(err.Error(), "instance signing key") {
			t.Errorf("%s without an instance key = %v, want ErrUnsignedCommit naming the key", strategy, err)
		}
	}
	if err := e.plain.BranchProtection.CheckMerge(e.ctx, e.repo.ID, pr, verified.String(), service.MergeBy{UserID: e.alice, Strategy: "ff"}); err != nil {
		t.Errorf("fast-forward without an instance key = %v, want nil", err)
	}

	unsigned := e.commit(e.plain, "feature", "c.txt", "c")
	err := e.checkMerge(pr, unsigned, e.alice, "ff")
	if !errors.Is(err, service.ErrUnsignedCommit) || !strings.Contains(err.Error(), unsigned.String()) {
		t.Errorf("unsigned commit = %v, want ErrUnsignedCommit naming %s", err, unsigned)
	}
	blocks, err := e.signing.BranchProtection.MergeBlocks(e.ctx, e.repo.ID, pr, unsigned.String(), "ff", e.alice)
	if err != nil || len(blocks) != 1 || blocks[0].Kind != service.MergeBlockSigned || !strings.Contains(blocks[0].Label, unsigned.String()[:7]) {
		t.Errorf("MergeBlocks = %+v, %v; want one signed_commits block naming the commit", blocks, err)
	}
}

func TestResolvedThreads_BlockMergeUntilResolved(t *testing.T) {
	e := newRulesEnv(t)
	e.commit(e.signing, "main", "a.txt", "a")
	e.rule(&model.BranchProtection{Pattern: "main", RequireResolvedThreads: true})
	e.rule(&model.BranchProtection{Pattern: "other"})
	e.branch("feature", "main")
	head := e.commit(e.signing, "feature", "b.txt", "b")
	pr := e.pull(head)

	if err := e.checkMerge(pr, head, e.alice, "ff"); err != nil {
		t.Fatalf("no threads = %v, want nil", err)
	}
	testutil.Exec(t, e.db, `INSERT INTO comments (repo_id, pull_id, author_id, author_name, body) VALUES ($1, $2, $3, 'alice', 'an open question')`, e.repo.ID, pr.ID, e.alice)
	if err := e.checkMerge(pr, head, e.alice, "ff"); err != nil {
		t.Fatalf("unresolved general comment = %v, want nil", err)
	}
	testutil.InsertLineComment(t, e.db, pr.ID, e.repo.ID, e.alice, "alice", "b.txt", "right", 1, "why?", "")
	err := e.checkMerge(pr, head, e.carol, "ff")
	if !errors.Is(err, service.ErrUnresolvedThreads) {
		t.Fatalf("open thread = %v, want ErrUnresolvedThreads", err)
	}
	blocks, _ := e.signing.BranchProtection.MergeBlocks(e.ctx, e.repo.ID, pr, head.String(), "ff", e.alice)
	if len(blocks) != 1 || blocks[0].Kind != service.MergeBlockThreads || blocks[0].Label != "1 unresolved conversation" {
		t.Errorf("MergeBlocks = %+v", blocks)
	}

	testutil.Exec(t, e.db, `UPDATE pull_review_threads SET resolved_at = NOW(), resolved_by_id = $2, resolved_by_name = 'alice' WHERE pull_id = $1`, pr.ID, e.alice)
	if err := e.checkMerge(pr, head, e.carol, "ff"); err != nil {
		t.Errorf("resolved thread = %v, want nil", err)
	}
}

func TestCodeOwnerReview_UsersTeamsAndStaleApprovals(t *testing.T) {
	e := newRulesEnv(t)
	owners := "docs/ @" + e.userName(e.alice) + "\nsrc/ @" + e.org + "/core\n"
	e.commit(e.signing, "main", "CODEOWNERS", owners)
	e.rule(&model.BranchProtection{Pattern: "main", RequireCodeOwnerReview: true, IgnoreStaleApprovals: true})
	e.branch("feature", "main")
	e.commit(e.signing, "feature", "docs/a.md", "a")
	head := e.commit(e.signing, "feature", "src/b.go", "b")
	pr := e.pull(head)

	if err := e.checkMerge(pr, head, e.writer, "ff"); !errors.Is(err, service.ErrCodeOwnerReview) {
		t.Fatalf("no approvals = %v, want ErrCodeOwnerReview", err)
	}
	e.approve(e.alice)
	err := e.checkMerge(pr, head, e.writer, "ff")
	if !errors.Is(err, service.ErrCodeOwnerReview) || !strings.Contains(err.Error(), "@"+e.org+"/core") || strings.Contains(err.Error(), e.userName(e.alice)) {
		t.Fatalf("docs owner approved = %v, want only the team still missing", err)
	}
	e.approve(e.carol)
	if err := e.checkMerge(pr, head, e.writer, "ff"); err != nil {
		t.Fatalf("both owners approved = %v, want nil", err)
	}

	pushed := e.commit(e.signing, "feature", "src/c.go", "c")
	testutil.Exec(t, e.db, `UPDATE pull_requests SET head_sha = $2 WHERE id = $1`, pr.ID, pushed.String())
	if err := e.checkMerge(pr, pushed, e.writer, "ff"); !errors.Is(err, service.ErrCodeOwnerReview) {
		t.Errorf("approvals predate the push = %v, want ErrCodeOwnerReview", err)
	}
}

func (e *rulesEnv) object(o object.Object) plumbing.Hash {
	e.t.Helper()
	st := e.gitRepo().Storer
	enc := st.NewEncodedObject()
	if err := o.Encode(enc); err != nil {
		e.t.Fatal(err)
	}
	h, err := st.SetEncodedObject(enc)
	if err != nil {
		e.t.Fatal(err)
	}
	return h
}

// treeOnFeature moves feature to a commit on main whose files are entries.
func (e *rulesEnv) treeOnFeature(main plumbing.Hash, entries ...object.TreeEntry) plumbing.Hash {
	e.t.Helper()
	sig := object.Signature{Name: "T", Email: "t@test.invalid", When: time.Now()}
	h := e.object(&object.Commit{Author: sig, Committer: sig, Message: "c", TreeHash: e.object(&object.Tree{Entries: entries}), ParentHashes: []plumbing.Hash{main}})
	if err := e.gitRepo().Storer.SetReference(plumbing.NewHashReference("refs/heads/feature", h)); err != nil {
		e.t.Fatal(err)
	}
	return h
}

func (e *rulesEnv) entriesOf(commit plumbing.Hash) []object.TreeEntry {
	e.t.Helper()
	c, err := e.gitRepo().CommitObject(commit)
	if err != nil {
		e.t.Fatal(err)
	}
	tree, err := c.Tree()
	if err != nil {
		e.t.Fatal(err)
	}
	return tree.Entries
}

func TestCodeOwnerReview_ARenameNeedsTheOwnersOfBothPaths(t *testing.T) {
	for name, content := range map[string]string{"small": "one\ntwo\n", "too large to show": strings.Repeat("\n", 100_001)} {
		t.Run(name, func(t *testing.T) {
			e := newRulesEnv(t)
			e.commit(e.signing, "main", "CODEOWNERS", "old.txt @"+e.userName(e.alice)+"\nnew.txt @"+e.userName(e.carol)+"\n")
			main := e.commit(e.signing, "main", "old.txt", content)
			e.rule(&model.BranchProtection{Pattern: "main", RequireCodeOwnerReview: true})
			entries := e.entriesOf(main)
			for i := range entries {
				if entries[i].Name == "old.txt" {
					entries[i].Name = "new.txt"
				}
			}
			head := e.treeOnFeature(main, entries...)
			pr := e.pull(head)
			view := service.FullViewOf(e.org, "app")
			files, err := e.signing.Code.PullFiles(e.ctx, view, "main", "feature")
			if err != nil || len(files) != 1 || files[0].OldPath != "old.txt" || files[0].NewPath != "new.txt" {
				t.Fatalf("files = %+v, %v, want one rename", files, err)
			}
			for _, owner := range []int64{e.alice, e.carol} {
				if err := e.checkMerge(pr, head, e.writer, "ff"); !errors.Is(err, service.ErrCodeOwnerReview) || !strings.Contains(err.Error(), "@"+e.userName(owner)) {
					t.Errorf("before %s approved: %v, want ErrCodeOwnerReview naming them", e.userName(owner), err)
				}
				e.approve(owner)
			}
			if err := e.checkMerge(pr, head, e.writer, "ff"); err != nil {
				t.Errorf("both owners approved = %v, want nil", err)
			}
		})
	}
}

func TestCodeOwnerReview_TooManyChangedFilesBlockTheMerge(t *testing.T) {
	e := newRulesEnv(t)
	main := e.commit(e.signing, "main", "CODEOWNERS", "docs/ @"+e.userName(e.alice)+"\n")
	rule := e.rule(&model.BranchProtection{Pattern: "main", RequireCodeOwnerReview: true, AllowAdminBypass: true})
	folder := e.object(&object.Tree{Entries: []object.TreeEntry{{Name: "f", Mode: filemode.Regular, Hash: e.entriesOf(main)[0].Hash}}})
	for range 6 {
		tree := &object.Tree{}
		for i := range 10 {
			tree.Entries = append(tree.Entries, object.TreeEntry{Name: string(rune('a' + i)), Mode: filemode.Dir, Hash: folder})
		}
		folder = e.object(tree)
	}
	head := e.treeOnFeature(main, object.TreeEntry{Name: "docs", Mode: filemode.Dir, Hash: folder})
	pr := e.pull(head)
	e.approve(e.alice)

	if err := e.checkMerge(pr, head, e.writer, "ff"); !errors.Is(err, service.ErrCodeOwnerReview) {
		t.Errorf("merge = %v, want ErrCodeOwnerReview", err)
	}
	blocks, err := e.signing.BranchProtection.MergeBlocks(e.ctx, e.repo.ID, pr, head.String(), "ff", e.writer)
	if err != nil || len(blocks) != 1 || blocks[0].Kind != service.MergeBlockCodeOwners || blocks[0].Label != "Too many changed files to find their code owners" {
		t.Errorf("blocks = %+v, %v", blocks, err)
	}
	if err := e.checkMerge(pr, head, e.admin, "ff"); err != nil {
		t.Errorf("admin with bypass on = %v, want nil", err)
	}
	rule.AllowAdminBypass = false
	if err := e.signing.BranchProtection.Update(e.ctx, e.repo.ID, rule); err != nil {
		t.Fatal(err)
	}
	if err := e.checkMerge(pr, head, e.admin, "ff"); !errors.Is(err, service.ErrCodeOwnerReview) {
		t.Errorf("admin with bypass off = %v, want ErrCodeOwnerReview", err)
	}
}

func TestCodeOwnerReview_ASubmoduleNeedsItsOwner(t *testing.T) {
	e := newRulesEnv(t)
	first := e.commit(e.signing, "main", "CODEOWNERS", "lib @"+e.userName(e.alice)+"\n")
	withLib := func(sha string) []object.TreeEntry {
		return append(e.entriesOf(first), object.TreeEntry{Name: "lib", Mode: filemode.Submodule, Hash: plumbing.NewHash(sha)})
	}
	main := e.treeOnFeature(first, withLib(strings.Repeat("1", 40))...)
	if err := e.gitRepo().Storer.SetReference(plumbing.NewHashReference("refs/heads/main", main)); err != nil {
		t.Fatal(err)
	}
	e.rule(&model.BranchProtection{Pattern: "main", RequireCodeOwnerReview: true})
	head := e.treeOnFeature(main, withLib(strings.Repeat("2", 40))...)
	pr := e.pull(head)
	if err := e.checkMerge(pr, head, e.writer, "ff"); !errors.Is(err, service.ErrCodeOwnerReview) {
		t.Errorf("no approvals = %v, want ErrCodeOwnerReview", err)
	}
	e.approve(e.alice)
	if err := e.checkMerge(pr, head, e.writer, "ff"); err != nil {
		t.Errorf("owner approved = %v, want nil", err)
	}
}

func TestCodeOwnerReview_FollowsAFormerUsernameWhileItRedirects(t *testing.T) {
	e := newRulesEnv(t)
	oldName, newName := e.userName(e.alice), "renamed_"+testutil.UniqueSuffix(t)
	e.commit(e.signing, "main", "CODEOWNERS", "docs/ @"+oldName+"\n")
	e.rule(&model.BranchProtection{Pattern: "main", RequireCodeOwnerReview: true})
	e.branch("feature", "main")
	head := e.commit(e.signing, "feature", "docs/a.md", "a")
	pr := e.pull(head)
	users := service.NewUserService(store.NewUserStore(e.db), config.AuthConfig{}).WithAccounts(config.AccountsConfig{UsernameHold: time.Hour}, t.TempDir())
	if _, err := users.Rename(t.Context(), e.alice, newName, service.RenameOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.Exec(t, e.db, `DELETE FROM user_aliases WHERE name = $1`, oldName) })

	if err := e.checkMerge(pr, head, e.writer, "ff"); !errors.Is(err, service.ErrCodeOwnerReview) {
		t.Fatalf("no approvals = %v, want ErrCodeOwnerReview", err)
	}
	e.approve(e.alice)
	if err := e.checkMerge(pr, head, e.writer, "ff"); err != nil {
		t.Errorf("approved by the renamed owner = %v, want nil", err)
	}
}

func TestCodeOwnerReview_UnownedFilesAndNoCodeownersFile(t *testing.T) {
	e := newRulesEnv(t)
	e.commit(e.signing, "main", "a.txt", "a")
	e.rule(&model.BranchProtection{Pattern: "main", RequireCodeOwnerReview: true})
	e.branch("feature", "main")
	head := e.commit(e.signing, "feature", "b.txt", "b")
	pr := e.pull(head)
	if err := e.checkMerge(pr, head, e.writer, "ff"); err != nil {
		t.Errorf("no CODEOWNERS = %v, want nil", err)
	}
}

func TestResolveAllowances(t *testing.T) {
	e := newRulesEnv(t)
	svc := e.signing.BranchProtection
	got, err := svc.ResolveAllowances(e.ctx, e.repo, []string{" @" + e.userName(e.alice), e.org + "/core", e.userName(e.alice)})
	if err != nil || len(got) != 2 || got[0].UserID == nil || got[1].TeamID == nil || got[1].Name != e.org+"/core" {
		t.Fatalf("ResolveAllowances = %+v, %v; want the user and the team, deduplicated", got, err)
	}
	for _, bad := range []string{"nobody-here", e.org + "/missing", "other-org/core"} {
		if _, err := svc.ResolveAllowances(e.ctx, e.repo, []string{bad}); !errors.Is(err, service.ErrUnknownAllowee) {
			t.Errorf("ResolveAllowances(%q) = %v, want ErrUnknownAllowee", bad, err)
		}
	}
}

func TestAllowlistsRoundTripAndKeepOnNilUpdate(t *testing.T) {
	e := newRulesEnv(t)
	svc := e.signing.BranchProtection
	bp := e.rule(&model.BranchProtection{Pattern: "main", PushAllowances: []model.BranchAllowance{{UserID: &e.alice}, {TeamID: &e.coreTeamID}}})

	rules, err := svc.List(e.ctx, e.repo.ID)
	if err != nil || len(rules) != 1 || len(rules[0].PushAllowances) != 2 || len(rules[0].MergeAllowances) != 0 {
		t.Fatalf("List = %+v, %v", rules, err)
	}
	if a := rules[0].PushAllowances; a[0].Name != e.userName(e.alice) || a[1].Name != e.org+"/core" || !a[1].Team {
		t.Errorf("names = %+v", a)
	}
	if err := svc.Update(e.ctx, e.repo.ID, &model.BranchProtection{ID: bp.ID, RequireSignedCommits: true}); err != nil {
		t.Fatal(err)
	}
	rules, _ = svc.List(e.ctx, e.repo.ID)
	if len(rules[0].PushAllowances) != 2 || !rules[0].RequireSignedCommits {
		t.Errorf("a nil list changed the stored one: %+v", rules[0])
	}
	if err := svc.Update(e.ctx, e.repo.ID, &model.BranchProtection{ID: bp.ID, PushAllowances: []model.BranchAllowance{}}); err != nil {
		t.Fatal(err)
	}
	rules, _ = svc.List(e.ctx, e.repo.ID)
	if len(rules[0].PushAllowances) != 0 {
		t.Errorf("an empty list didn't clear: %+v", rules[0].PushAllowances)
	}
}

func (e *rulesEnv) userName(id int64) string {
	e.t.Helper()
	var name string
	if err := e.db.QueryRow(`SELECT username FROM users WHERE id = $1`, id).Scan(&name); err != nil {
		e.t.Fatal(err)
	}
	return name
}

func TestAllowlist_DeletingTheOnlyListedUserClosesTheBranchInsteadOfOpeningIt(t *testing.T) {
	e := newRulesEnv(t)
	svc := e.signing.BranchProtection
	only := testutil.SeedUser(t, e.db, "only"+testutil.UniqueSuffix(t))
	e.rule(&model.BranchProtection{Pattern: "main", PushAllowances: []model.BranchAllowance{{UserID: &only}},
		MergeAllowances: []model.BranchAllowance{{UserID: &only}}})
	testutil.Exec(t, e.db, `DELETE FROM users WHERE id = $1`, only)

	if err := svc.CheckPush(e.ctx, e.repo.ID, e.alice, "main", false); !errors.Is(err, service.ErrPushNotAllowed) {
		t.Errorf("push after the only listed user was deleted = %v, want ErrPushNotAllowed", err)
	}
	if err := e.checkMerge(&model.PullRequest{ID: -1, BaseBranch: "main"}, plumbing.ZeroHash, e.alice, "ff"); !errors.Is(err, service.ErrMergeNotAllowed) {
		t.Errorf("merge after the only listed user was deleted = %v, want ErrMergeNotAllowed", err)
	}

	rules, _ := svc.List(e.ctx, e.repo.ID)
	rules[0].PushAllowances = []model.BranchAllowance{}
	if err := svc.Update(e.ctx, e.repo.ID, rules[0]); err != nil {
		t.Fatal(err)
	}
	if err := svc.CheckPush(e.ctx, e.repo.ID, e.alice, "main", false); err != nil {
		t.Errorf("push after clearing the list = %v, want nil", err)
	}
}

func TestMergeBlocks_ViewerOffTheMergeListGetsABlock(t *testing.T) {
	e := newRulesEnv(t)
	e.commit(e.signing, "main", "a.txt", "a")
	e.rule(&model.BranchProtection{Pattern: "main", MergeAllowances: []model.BranchAllowance{{UserID: &e.alice}}})
	e.branch("feature", "main")
	head := e.commit(e.signing, "feature", "b.txt", "b")
	pr := e.pull(head)
	svc := e.signing.BranchProtection

	blocks, err := svc.MergeBlocks(e.ctx, e.repo.ID, pr, head.String(), "ff", e.carol)
	if err != nil || len(blocks) != 1 || blocks[0].Kind != service.MergeBlockNotListed || blocks[0].Label != "You're not on this branch's merge list" {
		t.Errorf("unlisted viewer: %+v, %v", blocks, err)
	}
	if blocks, err = svc.MergeBlocks(e.ctx, e.repo.ID, pr, head.String(), "ff", e.alice); err != nil || len(blocks) != 0 {
		t.Errorf("listed viewer: %+v, %v", blocks, err)
	}
}

func TestMergeBlocks_ViewingAsAdminModeSuperadminRecordsNoOverride(t *testing.T) {
	e := newRulesEnv(t)
	e.commit(e.signing, "main", "a.txt", "a")
	e.rule(&model.BranchProtection{Pattern: "main", AllowAdminBypass: true, MergeAllowances: []model.BranchAllowance{{UserID: &e.alice}}})
	e.branch("feature", "main")
	head := e.commit(e.signing, "feature", "b.txt", "b")
	pr := e.pull(head)
	svc := e.signing.BranchProtection
	ctx, st := adminmode.With(e.ctx, e.carol, time.Now().Add(time.Hour))

	blocks, err := svc.MergeBlocks(ctx, e.repo.ID, pr, head.String(), "ff", e.carol)
	if err != nil || len(blocks) != 0 {
		t.Errorf("admin-mode viewer: %+v, %v; want no block since the bypass would let them merge", blocks, err)
	}
	if st.Used() {
		t.Error("viewing the merge box recorded an admin-mode override")
	}
	if err := svc.CheckMerge(ctx, e.repo.ID, pr, head.String(), service.MergeBy{UserID: e.carol, Strategy: "ff"}); err != nil {
		t.Fatalf("merge in admin mode = %v, want the bypass", err)
	}
	if !st.Used() {
		t.Error("merging through the bypass did not record the override")
	}
}

func TestSignedCommits_RewriteChecksTheCommitsItBringsIn(t *testing.T) {
	e := newRulesEnv(t)
	main := e.commit(e.signing, "main", "a.txt", "a")
	e.branch("parent", "main")
	e.branch("child", "main")
	head := e.commit(e.signing, "child", "b.txt", "b")
	signed := e.commit(e.signing, "parent", "c.txt", "c")
	unsigned := e.commit(e.plain, "parent", "d.txt", "d")
	e.rule(&model.BranchProtection{Pattern: "child", RequireSignedCommits: true})
	refusal := func(tip plumbing.Hash) string {
		t.Helper()
		reason, err := e.signing.BranchProtection.RewriteRefusal(e.ctx, e.repo, e.alice, "child", main.String(), head.String(), tip.String())
		if err != nil {
			t.Fatal(err)
		}
		return reason
	}

	if got := refusal(signed); got != "" {
		t.Errorf("onto a verified tip = %q, want no refusal", got)
	}
	if got := refusal(unsigned); !strings.Contains(got, unsigned.String()) {
		t.Errorf("onto an unverified tip = %q, want a refusal naming %s", got, unsigned)
	}
}

func TestSignedCommits_CreateChecksTheCommitTheBranchStartsAt(t *testing.T) {
	e := newRulesEnv(t)
	e.commit(e.signing, "main", "a.txt", "a")
	e.rule(&model.BranchProtection{Pattern: "release*", RequireSignedCommits: true})
	e.branch("feature", "main")
	e.commit(e.signing, "feature", "b.txt", "b")
	e.commit(e.plain, "feature", "c.txt", "c")
	e.branch("signed", "main")
	svc := e.signing.BranchProtection

	if _, err := svc.CheckCreate(e.ctx, service.FullView(e.repo), e.repo, e.alice, "release-1", "feature"); !errors.Is(err, service.ErrUnsignedCommit) {
		t.Errorf("create from an unsigned commit = %v, want ErrUnsignedCommit", err)
	}
	at, err := svc.CheckCreate(e.ctx, service.FullView(e.repo), e.repo, e.alice, "release-1", "main")
	if err != nil {
		t.Errorf("create from main = %v, want nil", err)
	}
	if want := e.signing.Code.RefHash(context.Background(), service.FullViewOf(e.repo.OwnerName, e.repo.Name), plumbing.NewBranchReferenceName("main")); at.String() != want {
		t.Errorf("judged commit = %s, want main's head %s", at, want)
	}
	if _, err := svc.CheckCreate(e.ctx, service.FullView(e.repo), e.repo, e.alice, "topic", "feature"); err != nil {
		t.Errorf("unprotected name = %v, want nil", err)
	}
	e.rule(&model.BranchProtection{Pattern: "locked", PushAllowances: []model.BranchAllowance{{UserID: &e.carol}}})
	if _, err := svc.CheckCreate(e.ctx, service.FullView(e.repo), e.repo, e.alice, "locked", "main"); !errors.Is(err, service.ErrPushNotAllowed) {
		t.Errorf("create by an unlisted user = %v, want ErrPushNotAllowed", err)
	}
}

func TestMergeRules_ReadThePinnedHeadNotTheLiveRef(t *testing.T) {
	e := newRulesEnv(t)
	e.commit(e.signing, "main", "CODEOWNERS", "secret/ @"+e.userName(e.alice)+"\n")
	e.rule(&model.BranchProtection{Pattern: "main", RequireSignedCommits: true, RequireCodeOwnerReview: true})
	e.branch("feature", "main")
	checked := e.commit(e.signing, "feature", "b.txt", "b")
	pr := e.pull(checked)

	if err := e.checkMerge(pr, checked, e.writer, "ff"); err != nil {
		t.Fatalf("checked head = %v, want nil", err)
	}
	e.commit(e.plain, "feature", "secret/x.txt", "x")
	if err := e.checkMerge(pr, checked, e.writer, "ff"); err != nil {
		t.Errorf("pinned head after a later push = %v, want the verdict for the pinned commit (nil)", err)
	}
	moved := plumbing.NewHash(e.signing.Code.RefHash(context.Background(), service.FullViewOf(e.org, "app"), plumbing.NewBranchReferenceName("feature")))
	if err := e.checkMerge(pr, moved, e.writer, "ff"); !errors.Is(err, service.ErrUnsignedCommit) {
		t.Errorf("the new head = %v, want ErrUnsignedCommit", err)
	}

	for _, rule := range []string{"signed_commits", "code_owner_review"} {
		blocks, err := e.signing.BranchProtection.MergeBlocks(e.ctx, e.repo.ID, pr, "", "ff", e.writer)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, b := range blocks {
			found = found || string(b.Kind) == rule
		}
		if !found {
			t.Errorf("no head commit: %+v lacks a %s block", blocks, rule)
		}
	}
	if err := e.checkMerge(pr, plumbing.ZeroHash, e.writer, "ff"); err == nil {
		t.Error("an unresolved head passed the signed and code-owner rules")
	}
}
