package handler_test

import (
	"database/sql"
	"encoding/json"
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
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const keyPath = "config/deploy.env"

func protectionOff(c *config.SecretScanningConfig) { c.PushProtection = false }

var mergeStrategies = []string{"ff", "merge", "squash", "rebase"}

func (e *pushEnv) leaveRefusedCommit(t *testing.T) plumbing.Hash {
	t.Helper()
	c := testutil.NewPushClient(t, e.r.git)
	bad := c.Commit(e.r.mainTip, keyFile(), "add key")
	if got := e.push(t, c, create(topicRef, bad))[topicRef]; got != e.wantRefusal(1) {
		t.Fatalf("push = %q", got)
	}
	return bad
}

func (e *pushEnv) allowRebase(t *testing.T, db *sql.DB) {
	t.Helper()
	testutil.Exec(t, db, `UPDATE repositories SET allow_rebase_merge = TRUE WHERE id = $1`, e.r.id)
}

func (e *pushEnv) allow(t *testing.T) {
	t.Helper()
	if err := e.svcs.SecretAlert.Close(t.Context(), onlyAlert(t, e).ID, e.r.owner.id, model.SecretResolutionUsedInTests); err != nil {
		t.Fatal(err)
	}
}

func (e *pushEnv) api(method, path, body string) (int, string) {
	rr := requestAPIBody(e.h, method, "/api/v1/repos"+e.r.path+path, e.r.owner.token, body)
	return rr.Code, rr.Body.String()
}

func (e *pushEnv) openPull(t *testing.T, head, base string) {
	t.Helper()
	if code, body := e.api(http.MethodPost, "/pulls", `{"title":"x","head_branch":"`+head+`","base_branch":"`+base+`"}`); code != http.StatusCreated {
		t.Fatalf("open pull = %d %s", code, body)
	}
}

// seedOldPull stands for a pull request from before its branches had to be branches.
func seedOldPull(t *testing.T, db *sql.DB, repoID, authorID int64, title, head, base string) {
	t.Helper()
	pr := &model.PullRequest{RepoID: repoID, AuthorID: authorID, Title: title, State: model.PRStateOpen, HeadBranch: head, BaseBranch: base}
	if err := store.NewPullStore(db).Create(t.Context(), pr); err != nil {
		t.Fatal(err)
	}
}

func (e *pushEnv) merge(number int, strategy string) (int, string) {
	return e.api(http.MethodPatch, "/pulls/"+strconv.Itoa(number), `{"state":"merged","merge_strategy":"`+strategy+`"}`)
}

func (e *pushEnv) wantReached(t *testing.T, commit plumbing.Hash) {
	t.Helper()
	eventually(t, "an alert at the landed commit", func() bool {
		for _, a := range e.alerts(t) {
			for _, l := range e.locations(t, a.ID) {
				if l.ReachedRef && l.CommitSHA == commit.String() {
					return true
				}
			}
		}
		return false
	})
}

func holdsKey(t *testing.T, git *gogit.Repository, branch string) bool {
	t.Helper()
	c, err := git.CommitObject(branchHash(t, git, branch))
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.File(keyPath)
	return err == nil
}

func (e *pushEnv) fork(t *testing.T, db *sql.DB) (signedInUser, *gogit.Repository) {
	t.Helper()
	u := seedSignedInUser(t, db)
	if rr := requestAPIBody(e.h, http.MethodPost, "/api/v1/repos"+e.r.path+"/fork", u.token, "{}"); rr.Code != http.StatusCreated {
		t.Fatalf("fork = %d %s", rr.Code, rr.Body)
	}
	git, err := gogit.PlainOpen(filepath.Join(filepath.Dir(filepath.Dir(e.r.gitDir)), u.name, e.r.name+".git"))
	if err != nil {
		t.Fatal(err)
	}
	return u, git
}

// commitUnscanned stands for a push owner's own rules let through.
func (e *pushEnv) commitUnscanned(t *testing.T, owner, path, content string) {
	t.Helper()
	if _, err := e.svcs.Code.CommitFile(t.Context(), service.FullViewOf(owner, e.r.name), "main", path, []byte(content), raceAuthor, "Add "+path); err != nil {
		t.Fatal(err)
	}
}

func (e *pushEnv) openForkPull(t *testing.T, u signedInUser) {
	t.Helper()
	rr := requestAPIBody(e.h, http.MethodPost, "/api/v1/repos"+e.r.path+"/pulls", u.token,
		`{"title":"x","head_branch":"main","base_branch":"main","head_repo":"`+u.name+"/"+e.r.name+`"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("open fork pull = %d %s", rr.Code, rr.Body)
	}
}

func TestSecretScan_MergingARefusedCommit(t *testing.T) {
	for _, strategy := range mergeStrategies {
		t.Run(strategy, func(t *testing.T) {
			db := testutil.OpenTestDB(t)
			e := newPushEnv(t, db, nil)
			e.allowRebase(t, db)
			seedOldPull(t, db, e.r.id, e.r.owner.id, "x", e.leaveRefusedCommit(t).String(), "main")

			code, body := e.api(http.MethodPatch, "/pulls/1", `{"auto_merge":"enable","auto_merge_strategy":"`+strategy+`"}`)
			assertRefused(t, "auto-merge", code, body, "auto-merge can't merge this: "+e.wantRefusal(1))
			code, body = e.merge(1, strategy)
			assertRefused(t, "the merge", code, body, "merge blocked: "+e.wantRefusal(1))
			assertRef(t, e.r, "main", e.r.mainTip)
			if a := onlyAlert(t, e); !a.Blocked {
				t.Errorf("alert = %+v, want blocked", a)
			}

			e.allow(t)
			if code, body := e.merge(1, strategy); code != http.StatusOK {
				t.Fatalf("once allowed = %d %s", code, body)
			}
			e.wantReached(t, branchHash(t, e.r.git, "main"))
		})
	}
}

func TestSecretScan_MergeWithProtectionOffAlertsAdmins(t *testing.T) {
	for _, strategy := range mergeStrategies {
		t.Run(strategy, func(t *testing.T) {
			db := testutil.OpenTestDB(t)
			e := newPushEnv(t, db, protectionOff)
			e.allowRebase(t, db)
			u, _ := e.fork(t, db)
			e.commitUnscanned(t, u.name, keyPath, keyLine)
			e.commitUnscanned(t, u.name, "clean.txt", "clean\n")
			e.openForkPull(t, u)
			// main moves on, so a rebase replays the commits.
			if strategy != "ff" {
				e.commitUnscanned(t, e.r.owner.name, "later.txt", "later\n")
			}

			if code, body := e.merge(1, strategy); code != http.StatusOK {
				t.Fatalf("merge = %d %s", code, body)
			}
			eventually(t, "the admins' notice", func() bool { return e.notes.count() == 1 })
			if a := onlyAlert(t, e); a.Blocked || a.State != model.SecretAlertOpen {
				t.Errorf("alert = %+v, want open and reached", a)
			}
		})
	}
}

func TestSecretScan_MergeFromAForkObeysTheReceivingRepository(t *testing.T) {
	for _, strategy := range mergeStrategies {
		t.Run(strategy, func(t *testing.T) {
			db := testutil.OpenTestDB(t)
			e := newPushEnv(t, db, nil)
			e.allowRebase(t, db)
			u, _ := e.fork(t, db)
			e.commitUnscanned(t, u.name, keyPath, keyLine)
			e.commitUnscanned(t, u.name, "clean.txt", "clean\n")
			e.openForkPull(t, u)

			code, body := e.merge(1, strategy)
			assertRefused(t, "the merge", code, body, "merge blocked: "+e.wantRefusal(1))
			assertRef(t, e.r, "main", e.r.mainTip)
			setSecretMode(t, e.svcs, e.r.id, secretscan.Alert, false)
			if code, body := e.merge(1, strategy); code != http.StatusOK {
				t.Errorf("under an alert-only rule = %d %s", code, body)
			}
			eventually(t, "the alert to be reached", func() bool { return !onlyAlert(t, e).Blocked })
		})
	}
}

func TestSecretScan_SquashJudgesTheNetChange(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)
	u, git := e.fork(t, db)
	e.commitUnscanned(t, u.name, keyPath, keyLine)
	c, err := git.CommitObject(branchHash(t, git, "main"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := c.File(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svcs.Code.DeleteFile(t.Context(), service.FullViewOf(u.name, e.r.name), "main", keyPath, f.Hash.String(), raceAuthor, "Remove key"); err != nil {
		t.Fatal(err)
	}
	e.commitUnscanned(t, u.name, "clean.txt", "clean\n")
	e.openForkPull(t, u)

	code, body := e.merge(1, "merge")
	assertRefused(t, "every commit", code, body, e.wantRefusal(1))
	if code, body := e.merge(1, "squash"); code != http.StatusOK {
		t.Errorf("a squash = %d %s", code, body)
	}
	e.waitPostReceive(t, 1)
	if a := onlyAlert(t, e); !a.Blocked {
		t.Errorf("alert = %+v, want blocked: the key never reached a branch", a)
	}
}

func TestSecretScan_LiveTokenInAForkIsRevokedAtTheMerge(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)
	_, raw, _ := newOwnerToken(t, e, db)
	u, _ := e.fork(t, db)
	e.commitUnscanned(t, u.name, "tok.env", "TOKEN="+raw+"\n")
	e.openForkPull(t, u)

	code, body := e.merge(1, "merge")

	assertRefused(t, "the merge", code, body, "merge blocked: secret detected: Cloudzilla access token in tok.env:1 (the token was revoked)")
	if _, _, err := e.svcs.AccessToken.Validate(t.Context(), raw); err == nil {
		t.Error("the leaked token still validates")
	}
}

func TestSecretScan_StackWithAHeadAtARefusedCommit(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)
	bad := e.leaveRefusedCommit(t).String()
	c := testutil.NewPushClient(t, e.r.git)
	top := plumbing.NewBranchReferenceName("top")
	if got := e.push(t, c, create(top, c.Commit(e.r.mainTip, map[string]string{"top.txt": "top\n"}, "top")))[top]; got != "ok" {
		t.Fatalf("push = %q", got)
	}
	seedOldPull(t, db, e.r.id, e.r.owner.id, "x", bad, "main")
	seedOldPull(t, db, e.r.id, e.r.owner.id, "x", "top", bad)
	testutil.Exec(t, db, `WITH s AS (INSERT INTO pull_stacks (repo_id) VALUES ($1) RETURNING id)
		UPDATE pull_requests SET stack_id = (SELECT id FROM s), stack_position = number WHERE repo_id = $1`, e.r.id)
	if n := countRows(t, db, `SELECT COUNT(*) FROM pull_requests WHERE repo_id = $1 AND stack_id IS NOT NULL`, e.r.id); n != 2 {
		t.Fatalf("%d stacked pull requests, want 2", n)
	}

	code, body := e.merge(2, "merge")

	assertRefused(t, "the stack", code, body, "#1, below this one, can't merge: merge blocked: "+e.wantRefusal(1))
	assertRef(t, e.r, "main", e.r.mainTip)
}

func TestSecretScan_CreatingARefAtARefusedCommit(t *testing.T) {
	for _, kind := range []string{"branches", "tags", "releases"} {
		t.Run(kind, func(t *testing.T) {
			e := newPushEnv(t, testutil.OpenTestDB(t), nil)
			bad := e.leaveRefusedCommit(t)
			ref, path, body := plumbing.NewTagReferenceName("n"), "/"+kind+"?name=n&from="+bad.String(), ""
			switch kind {
			case "branches":
				ref = plumbing.NewBranchReferenceName("n")
			case "releases":
				path, body = "/releases", `{"tag_name":"n","target":"`+bad.String()+`","name":"n"}`
			}

			code, got := e.api(http.MethodPost, path, body)
			assertRefused(t, kind, code, got, e.wantRefusal(1))
			if _, err := e.r.git.Reference(ref, true); err == nil {
				t.Errorf("%s exists", ref)
			}

			setSecretMode(t, e.svcs, e.r.id, secretscan.Alert, false)
			if code, got := e.api(http.MethodPost, path, body); code != http.StatusCreated {
				t.Fatalf("under an alert-only rule = %d %s", code, got)
			}
			e.wantReached(t, bad)
			eventually(t, "the admins' notice", func() bool { return e.notes.count() == 1 })
		})
	}
}

func TestSecretScan_RestoringAHeadAtARefusedCommit(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)
	bad := e.leaveRefusedCommit(t).String()
	seedOldPull(t, db, e.r.id, e.r.owner.id, "x", bad, "main")
	testutil.Exec(t, db, `UPDATE pull_requests SET state = 'merged', merged_at = NOW(), merged_head_sha = $2 WHERE repo_id = $1`, e.r.id, bad)

	code, body := e.api(http.MethodPost, "/pulls/1/head-branch", "")

	assertRefused(t, "restoring it", code, body, e.wantRefusal(1))
	if e.svcs.Code.HasBranch(t.Context(), service.FullViewOf(e.r.owner.name, e.r.name), bad) {
		t.Error("the refused branch exists")
	}
}

func TestSecretScan_UpdatingABranchFromARefusedBase(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)
	seedOldPull(t, db, e.r.id, e.r.owner.id, "x", "feature", e.leaveRefusedCommit(t).String())

	code, body := e.api(http.MethodPost, "/pulls/1/update-branch", "")

	assertRefused(t, "the update", code, body, e.wantRefusal(1))
	assertRef(t, e.r, "feature", e.r.featureTip)
}

func TestSecretScan_SyncForkAlertsOnEveryCommitItBrings(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)
	u, git := e.fork(t, db)
	e.commitUnscanned(t, e.r.owner.name, keyPath, keyLine)
	e.commitUnscanned(t, e.r.owner.name, "clean.txt", "clean\n")

	rr := requestAPI(e.h, http.MethodPost, "/"+u.name+"/"+e.r.name+"/sync-fork", u.token)

	if rr.Code != http.StatusSeeOther || !holdsKey(t, git, "main") {
		t.Fatalf("sync = %d %s", rr.Code, rr.Body)
	}
	eventually(t, "the fork's alert", func() bool {
		return countRows(t, db, `SELECT COUNT(*) FROM secret_scan_locations l JOIN secret_scan_alerts a ON a.id = l.alert_id
			JOIN repositories r ON r.id = a.repo_id WHERE r.owner_name = $1 AND a.state = 'open' AND l.reached_ref`, u.name) == 1
	})
	e.waitPostReceive(t, 1)
}

func TestSecretScan_TypedTextIsRefused(t *testing.T) {
	key := strings.TrimSpace(keyLine)

	t.Run("conflict resolution", func(t *testing.T) {
		e := newPushEnv(t, testutil.OpenTestDB(t), nil)
		e.openPull(t, "feature", "main")
		e.commitUnscanned(t, e.r.owner.name, "f.txt", "other\n")
		code, body := e.api(http.MethodPost, "/pulls/1/resolve-conflicts",
			`{"base_sha":"`+branchHash(t, e.r.git, "main").String()+`","head_sha":"`+e.r.featureTip.String()+
				`","resolutions":[{"path":"f.txt","choice":"content","content":"`+key+`"}]}`)
		assertRefused(t, "resolving", code, body, "secret detected: aws_access_key_id in f.txt:1")
		assertRef(t, e.r, "feature", e.r.featureTip)
	})

	t.Run("suggestion", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		e := newPushEnv(t, db, nil)
		pullID := seedOpenPull(t, db, e.r.seededRepo)
		id := strconv.FormatInt(testutil.InsertLineComment(t, db, pullID, e.r.id, e.r.owner.id, e.r.owner.name, "f.txt", "right", 1, "try this", key), 10)
		anchorThreadsToHead(t, db, e.r, pullID)
		code, body := e.api(http.MethodPost, "/pulls/1/line_comments/"+id+"/apply", "")
		assertRefused(t, "one", code, body, "secret detected: aws_access_key_id in f.txt:1")
		code, body = e.api(http.MethodPost, "/pulls/1/suggestions/apply", `{"ids":[`+id+`]}`)
		assertRefused(t, "a batch", code, body, "secret detected: aws_access_key_id in f.txt:1")
		assertRef(t, e.r, "feature", e.r.featureTip)
	})

	t.Run("profile README", func(t *testing.T) {
		db := testutil.OpenTestDB(t)
		e := newPushEnv(t, db, nil)
		testutil.Exec(t, db, `UPDATE repositories SET name = owner_name WHERE id = $1`, e.r.id)
		dir := filepath.Join(filepath.Dir(e.r.gitDir), e.r.owner.name+".git")
		if err := os.CopyFS(dir, os.DirFS(e.r.gitDir)); err != nil {
			t.Fatal(err)
		}
		git, err := gogit.PlainOpen(dir)
		if err != nil {
			t.Fatal(err)
		}
		rr := postForm(t, e.h, e.r.owner.token, "/settings/profile-readme", url.Values{"content": {key}})
		if got := rr.Header().Get("Location"); !strings.HasSuffix(got, "readme_error=secret") {
			t.Errorf("location = %q", got)
		}
		if branchHash(t, git, "main") != e.r.mainTip {
			t.Error("main moved")
		}
	})
}

