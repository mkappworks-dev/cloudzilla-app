package handler_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/router"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

type answer map[string]any

func content(path, text string) answer {
	return answer{"path": path, "choice": "content", "content": text}
}
func choose(path, choice string) answer { return answer{"path": path, "choice": choice} }

type commitAnswer struct {
	SHA         string   `json:"sha"`
	Resolutions []answer `json:"resolutions"`
}

type restackRequest struct {
	Base    string         `json:"base_sha"`
	From    string         `json:"from_sha"`
	Head    string         `json:"head_sha"`
	Commits []commitAnswer `json:"commits"`
	Apply   bool           `json:"apply"`
}

func (f *stackFixture) resolvePath(t *testing.T) string {
	t.Helper()
	return "/api/v1/repos" + f.path + "/pulls/2/restack/resolve"
}

// flagged marks pull request 2 Needs restack and pins its branches.
func (f *stackFixture) flagged(t *testing.T) restackRequest {
	t.Helper()
	from := branchHash(t, f.git, "a").String()
	if pr := f.pull(t, 2); pr.StackBaseSHA != "" {
		from = pr.StackBaseSHA
	}
	if code, body := f.restack(2); code != http.StatusUnprocessableEntity {
		t.Fatalf("restack: %d %s, want 422", code, body)
	}
	return restackRequest{Base: branchHash(t, f.git, "a").String(), From: from, Head: branchHash(t, f.git, "b").String(), Commits: []commitAnswer{}}
}

func (f *stackFixture) resolve(t *testing.T, req restackRequest) (int, string) {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	rr := requestAPIBody(f.api, http.MethodPost, f.resolvePath(t), f.owner.token, string(body))
	return rr.Code, rr.Body.String()
}

func (f *stackFixture) try(t *testing.T, req restackRequest) view.ResolveStep {
	t.Helper()
	code, body := f.resolve(t, req)
	if code != http.StatusOK {
		t.Fatalf("try: %d %s", code, body)
	}
	var step view.ResolveStep
	if err := json.Unmarshal([]byte(body), &step); err != nil {
		t.Fatal(err)
	}
	return step
}

func (f *stackFixture) answer(req *restackRequest, step view.ResolveStep, res ...answer) {
	req.Commits = append(req.Commits, commitAnswer{SHA: step.Commits[step.Current].SHA, Resolutions: res})
}

func (f *stackFixture) apply(t *testing.T, req restackRequest) {
	t.Helper()
	req.Apply = true
	if code, body := f.resolve(t, req); code != http.StatusOK {
		t.Fatalf("apply: %d %s", code, body)
	}
}

