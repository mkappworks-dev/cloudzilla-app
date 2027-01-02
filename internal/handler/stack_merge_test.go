package handler_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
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

// stackFixture is a repository whose main has main.txt and whose branches a, b and c are stacked, each adding its own
// file, with pull requests 1, 2 and 3.
type stackFixture struct {
	seededRepo
	db   *sql.DB
	root string
	api  http.Handler
	code *service.CodeService
	git  *gogit.Repository
	svc  *service.Services
}

func newStackFixture(t *testing.T) *stackFixture {
	t.Helper()
	return newStackFixtureOn(t, testutil.OpenTestDB(t))
}

func newStackFixtureOn(t *testing.T, db *sql.DB) *stackFixture {
	t.Helper()
	root := t.TempDir()
	f := &stackFixture{seededRepo: seedOwnedRepo(t, db, false), db: db, root: root, api: newAPIRouterAt(t, db, root)}
	var err error
	if f.git, err = gogit.PlainInit(filepath.Join(root, f.owner.name, f.name+".git"), true); err != nil {
		t.Fatal(err)
	}
	f.code = service.NewCodeService(config.GitConfig{ReposRoot: root})
	f.svc = service.New(store.New(db), &config.Config{
		Git: config.GitConfig{ReposRoot: root}, Webhook: config.WebhookConfig{AllowLocalNetworks: true},
	})
	f.commit(t, "main", "main.txt", "main\n")
	for i, b := range []string{"a", "b", "c"} {
		from := []string{"main", "a", "b"}[i]
		if err := f.code.CreateBranch(context.Background(), service.FullViewOf(f.owner.name, f.name), b, from); err != nil {
			t.Fatal(err)
		}
		f.commit(t, b, b+".txt", b+"\n")
		f.open(t, b, from)
	}
	return f
}

func (f *stackFixture) commit(t *testing.T, branch, path, content string) {
	t.Helper()
	author := service.GitAuthor{Name: "Ada", Email: "ada@example.com"}
	if _, err := f.code.CommitFile(context.Background(), service.FullViewOf(f.owner.name, f.name), branch, path, []byte(content), author, branch+" "+path); err != nil {
		t.Fatalf("commit %s on %s: %v", path, branch, err)
	}
}

func (f *stackFixture) open(t *testing.T, head, base string) {
	t.Helper()
	rr := requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls", f.owner.token,
		`{"title":"`+strings.ToUpper(head)+`","head_branch":"`+head+`","base_branch":"`+base+`"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("open %s: %d %s", head, rr.Code, rr.Body)
	}
}

func (f *stackFixture) patch(number int, body string) (int, string) {
	rr := requestAPIBody(f.api, http.MethodPatch, "/api/v1/repos"+f.path+"/pulls/"+strconv.Itoa(number), f.owner.token, body)
	return rr.Code, rr.Body.String()
}

func (f *stackFixture) merge(t *testing.T, number int, strategy string) []int {
	t.Helper()
	code, body := f.patch(number, `{"state":"merged","merge_strategy":"`+strategy+`"}`)
	if code != http.StatusOK {
		t.Fatalf("merge #%d: %d %s", number, code, body)
	}
	var res struct {
		Merged []int `json:"merged_pulls"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatal(err)
	}
	return res.Merged
}