func TestSecretScan_ResolvingAForksConflictsJudgesOnlyWhatWasTyped(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)
	u, git := e.fork(t, db)
	commit := func(owner, branch, from, path, content string) string {
		t.Helper()
		view := service.FullViewOf(owner, e.r.name)
		var upd service.RefUpdate
		var err error
		if from != "" {
			upd, err = e.svcs.Code.CommitFileOnNewBranch(t.Context(), view, from, branch, path, []byte(content), raceAuthor, "x")
		} else {
			upd, err = e.svcs.Code.CommitFile(t.Context(), view, branch, path, []byte(content), raceAuthor, "x")
		}
		if err != nil {
			t.Fatal(err)
		}
		return upd.New.String()
	}
	headSHA := commit(u.name, "fix", "main", "both.txt", "head\n")
	secret := keyFile()[keyPath]
	commit(e.r.owner.name, "main", "", keyPath, secret)
	baseSHA := commit(e.r.owner.name, "main", "", "both.txt", "base\n")
	rr := requestAPIBody(e.h, http.MethodPost, "/api/v1/repos"+e.r.path+"/pulls", u.token,
		`{"title":"x","head_repo":"`+u.name+"/"+e.r.name+`","head_branch":"fix","base_branch":"main","allow_maintainer_edits":true}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("open = %d %s", rr.Code, rr.Body)
	}
	resolve := func(content string) (int, string) {
		body, err := json.Marshal(map[string]any{"base_sha": baseSHA, "head_sha": headSHA,
			"resolutions": []map[string]string{{"path": "both.txt", "choice": "content", "content": content}}})
		if err != nil {
			t.Fatal(err)
		}
		return e.api(http.MethodPost, "/pulls/1/resolve-conflicts", string(body))
	}
	if code, body := resolve(secret); code != http.StatusUnprocessableEntity || !strings.Contains(body, "both.txt") {
		t.Errorf("a typed secret = %d %s", code, body)
	}
	if code, body := resolve("settled\n"); code != http.StatusOK || !holdsKey(t, git, "fix") {
		t.Errorf("a secret of the base = %d %s", code, body)
	}
}