func (f *stackFixture) read(t *testing.T, branch, path string) string {
	t.Helper()
	c, err := f.git.CommitObject(branchHash(t, f.git, branch))
	if err != nil {
		t.Fatal(err)
	}
	file, err := c.File(path)
	if err == object.ErrFileNotFound {
		return "(absent)"
	}
	if err != nil {
		t.Fatal(err)
	}
	s, err := file.Contents()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func states(step view.ResolveStep) []string {
	var out []string
	for _, c := range step.Commits {
		out = append(out, c.State)
	}
	return out
}

func TestResolveRestack_CommitByCommit(t *testing.T) {
	f := newStackFixture(t)
	f.commit(t, "b", "clean.txt", "x\n")
	f.commit(t, "b", "b.txt", "b two\n")
	f.commit(t, "a", "b.txt", "from a\n")
	req := f.flagged(t)
	b := branchHash(t, f.git, "b")

	html := f.page(t, "/pulls/2")
	wantOn(t, "the merge box", html, f.path+"/pulls/2/resolve-conflicts", "Or resolve it on your machine")
	wantOn(t, "the page", f.page(t, "/pulls/2/resolve-conflicts"), "Replaying the commits of", `"state":"current"`, "What restacking does", "/restack/resolve")

	step := f.try(t, req)
	assertStrings(t, "states", states(step), "current", "pending", "pending")
	f.answer(&req, step, content("b.txt", "both one\n"))
	step = f.try(t, req)
	assertStrings(t, "states after one answer", states(step), "resolved", "clean", "current")
	// The commit's base side holds the first answer, not just a's text.
	if got := step.Files[0].Chunks[0].Base; !slices.Equal(got, []string{"both one\n"}) {
		t.Errorf("base side = %q", got)
	}
	early := req
	early.Apply = true
	if code, body := f.resolve(t, early); code != http.StatusUnprocessableEntity {
		t.Errorf("applying with a commit unanswered: %d %s, want 422", code, body)
	}
	f.answer(&req, step, choose("b.txt", "head"))
	step = f.try(t, req)
	assertStrings(t, "states at the end", states(step), "resolved", "clean", "resolved")
	if step.Current != -1 {
		t.Errorf("current = %d, want -1", step.Current)
	}
	if branchHash(t, f.git, "b") != b {
		t.Fatal("a branch moved before the answers were applied")
	}
	if !f.pull(t, 2).NeedsRestack {
		t.Error("trying the answers cleared the mark")
	}

	f.apply(t, req)
	assertStrings(t, "b's commits", f.log(t, "a", "b"), "b b.txt", "b clean.txt", "b b.txt")
	if got := f.read(t, "b", "b.txt"); got != "b two\n" {
		t.Errorf("b.txt = %q", got)
	}
	pr := f.pull(t, 2)
	if pr.NeedsRestack || pr.StackBaseSHA != req.Base || pr.HeadSHA != branchHash(t, f.git, "b").String() {
		t.Errorf("needs restack %v, base %s, head %s", pr.NeedsRestack, pr.StackBaseSHA, pr.HeadSHA)
	}
	tip, err := f.git.CommitObject(branchHash(t, f.git, "b"))
	if err != nil {
		t.Fatal(err)
	}
	if tip.Author.Name != "Ada" || !strings.Contains(tip.Message, "\n\nCo-authored-by: ") {
		t.Errorf("author %s, message %q; want Ada and the resolver credited", tip.Author.Name, tip.Message)
	}
	middle, err := tip.Parent(0)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(middle.Message, "Co-authored-by") {
		t.Error("a commit nobody answered for credits the resolver")
	}
	assertStrings(t, "c's commits", f.log(t, "b", "c"), "c c.txt")
	wantOn(t, "the timeline", f.page(t, "/pulls/2"), "resolved conflicts in 2 commits and restacked 3 commits onto")
}

func TestResolveRestack_TryingWritesNothing(t *testing.T) {
	f := newStackFixture(t)
	f.commit(t, "a", "b.txt", "from a\n")
	req := f.flagged(t)
	objects := countObjects(t, f)
	step := f.try(t, req)
	f.answer(&req, step, content("b.txt", "never seen before\n"))
	f.try(t, req)
	f.page(t, "/pulls/2/resolve-conflicts")
	if n := countObjects(t, f); n != objects {
		t.Errorf("wrote %d objects", n-objects)
	}
}

func TestResolveRestack_EmptyCommits(t *testing.T) {
	f := newStackFixture(t)
	f.commit(t, "b", "keep.txt", "x\n")
	f.commit(t, "a", "b.txt", "from a\n")
	req := f.flagged(t)
	f.answer(&req, f.try(t, req), choose("b.txt", "base"))
	step := f.try(t, req)
	assertStrings(t, "states", states(step), "dropped", "clean")
	f.apply(t, req)
	assertStrings(t, "b's commits", f.log(t, "a", "b"), "b keep.txt")

	t.Run("nothing left", func(t *testing.T) {
		f := newStackFixture(t)
		f.commit(t, "a", "b.txt", "from a\n")
		req := f.flagged(t)
		f.answer(&req, f.try(t, req), choose("b.txt", "base"))
		for _, req.Apply = range []bool{false, true} {
			if code, body := f.resolve(t, req); code != http.StatusUnprocessableEntity || !strings.Contains(body, "nothing would be left") {
				t.Errorf("apply %v: %d %s", req.Apply, code, body)
			}
		}
		if got := branchHash(t, f.git, "b").String(); got != req.Head {
			t.Error("b moved")
		}
	})
}

func TestResolveRestack_EditsThatDontOverlap(t *testing.T) {
	const lines = "1\n2\n3\n4\n5\n6\n7\n8\n9\n"
	f := newStackFixture(t)
	f.commit(t, "a", "shared.txt", lines)
	if code, body := f.restack(2); code != http.StatusOK {
		t.Fatalf("restack: %d %s", code, body)
	}
	// The push of the restack looks at the stack again, and a branch that has moved by then changes the pins.
	testutil.WaitForBackground(t)
	f.commit(t, "b", "shared.txt", strings.Replace(lines, "1", "one", 1))
	f.commit(t, "a", "shared.txt", strings.Replace(lines, "9", "nine", 1))
	req := f.flagged(t)
	step := f.try(t, req)
	assertStrings(t, "states", states(step), "clean", "auto")
	wantOn(t, "the page", f.page(t, "/pulls/2/resolve-conflicts"), `"current":-1`)
	f.apply(t, req)
	if got := f.read(t, "b", "shared.txt"); got != "one\n2\n3\n4\n5\n6\n7\n8\nnine\n" {
		t.Errorf("shared.txt = %q", got)
	}
}

func TestHeadPushed_RecordsACommitWhileTheBaseMoves(t *testing.T) {
	f := newStackFixture(t)
	testutil.WaitForBackground(t)
	repo, err := f.svc.Repo.Get(t.Context(), f.owner.name, f.name)
	if err != nil {
		t.Fatal(err)
	}
	name := plumbing.NewBranchReferenceName("a")
	tip, below := branchHash(t, f.git, "a"), branchHash(t, f.git, "main")
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() {
		for from, to := tip, below; ; from, to = to, from {
			select {
			case <-stop:
				done <- nil
				return
			default:
			}
			if err := f.git.Storer.CheckAndSetReference(plumbing.NewHashReference(name, to), plumbing.NewHashReference(name, from)); err != nil {
				done <- err
				return
			}
		}
	}()
	recorded := 0
	for range 300 {
		// It may refuse while the base has no commit to read, but never records that.
		if f.svc.Stack.HeadPushed(t.Context(), repo, "b") == nil {
			recorded++
		}
		if got := f.pull(t, 2).StackBaseSHA; got != tip.String() && got != below.String() {
			t.Errorf("recorded %q, want a commit the base was at", got)
			break
		}
	}
	close(stop)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if recorded == 0 {
		t.Error("nothing was recorded")
	}
}

func TestResolveRestack_PinsAndMismatches(t *testing.T) {
	f := newStackFixture(t)
	f.commit(t, "a", "b.txt", "from a\n")
	req := f.flagged(t)
	f.answer(&req, f.try(t, req), content("b.txt", "both\n"))
	good := req.Commits[0]
	for name, commits := range map[string][]commitAnswer{
		"wrong path":     {{SHA: good.SHA, Resolutions: []answer{content("other.txt", "x")}}},
		"answered twice": {good, good},
		"unknown commit": {good, {SHA: strings.Repeat("1", 40), Resolutions: good.Resolutions}},
	} {
		bad := req
		bad.Commits = commits
		for _, bad.Apply = range []bool{false, true} {
			if code, body := f.resolve(t, bad); code != http.StatusUnprocessableEntity {
				t.Errorf("%s, apply %v: %d %s, want 422", name, bad.Apply, code, body)
			}
		}
	}
	for _, branch := range []string{"a", "b"} {
		f.commit(t, branch, "moved.txt", branch+"\n")
		for _, req.Apply = range []bool{false, true} {
			if code, body := f.resolve(t, req); code != http.StatusConflict {
				t.Errorf("%s moved, apply %v: %d %s, want 409", branch, req.Apply, code, body)
			}
		}
	}
	assertStrings(t, "b's commits", f.log(t, req.From, "b"), "b moved.txt", "b b.txt")
	if !f.pull(t, 2).NeedsRestack {
		t.Error("a refusal cleared the mark")
	}

	none := newStackFixture(t)
	h := branchHash(t, none.git, "b").String()
	if code, _ := none.resolve(t, restackRequest{Base: h, From: h, Head: h}); code != http.StatusConflict {
		t.Errorf("not flagged: %d, want 409", code)
	}
	if rr := requestAPIBody(f.api, http.MethodPost, f.resolvePath(t), seedSignedInUser(t, f.db).token, `{}`); rr.Code != http.StatusForbidden && rr.Code != http.StatusNotFound {
		t.Errorf("stranger: %d", rr.Code)
	}
}

func TestResolveRestack_RulesHoldForAdminsToo(t *testing.T) {
	f := newStackFixture(t)
	f.commit(t, "a", "b.txt", "from a\n")
	req := f.flagged(t)
	f.answer(&req, f.try(t, req), content("b.txt", "both\n"))
	refused := func(what, reason string) {
		t.Helper()
		for _, req.Apply = range []bool{false, true} {
			if code, body := f.resolve(t, req); code != http.StatusUnprocessableEntity || !strings.Contains(body, reason) {
				t.Errorf("%s, apply %v: %d %s, want 422 with %q", what, req.Apply, code, body, reason)
			}
		}
		wantNotOn(t, what, f.page(t, "/pulls/2"), "/pulls/2/resolve-conflicts")
		if branchHash(t, f.git, "b").String() != req.Head {
			t.Fatalf("%s: b moved", what)
		}
	}
	f.protect(t, "b", "block_force_push = TRUE")
	refused("force push rule", "blocks force pushes")
	testutil.Exec(t, f.db, `UPDATE branch_protections SET block_force_push = FALSE, require_signed_commits = TRUE WHERE repo_id = $1`, f.id)
	refused("signature rule", "sign")
	testutil.Exec(t, f.db, `DELETE FROM branch_protections WHERE repo_id = $1`, f.id)
	testutil.Exec(t, f.db, `UPDATE repositories SET default_branch = 'b' WHERE id = $1`, f.id)
	refused("default branch", "default branch")
	testutil.Exec(t, f.db, `UPDATE repositories SET default_branch = 'main' WHERE id = $1`, f.id)
	testutil.Exec(t, f.db, `UPDATE pull_requests SET needs_restack = TRUE WHERE repo_id = $1 AND number = 1`, f.id)
	refused("one below flagged", "resolve #1 first")
}

// The mark outlasts the Stack: with a merged and c closed, b is alone on main.
func TestResolveRestack_OutsideAStack(t *testing.T) {
	f := newStackFixture(t)
	f.commit(t, "main", "b.txt", "from main\n")
	if code, body := f.patch(3, `{"state":"closed"}`); code != http.StatusOK {
		t.Fatalf("close: %d %s", code, body)
	}
	f.merge(t, 1, "squash")
	pr := f.pull(t, 2)
	if !pr.NeedsRestack || pr.StackID != nil || pr.BaseBranch != "main" {
		t.Fatalf("needs restack %v, stack %v, base %s", pr.NeedsRestack, pr.StackID, pr.BaseBranch)
	}
	for _, action := range []string{"update-branch", "resolve-conflicts"} {
		body := `{"base_sha":"` + branchHash(t, f.git, "main").String() + `","head_sha":"` + branchHash(t, f.git, "b").String() + `"}`
		if rr := requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls/2/"+action, f.owner.token, body); rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "needs a restack") {
			t.Errorf("%s: %d %s, want 422", action, rr.Code, rr.Body)
		}
	}
	req := restackRequest{Base: branchHash(t, f.git, "main").String(), From: pr.StackBaseSHA, Head: branchHash(t, f.git, "b").String()}
	step := f.try(t, req)
	if len(step.Commits) != 1 {
		t.Fatalf("commits = %v, want b's own one", step.Commits)
	}
	f.answer(&req, step, content("b.txt", "both\n"))
	f.apply(t, req)
	assertStrings(t, "b's commits", f.log(t, "main", "b"), "b b.txt")
	assertStrings(t, "b's files", f.files(t, "main", "b"), "b.txt")
	if f.pull(t, 2).NeedsRestack {
		t.Error("still marked")
	}
}