func (f *stackFixture) pull(t *testing.T, number int) *model.PullRequest {
	t.Helper()
	pr, err := f.svc.Pull.Get(context.Background(), f.owner.name, f.name, number, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pr
}

func (f *stackFixture) restack(number int) (int, string) {
	rr := requestAPI(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls/"+strconv.Itoa(number)+"/restack", f.owner.token)
	return rr.Code, rr.Body.String()
}

// log is the subjects of the commits head has over base, newest first.
func (f *stackFixture) log(t *testing.T, base, head string) []string {
	t.Helper()
	commits, err := f.code.PullCommitsUnverified(context.Background(), service.FullViewOf(f.owner.name, f.name), base, head)
	if err != nil {
		t.Fatalf("log %s..%s: %v", base, head, err)
	}
	var out []string
	for _, c := range commits {
		out = append(out, strings.SplitN(c.Message, "\n", 2)[0])
	}
	return out
}

func (f *stackFixture) files(t *testing.T, base, head string) []string {
	t.Helper()
	d, err := f.code.GetPullDiff(context.Background(), service.FullViewOf(f.owner.name, f.name), base, head)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, file := range d.Files {
		out = append(out, file.NewPath)
	}
	slices.Sort(out)
	return out
}

func (f *stackFixture) events(t *testing.T, number int) []string {
	t.Helper()
	evs, err := f.svc.PullEvent.ListByPull(context.Background(), f.pull(t, number).ID)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range evs {
		out = append(out, e.Type)
	}
	return out
}

func (f *stackFixture) protect(t *testing.T, pattern, set string) {
	t.Helper()
	testutil.Exec(t, f.db, `INSERT INTO branch_protections (repo_id, pattern) VALUES ($1, $2)`, f.id, pattern)
	testutil.Exec(t, f.db, `UPDATE branch_protections SET `+set+` WHERE repo_id = $1 AND pattern = $2`, f.id, pattern)
}

func assertStrings(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

func TestMergeStack_FromTheTopMergesEveryMember(t *testing.T) {
	for strategy, wantLog := range map[string][]string{
		"squash": {"C (#3)", "B (#2)", "A (#1)"},
		"rebase": {"c c.txt", "b b.txt", "a a.txt"},
		"merge":  {"Merge branch 'c' into 'main'", "Merge branch 'b' into 'main'", "Merge branch 'a' into 'main'", "c c.txt", "b b.txt", "a a.txt"},
		"ff":     {"c c.txt", "b b.txt", "a a.txt"},
	} {
		t.Run(strategy, func(t *testing.T) {
			f := newStackFixture(t)
			if strategy != "ff" {
				f.commit(t, "main", "later.txt", "later\n")
			}
			old := branchHash(t, f.git, "main").String()

			if got := f.merge(t, 3, strategy); !slices.Equal(got, []int{1, 2, 3}) {
				t.Errorf("merged_pulls = %v, want 1, 2, 3", got)
			}

			got := f.log(t, old, "main")
			slices.Sort(got)
			slices.Sort(wantLog)
			assertStrings(t, "commits on main", got, wantLog...)
			assertStrings(t, "files on main", f.files(t, old, "main"), "a.txt", "b.txt", "c.txt")
			for i, own := range []string{"a", "b", "c"} {
				pr := f.pull(t, i+1)
				if pr.State != model.PRStateMerged || pr.BaseBranch != "main" || pr.StackID != nil {
					t.Errorf("#%d: state %s, base %s, stack %v; want merged into main and unstacked", i+1, pr.State, pr.BaseBranch, pr.StackID)
				}
				assertStrings(t, own+"'s commits", f.log(t, pr.MergedBaseSHA, pr.MergedHeadSHA), own+" "+own+".txt")
				assertStrings(t, own+"'s files", f.files(t, pr.MergedBaseSHA, pr.MergedHeadSHA), own+".txt")
			}
		})
	}
}

func TestMergeStack_FromTheMiddleRestacksWhatIsAbove(t *testing.T) {
	for _, strategy := range []string{"squash", "rebase", "merge", "ff"} {
		t.Run(strategy, func(t *testing.T) {
			f := newStackFixture(t)
			if strategy != "ff" {
				f.commit(t, "main", "later.txt", "later\n")
			}
			if got := f.merge(t, 2, strategy); !slices.Equal(got, []int{1, 2}) {
				t.Errorf("merged_pulls = %v, want 1, 2", got)
			}
			c := f.pull(t, 3)
			if c.State != model.PRStateOpen || c.BaseBranch != "main" || c.NeedsRestack || c.StackID != nil {
				t.Errorf("c: state %s, base %s, needs restack %v, stack %v", c.State, c.BaseBranch, c.NeedsRestack, c.StackID)
			}
			assertStrings(t, "c's commits", f.log(t, "main", "c"), "c c.txt")
			assertStrings(t, "c's files", f.files(t, "main", "c"), "c.txt")
			want := []string{"stacked", "base_changed", "unstacked", "restacked"}
			if strategy == "ff" {
				want = want[:3] // c already sits on the new main
			}
			assertStrings(t, "c's events", f.events(t, 3), want...)
		})
	}
}

func TestMergeStack_RefusesAndMovesNothing(t *testing.T) {
	refused := func(t *testing.T, f *stackFixture, strategy, want string) {
		t.Helper()
		before := branchHash(t, f.git, "main")
		code, body := f.patch(3, `{"state":"merged","merge_strategy":"`+strategy+`"}`)
		if code != http.StatusUnprocessableEntity || !strings.Contains(body, want) {
			t.Errorf("got %d %s, want 422 with %q", code, body, want)
		}
		if after := branchHash(t, f.git, "main"); after != before {
			t.Errorf("main moved from %s to %s", before, after)
		}
		for n := 1; n <= 3; n++ {
			if pr := f.pull(t, n); pr.State != model.PRStateOpen {
				t.Errorf("#%d is %s, want open", n, pr.State)
			}
		}
	}
	t.Run("draft below", func(t *testing.T) {
		f := newStackFixture(t)
		testutil.Exec(t, f.db, `UPDATE pull_requests SET is_draft = TRUE WHERE repo_id = $1 AND number = 1`, f.id)
		refused(t, f, "squash", "#1, below this one, can't merge: cannot merge a draft")
	})
	t.Run("required check on the base the stack lands on", func(t *testing.T) {
		f := newStackFixture(t)
		f.protect(t, "main", `require_status_checks = '{ci}'`)
		for _, b := range []string{"b", "c"} {
			f.status(t, b)
		}
		refused(t, f, "squash", "#1, below this one, can't merge: merge blocked")
	})
	t.Run("strategy", func(t *testing.T) {
		f := newStackFixture(t)
		testutil.Exec(t, f.db, `UPDATE repositories SET allow_squash_merge = FALSE WHERE id = $1`, f.id)
		refused(t, f, "squash", "does not allow squash")
	})
	t.Run("conflict with the base", func(t *testing.T) {
		f := newStackFixture(t)
		f.commit(t, "main", "b.txt", "other\n")
		refused(t, f, "squash", "#2, below this one, can't merge: cannot merge: conflicting")
	})
}

// b still holds the commit a dropped. It is no member's own, so nothing would check it on its way into main.
func TestMergeStack_RefusesCommitsTheParentDropped(t *testing.T) {
	for _, strategy := range []string{"ff", "merge", "rebase", "squash"} {
		f := newStackFixture(t)
		before := branchHash(t, f.git, "main")
		if err := f.git.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName("a"), before)); err != nil {
			t.Fatal(err)
		}
		code, body := f.patch(2, `{"state":"merged","merge_strategy":"`+strategy+`"}`)
		if code != http.StatusUnprocessableEntity || !strings.Contains(body, "restack it first") {
			t.Errorf("%s: got %d %s, want 422 asking for a restack", strategy, code, body)
		}
		if branchHash(t, f.git, "main") != before {
			t.Errorf("%s: main moved", strategy)
		}
	}
}

func (f *stackFixture) status(t *testing.T, branch string) {
	t.Helper()
	rr := requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/statuses/"+branchHash(t, f.git, branch).String(),
		f.owner.token, `{"state":"success","context":"ci"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("status on %s: %d %s", branch, rr.Code, rr.Body)
	}
}

// A Child branched before its Parent's last commit doesn't hold it, so merging both must not undo it.
func TestMergeStack_KeepsParentCommitsAStaleChildLacks(t *testing.T) {
	f := newStackFixture(t)
	f.commit(t, "a", "a.txt", "newer\n")
	f.merge(t, 2, "squash")
	got, err := f.code.GetBlob(context.Background(), service.FullViewOf(f.owner.name, f.name), "main", "a.txt")
	if err != nil || !strings.Contains(fmt.Sprint(*got), "newer") {
		t.Errorf("a.txt on main = %+v, %v; want the Parent's newer content", got, err)
	}
}

func TestMergeStack_ClosesIssuesOfEveryMember(t *testing.T) {
	f := newStackFixture(t)
	issue := requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/issues", f.owner.token, `{"title":"bug","body":""}`)
	if issue.Code != http.StatusCreated {
		t.Fatalf("issue: %d %s", issue.Code, issue.Body)
	}
	if _, err := f.code.CommitFile(context.Background(), service.FullViewOf(f.owner.name, f.name), "b", "b2.txt", []byte("x\n"),
		service.GitAuthor{Name: "Ada", Email: "ada@example.com"}, "Closes #1"); err != nil {
		t.Fatal(err)
	}
	f.merge(t, 2, "squash")
	var state string
	if err := f.db.QueryRow(`SELECT state FROM issues WHERE repo_id = $1`, f.id).Scan(&state); err != nil || state != "closed" {
		t.Errorf("issue state = %q, %v; want closed", state, err)
	}
}

func TestMergeStack_DeletesBranchesOnlyOnceNothingIsBasedOnThem(t *testing.T) {
	f := newStackFixture(t)
	testutil.Exec(t, f.db, `UPDATE repositories SET delete_branch_on_merge = TRUE WHERE id = $1`, f.id)

	rr := requestAPI(f.api, http.MethodDelete, "/api/v1/repos"+f.path+"/branches?name=b", f.owner.token)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("deleting b, which c is based on: %d %s, want 422", rr.Code, rr.Body)
	}

	f.merge(t, 2, "squash")
	for _, b := range []string{"a", "b"} {
		if _, err := f.git.Reference(plumbing.NewBranchReferenceName(b), true); err == nil {
			t.Errorf("branch %s still exists", b)
		}
	}
	if c := f.pull(t, 3); c.BaseBranch != "main" {
		t.Errorf("c's base = %s, want main", c.BaseBranch)
	}
}

func TestRestack_BringsAChildOntoItsParentAndCascades(t *testing.T) {
	f := newStackFixture(t)
	if code, body := f.restack(2); code != http.StatusConflict {
		t.Errorf("up to date: %d %s, want 409", code, body)
	}
	if code, body := f.restack(1); code != http.StatusConflict {
		t.Errorf("bottom: %d %s, want 409", code, body)
	}
	f.commit(t, "a", "a2.txt", "a2\n")
	if code, body := f.restack(2); code != http.StatusOK {
		t.Fatalf("restack: %d %s", code, body)
	}
	assertStrings(t, "b's commits", f.log(t, "a", "b"), "b b.txt")
	assertStrings(t, "c's commits", f.log(t, "b", "c"), "c c.txt")
	assertStrings(t, "c over main", f.files(t, "main", "c"), "a.txt", "a2.txt", "b.txt", "c.txt")
	for n := 2; n <= 3; n++ {
		base := []string{"", "a", "b"}[n-1]
		if pr := f.pull(t, n); pr.StackBaseSHA != branchHash(t, f.git, base).String() {
			t.Errorf("#%d: stack_base_sha = %s, want %s's head", n, pr.StackBaseSHA, base)
		}
	}
	if code, body := f.restack(2); code != http.StatusConflict {
		t.Errorf("again: %d %s, want 409", code, body)
	}
}

func TestRestack_AfterTheParentWasForcePushed(t *testing.T) {
	f := newStackFixture(t)
	// a is rewritten: its old commit, which b still holds, is not b's to replay.
	main := branchHash(t, f.git, "main")
	if err := f.git.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName("a"), main)); err != nil {
		t.Fatal(err)
	}
	f.commit(t, "a", "rewritten.txt", "a\n")
	if code, body := f.restack(2); code != http.StatusOK {
		t.Fatalf("restack: %d %s", code, body)
	}
	assertStrings(t, "b's commits", f.log(t, "a", "b"), "b b.txt")
	assertStrings(t, "b's files", f.files(t, "main", "b"), "b.txt", "rewritten.txt")
}

func TestRestack_RefusalsMarkNeedsRestackAndMoveNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		setup  func(t *testing.T, f *stackFixture)
		reason string
	}{
		"conflict": {func(t *testing.T, f *stackFixture) { f.commit(t, "a", "b.txt", "clash\n") }, "conflict in b.txt"},
		"merge commit": {func(t *testing.T, f *stackFixture) {
			f.commit(t, "main", "m.txt", "m\n")
			if _, err := f.code.UpdatePullBranch(context.Background(), service.FullViewOf(f.owner.name, f.name), "main", "b",
				branchHash(t, f.git, "b"), service.GitAuthor{Name: "Ada", Email: "ada@example.com"}, nil); err != nil {
				t.Fatal(err)
			}
			f.commit(t, "a", "a2.txt", "a2\n")
		}, "it contains a merge commit"},
		"protected": {func(t *testing.T, f *stackFixture) {
			f.protect(t, "b", "block_force_push = TRUE")
			f.commit(t, "a", "a2.txt", "a2\n")
		}, `the branch protection rule "b" blocks force pushes`},
	} {
		t.Run(name, func(t *testing.T) {
			f := newStackFixture(t)
			tc.setup(t, f)
			b, c := branchHash(t, f.git, "b"), branchHash(t, f.git, "c")
			if code, body := f.restack(2); code != http.StatusUnprocessableEntity {
				t.Fatalf("restack: %d %s, want 422", code, body)
			}
			pr := f.pull(t, 2)
			if !pr.NeedsRestack || pr.RestackReason != tc.reason {
				t.Errorf("needs restack = %v, reason = %q, want %q", pr.NeedsRestack, pr.RestackReason, tc.reason)
			}
			if branchHash(t, f.git, "b") != b || branchHash(t, f.git, "c") != c {
				t.Error("a branch moved")
			}
			if f.pull(t, 3).NeedsRestack {
				t.Error("c needs a restack, but it still sits on b")
			}
			if code, body := f.patch(3, `{"state":"merged","merge_strategy":"squash"}`); code != http.StatusUnprocessableEntity {
				t.Errorf("merging above it: %d %s, want 422", code, body)
			}
		})
	}
}

func TestRestack_ApprovalsFollowAnUnchangedDiff(t *testing.T) {
	f := newStackFixture(t)
	reviewer := seedSignedInUser(t, f.db)
	f.protect(t, "main", "require_review_count = 1, ignore_stale_approvals = TRUE")
	old := branchHash(t, f.git, "b").String()
	testutil.Exec(t, f.db, `INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, state, body, submitted_at, commit_sha)
		VALUES ($1, $2, $3, $4, 'approved', '', NOW(), $5)`, f.pull(t, 2).ID, f.id, reviewer.id, reviewer.name, old)
	f.commit(t, "a", "a2.txt", "a2\n")
	if code, body := f.restack(2); code != http.StatusOK {
		t.Fatalf("restack: %d %s", code, body)
	}
	var sha string
	if err := f.db.QueryRow(`SELECT commit_sha FROM pull_reviews WHERE pull_id = $1`, f.pull(t, 2).ID).Scan(&sha); err != nil {
		t.Fatal(err)
	}
	if sha != branchHash(t, f.git, "b").String() {
		t.Errorf("the approval names %s, want b's new head", sha)
	}
}

func TestCloseStackMember(t *testing.T) {
	t.Run("middle", func(t *testing.T) {
		f := newStackFixture(t)
		if code, body := f.patch(2, `{"state":"closed"}`); code != http.StatusOK {
			t.Fatalf("close: %d %s", code, body)
		}
		if c := f.pull(t, 3); c.BaseBranch != "a" || c.StackPosition != 2 {
			t.Errorf("c: base %s, position %d; want a, 2", c.BaseBranch, c.StackPosition)
		}
		assertStrings(t, "c's commits", f.log(t, "a", "c"), "c c.txt")
		assertStrings(t, "c's files", f.files(t, "a", "c"), "c.txt")
		assertStrings(t, "b's events", f.events(t, 2), "stacked", "closed", "unstacked")
		if code, body := f.patch(2, `{"state":"open"}`); code != http.StatusOK {
			t.Fatalf("reopen: %d %s", code, body)
		}
		if f.pull(t, 2).StackID != nil {
			t.Error("a reopened pull request rejoined the stack")
		}
	})
	t.Run("bottom", func(t *testing.T) {
		f := newStackFixture(t)
		if code, body := f.patch(1, `{"state":"closed"}`); code != http.StatusOK {
			t.Fatalf("close: %d %s", code, body)
		}
		b := f.pull(t, 2)
		if b.BaseBranch != "main" || b.StackPosition != 1 || b.StackBaseSHA != "" {
			t.Errorf("b: base %s, position %d, stack_base_sha %q; want main, 1, empty", b.BaseBranch, b.StackPosition, b.StackBaseSHA)
		}
		assertStrings(t, "b's files", f.files(t, "main", "b"), "b.txt")
		assertStrings(t, "c's files", f.files(t, "main", "c"), "b.txt", "c.txt")
	})
	t.Run("cascade stops at a conflict", func(t *testing.T) {
		f := newStackFixture(t)
		f.commit(t, "b", "a.txt", "b edits a's file\n")
		if code, body := f.restack(3); code != http.StatusOK {
			t.Fatalf("restack: %d %s", code, body)
		}
		c := branchHash(t, f.git, "c")
		if code, body := f.patch(1, `{"state":"closed"}`); code != http.StatusOK {
			t.Fatalf("close: %d %s", code, body)
		}
		if b := f.pull(t, 2); !b.NeedsRestack || b.RestackReason != "conflict in a.txt" || b.BaseBranch != "main" {
			t.Errorf("b: needs restack %v (%s), base %s", b.NeedsRestack, b.RestackReason, b.BaseBranch)
		}
		if branchHash(t, f.git, "c") != c {
			t.Error("c moved although b could not")
		}
	})
}

// Closing takes pulls:write or triage; rewriting the branch above it takes more.
func TestCloseStackMember_WithoutPushRightsRewritesNothing(t *testing.T) {
	f := newStackFixture(t)
	ctx := context.Background()
	c := branchHash(t, f.git, "c")
	repo, err := f.svc.Repo.Get(ctx, f.owner.name, f.name)
	if err != nil {
		t.Fatal(err)
	}
	closed, err := f.svc.Pull.SetState(ctx, f.owner.name, f.name, 2, model.PRStateClosed, f.owner.id)
	if err != nil {
		t.Fatal(err)
	}
	f.svc.StateEffects.PullStateChanged(ctx, repo, f.owner.id, f.owner.name, false, closed)
	if branchHash(t, f.git, "c") != c {
		t.Error("c was rewritten")
	}
	if pr := f.pull(t, 3); !pr.NeedsRestack || pr.BaseBranch != "a" {
		t.Errorf("c: needs restack %v, base %s; want true, a", pr.NeedsRestack, pr.BaseBranch)
	}
	if code, body := f.restack(3); code != http.StatusOK {
		t.Fatalf("restack by a writer: %d %s", code, body)
	}
	assertStrings(t, "c's files", f.files(t, "a", "c"), "c.txt")
}

func TestAutoMerge_OnTheTopFiresWhenTheBottomGoesGreen(t *testing.T) {
	f := newStackFixture(t)
	f.protect(t, "main", `require_status_checks = '{ci}'`)
	if code, body := f.patch(3, `{"auto_merge":"enable","auto_merge_strategy":"squash"}`); code != http.StatusOK {
		t.Fatalf("arm: %d %s", code, body)
	}
	testutil.Exec(t, f.db, `UPDATE pull_requests SET is_draft = TRUE WHERE repo_id = $1 AND number = 1`, f.id)
	for _, b := range []string{"c", "b", "a"} {
		f.status(t, b)
	}
	testutil.WaitForBackground(t)
	if pr := f.pull(t, 3); pr.State != model.PRStateOpen || !pr.AutoMergeEnabled {
		t.Fatalf("with a draft below: state %s, armed %v; want open and armed", pr.State, pr.AutoMergeEnabled)
	}
	testutil.Exec(t, f.db, `UPDATE pull_requests SET is_draft = FALSE WHERE repo_id = $1`, f.id)
	f.status(t, "a")
	eventually(t, "the stack to merge", func() bool { return f.pull(t, 3).State == model.PRStateMerged })
	if pr := f.pull(t, 1); pr.State != model.PRStateMerged {
		t.Errorf("#1 is %s, want merged", pr.State)
	}
}

func TestAutoMerge_OnTheTopTurnsOffForABottomWhoseHeadIsNoBranch(t *testing.T) {
	f := newStackFixture(t)
	f.protect(t, "main", `require_status_checks = '{ci}'`)
	if code, body := f.patch(3, `{"auto_merge":"enable","auto_merge_strategy":"squash"}`); code != http.StatusOK {
		t.Fatalf("arm: %d %s", code, body)
	}
	testutil.Exec(t, f.db, `UPDATE pull_requests SET head_branch = $2 WHERE repo_id = $1 AND number = 1`, f.id, branchHash(t, f.git, "a").String())
	for _, b := range []string{"a", "b", "c"} {
		f.status(t, b)
	}
	testutil.WaitForBackground(t)
	if pr := f.pull(t, 3); pr.State != model.PRStateOpen || pr.AutoMergeEnabled {
		t.Errorf("state %s, armed %v; want open and not armed", pr.State, pr.AutoMergeEnabled)
	}
	if merged := f.merge(t, 3, "squash"); len(merged) != 3 {
		t.Errorf("by hand it merged %v, want all three", merged)
	}
}

func TestUpdateBranch_IsRefusedAboveTheBottom(t *testing.T) {
	f := newStackFixture(t)
	f.commit(t, "a", "a2.txt", "a2\n")
	rr := requestAPI(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls/2/update-branch", f.owner.token)
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "restack it instead") {
		t.Errorf("got %d %s, want 422 pointing at restack", rr.Code, rr.Body)
	}
}

func TestStackOutOfDate(t *testing.T) {
	f := newStackFixture(t)
	ctx := context.Background()
	repo, err := f.svc.Repo.Get(ctx, f.owner.name, f.name)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want ...bool) {
		t.Helper()
		st, err := f.svc.Stack.ForPull(ctx, f.id, 1)
		if err != nil {
			t.Fatal(err)
		}
		for i := range st.Members {
			if got, err := f.svc.Stack.OutOfDate(ctx, repo, st, i); err != nil || got != want[i] {
				t.Errorf("member %d out of date = %v, %v; want %v", i+1, got, err, want[i])
			}
		}
	}
	check(false, false, false)
	f.commit(t, "main", "later.txt", "later\n")
	f.commit(t, "a", "a2.txt", "a2\n")
	check(false, true, false)
	if code, body := f.restack(2); code != http.StatusOK {
		t.Fatalf("restack: %d %s", code, body)
	}
	check(false, false, false)
}

// The author's own rebase is a push; the server must see that it settled the restack.
func TestStackHeadPushed_ClearsNeedsRestack(t *testing.T) {
	f := newStackFixture(t)
	f.commit(t, "a", "b.txt", "clash\n")
	if code, _ := f.restack(2); code != http.StatusUnprocessableEntity {
		t.Fatalf("restack: %d, want 422", code)
	}
	ref := plumbing.NewHashReference(plumbing.NewBranchReferenceName("b"), branchHash(t, f.git, "a"))
	if err := f.git.Storer.SetReference(ref); err != nil {
		t.Fatal(err)
	}
	f.commit(t, "b", "b3.txt", "resolved\n")
	repo, err := f.svc.Repo.Get(context.Background(), f.owner.name, f.name)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Stack.HeadPushed(context.Background(), repo, "b"); err != nil {
		t.Fatal(err)
	}
	if b := f.pull(t, 2); b.NeedsRestack || b.StackBaseSHA != branchHash(t, f.git, "a").String() {
		t.Errorf("needs restack %v, stack_base_sha %s; want settled on a's head", b.NeedsRestack, b.StackBaseSHA)
	}
}

func TestRestackBranch_LeavesABranchPushedMeanwhile(t *testing.T) {
	f := newStackFixture(t)
	read := branchHash(t, f.git, "b")
	recorded := branchHash(t, f.git, "a")
	f.commit(t, "a", "a2.txt", "a2\n")
	f.commit(t, "b", "pushed.txt", "x\n")
	pushed, parent := branchHash(t, f.git, "b"), branchHash(t, f.git, "a")
	_, err := f.code.RestackBranch(context.Background(), service.FullViewOf(f.owner.name, f.name), "b", recorded, parent, parent, read)
	if !errors.Is(err, service.ErrRefMoved) {
		t.Errorf("err = %v, want ErrRefMoved", err)
	}
	if got := branchHash(t, f.git, "b"); got != pushed {
		t.Errorf("b = %s, want the pushed %s", got, pushed)
	}
}

func TestStackEvents_DispatchWebhooks(t *testing.T) {
	f := newStackFixture(t)
	ctx := context.Background()
	c := newHookCatcher(t)
	if _, err := f.svc.Webhook.Create(ctx, f.id, c.srv.URL, "", "pull_request"); err != nil {
		t.Fatal(err)
	}
	if err := f.code.CreateBranch(ctx, service.FullViewOf(f.owner.name, f.name), "d", "c"); err != nil {
		t.Fatal(err)
	}
	f.commit(t, "d", "d.txt", "d\n")
	if _, err := f.svc.Pull.Create(ctx, f.owner.name, f.name, f.owner.id, "D", "", "d", "c", false, nil); err != nil {
		t.Fatal(err)
	}
	repo, err := f.svc.Repo.Get(ctx, f.owner.name, f.name)
	if err != nil {
		t.Fatal(err)
	}
	closed, err := f.svc.Pull.SetState(ctx, f.owner.name, f.name, 2, model.PRStateClosed, f.owner.id)
	if err != nil {
		t.Fatal(err)
	}
	f.svc.StateEffects.PullStateChanged(ctx, repo, f.owner.id, f.owner.name, true, closed)

	find := func(action string, number int) map[string]any {
		for _, p := range c.payloads("pull_request") {
			pull, _ := p["pull_request"].(map[string]any)
			if p["action"] == action && pull["number"] == float64(number) {
				return p
			}
		}
		return nil
	}
	eventually(t, "the stack deliveries", func() bool {
		return find("stacked", 4) != nil && find("base_changed", 3) != nil && find("restacked", 3) != nil && find("unstacked", 2) != nil
	})
	if p := find("stacked", 4); p["stacked_on"] != float64(3) {
		t.Errorf("stacked payload = %v, want stacked_on 3", p)
	}
	if p := find("base_changed", 3); p["before"] != "b" || p["after"] != "a" {
		t.Errorf("base_changed payload = %v, want before b, after a", p)
	}
	if p := find("restacked", 3); p["after"] != branchHash(t, f.git, "c").String() {
		t.Errorf("restacked payload = %v, want c's new head in after", p)
	}
}

func (f *stackFixture) unstack(t *testing.T) {
	t.Helper()
	testutil.Exec(t, f.db, `UPDATE pull_requests SET stack_id = NULL, stack_position = NULL, stack_base_sha = '' WHERE repo_id = $1`, f.id)
	testutil.Exec(t, f.db, `DELETE FROM pull_stacks WHERE repo_id = $1`, f.id)
}

func (f *stackFixture) submit(body string) (int, string) {
	rr := requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/stacks", f.owner.token, `{"pulls":`+body+`}`)
	return rr.Code, rr.Body.String()
}

func TestSubmitStack_TurnsOffAutoMergeArmedForAnotherBase(t *testing.T) {
	f := newStackFixture(t)
	f.unstack(t)
	for _, n := range []int{1, 2} {
		if code, body := f.patch(n, `{"auto_merge":"enable","auto_merge_strategy":"squash"}`); code != http.StatusOK {
			t.Fatalf("arm #%d: %d %s", n, code, body)
		}
	}
	if code, body := f.submit("[1,2]"); code != http.StatusCreated {
		t.Fatalf("submit: %d %s", code, body)
	}
	if pr := f.pull(t, 2); pr.AutoMergeEnabled || pr.AutoMergeBy != nil || pr.AutoMergeStrategy != "" {
		t.Errorf("#2 is still armed (%v, %v, %q), but it would now land on main", pr.AutoMergeEnabled, pr.AutoMergeBy, pr.AutoMergeStrategy)
	}
	if !f.pull(t, 1).AutoMergeEnabled {
		t.Error("the bottom was disarmed, but it lands where it did before")
	}
	if got := f.events(t, 2); !slices.Contains(got, model.PullEventAutoMergeDisabled) {
		t.Errorf("events of #2 = %q, want one that says auto-merge was turned off", got)
	}
	if got := f.events(t, 1); slices.Contains(got, model.PullEventAutoMergeDisabled) {
		t.Errorf("events of #1 = %q, want none about auto-merge", got)
	}
}

func TestStacking_KeepsNeedsRestack(t *testing.T) {
	for name, stack := range map[string]func(t *testing.T, f *stackFixture){
		"linked": func(t *testing.T, f *stackFixture) {
			if code, body := f.submit("[2,3]"); code != http.StatusCreated {
				t.Fatalf("submit: %d %s", code, body)
			}
		},
		"opened on": func(t *testing.T, f *stackFixture) {
			testutil.Exec(t, f.db, `UPDATE pull_requests SET state = 'closed' WHERE repo_id = $1 AND number = 3`, f.id)
			f.open(t, "d", "b")
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newStackFixture(t)
			if err := f.code.CreateBranch(context.Background(), service.FullViewOf(f.owner.name, f.name), "d", "b"); err != nil {
				t.Fatal(err)
			}
			f.commit(t, "d", "d.txt", "d\n")
			f.unstack(t)
			base := branchHash(t, f.git, "a").String()
			testutil.Exec(t, f.db, `UPDATE pull_requests SET base_branch = 'main', needs_restack = TRUE, restack_reason = 'conflict in b.txt',
				stack_base_sha = $2 WHERE repo_id = $1 AND number = 2`, f.id, base)

			stack(t, f)

			pr := f.pull(t, 2)
			if pr.StackID == nil {
				t.Fatal("#2 is in no stack")
			}
			if !pr.NeedsRestack || pr.RestackReason != "conflict in b.txt" || pr.StackBaseSHA != base {
				t.Errorf("needs restack %v, reason %q, stack_base_sha %q; want them unchanged", pr.NeedsRestack, pr.RestackReason, pr.StackBaseSHA)
			}
			if code, body := f.patch(2, `{"state":"merged","merge_strategy":"squash"}`); code != http.StatusUnprocessableEntity {
				t.Errorf("merge: %d %s, want 422", code, body)
			}
		})
	}
}

func TestRestack_NeverRewritesTheDefaultBranch(t *testing.T) {
	f := newStackFixture(t)
	testutil.Exec(t, f.db, `UPDATE repositories SET default_branch = 'b' WHERE id = $1`, f.id)
	f.commit(t, "a", "a2.txt", "a2\n")
	before := branchHash(t, f.git, "b")
	if code, body := f.restack(2); code != http.StatusUnprocessableEntity {
		t.Errorf("restack: %d %s, want 422", code, body)
	}
	if branchHash(t, f.git, "b") != before {
		t.Error("the default branch was rewritten")
	}
}