func TestResolveRestack_MarksTheOneAboveWhenItConflicts(t *testing.T) {
	f := newStackFixture(t)
	f.commit(t, "c", "b.txt", "from c\n")
	f.commit(t, "a", "b.txt", "from a\n")
	req := f.flagged(t)
	f.answer(&req, f.try(t, req), content("b.txt", "both\n"))
	f.apply(t, req)
	if c := f.pull(t, 3); !c.NeedsRestack || c.RestackReason != "conflict in b.txt" {
		t.Errorf("c needs restack %v, %q", c.NeedsRestack, c.RestackReason)
	}
	wantOn(t, "c", f.page(t, "/pulls/3"), f.path+"/pulls/3/resolve-conflicts")
}

func TestResolveRestack_ModifyDelete(t *testing.T) {
	f := newStackFixture(t)
	f.commit(t, "b", "a.txt", "edited by b\n")
	f.commit(t, "b", "after.txt", "x\n")
	tip, err := f.git.CommitObject(branchHash(t, f.git, "a"))
	if err != nil {
		t.Fatal(err)
	}
	blob, err := tip.File("a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.code.DeleteFile(t.Context(), service.FullViewOf(f.owner.name, f.name), "a", "a.txt", blob.Hash.String(), raceAuthor, "drop a.txt"); err != nil {
		t.Fatal(err)
	}
	req := f.flagged(t)
	step := f.try(t, req)
	if got := step.Files[0]; got.Label != "Changed here, deleted on the base" || got.KeepSide != "head" {
		t.Errorf("file = %+v", got)
	}
	f.answer(&req, step, choose("a.txt", "head"))
	f.apply(t, req)
	if got := f.read(t, "b", "a.txt"); got != "edited by b\n" {
		t.Errorf("a.txt = %q", got)
	}
}

func TestResolveRestack_LaterCommitTheBrowserCantShow(t *testing.T) {
	f := newStackFixture(t)
	big := strings.Repeat("0123456789abcdef\n", 70000)
	f.commit(t, "b", "big.txt", big)
	f.commit(t, "a", "b.txt", "from a\n")
	f.commit(t, "a", "big.txt", "small\n")
	req := f.flagged(t)
	f.answer(&req, f.try(t, req), content("b.txt", "both\n"))
	step := f.try(t, req)
	if step.Current != 1 || !strings.Contains(step.Blocked, "over 1 MiB (big.txt)") {
		t.Errorf("current %d, blocked %q", step.Current, step.Blocked)
	}
	req.Apply = true
	if code, _ := f.resolve(t, req); code != http.StatusUnprocessableEntity {
		t.Errorf("apply: %d, want 422", code)
	}
	if branchHash(t, f.git, "b") != plumbing.NewHash(req.Head) {
		t.Error("b moved")
	}
}

// The scan after a web commit reads only the newest one, so an earlier commit's answers must be checked before it.
func TestResolveRestack_BlocksASecretInAnyCommit(t *testing.T) {
	f := newStackFixture(t)
	f.commit(t, "b", "after.txt", "x\n")
	f.commit(t, "a", "b.txt", "from a\n")
	req := f.flagged(t)
	f.answer(&req, f.try(t, req), content("b.txt", "key = "+awsKey+"\n"))
	f.api = f.protectedAPI(t)
	req.Apply = true
	if code, body := f.resolve(t, req); code != http.StatusUnprocessableEntity || !strings.Contains(body, "secret detected") {
		t.Errorf("got %d %s, want 422 naming the secret", code, body)
	}
	if branchHash(t, f.git, "b").String() != req.Head {
		t.Error("b moved")
	}
}

func (f *stackFixture) protectedAPI(t *testing.T) http.Handler {
	t.Helper()
	cfg := &config.Config{
		Server:         config.ServerConfig{BaseURL: "http://localhost:8080"},
		Auth:           config.AuthConfig{JWTSecret: testJWTSecret, JWTExpiry: time.Hour, CookieName: testCookieName},
		Git:            config.GitConfig{ReposRoot: f.root},
		SecretScanning: config.SecretScanningConfig{PushProtection: true, MaxBlobBytes: 1 << 20, PushTimeout: 10 * time.Second, MaxBlobs: 5000},
	}
	h, err := router.New(service.New(store.New(f.db), cfg), cfg, fstest.MapFS{})
	if err != nil {
		t.Fatal(err)
	}
	return h
}
