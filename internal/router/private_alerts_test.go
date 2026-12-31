package router_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const leakedKey = "AKIA" + "J5ZQ4XW7N3PBDKLM"

func (p *privateRepo) eventually(what string, ok func() bool) {
	p.t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	p.t.Fatalf("%s didn't happen", what)
}

// leak pushes a commit with a key to branch and waits for its alert.
func (c *gitClone) leak(branch, from string, options ...string) string {
	c.p.t.Helper()
	c.git("checkout", "-q", "-B", branch, from)
	if err := os.WriteFile(filepath.Join(c.dir, "leak.env"), []byte("key="+leakedKey+"\n"), 0o644); err != nil {
		c.p.t.Fatal(err)
	}
	c.git("add", "leak.env")
	c.git("commit", "-q", "-m", "leak")
	c.git(append(append([]string{"push", "-q"}, options...), "origin", branch)...)
	sha := c.git("rev-parse", "HEAD")
	c.p.eventually("the alert", func() bool {
		return c.p.scan(`SELECT COUNT(*) FROM secret_scan_locations l JOIN secret_scan_alerts a ON a.id = l.alert_id WHERE a.repo_id = $1 AND l.commit_sha = $2 AND l.reached_ref`, c.p.repo.ID, sha) == 1
	})
	return sha
}

func (p *privateRepo) alertShown(who *http.Cookie) bool {
	p.t.Helper()
	page, list := p.get(p.path+"/security/secrets/1", who), p.get(p.path+"/security/secrets", who).Body.String()
	inList := strings.Contains(list, "/security/secrets/1\"")
	if shown := page.Code == http.StatusOK; shown != inList {
		p.t.Errorf("the alert's page answers %d, and the list names it: %v", page.Code, inList)
	}
	return inList
}

func TestPrivateAlert_IsForPeopleWhoSeeTheBranch(t *testing.T) {
	p, invited, _ := newPushedRepo(t)
	invited.leak(quietBranch, "origin/main", "-o", "private")

	for name, who := range map[string]*http.Cookie{"the pusher": p.invited, "the owner": p.owner} {
		if !p.alertShown(who) {
			t.Errorf("%s doesn't see the alert", name)
		}
		if body := p.get(p.path+"/security/secrets/1", who).Body.String(); !strings.Contains(body, quietBranch) {
			t.Errorf("%s doesn't read the branch", name)
		}
	}
	unused := p.get(p.path+"/security/secrets/9", p.stranger)
	if got := p.get(p.path+"/security/secrets/1", p.stranger); answer(got, "/secrets/1") != answer(unused, "/secrets/9") {
		t.Error("the hidden alert answers unlike an unused number")
	}
	if body := p.get(p.path+"/security/secrets", p.stranger).Body.String(); strings.Contains(body, "leak.env") || strings.Contains(body, "security/secrets/1\"") {
		t.Error("the list names the hidden alert")
	}
	for _, page := range []string{"/security/rules", "/issues"} {
		seen, hidden := p.get(p.path+page, p.invited).Body.String(), p.get(p.path+page, p.stranger).Body.String()
		if a, b := strings.Count(seen, ">1<"), strings.Count(hidden, ">1<"); a <= b {
			t.Errorf("%s shows an uninvited writer the count: %d and %d", page, a, b)
		}
	}
	for _, action := range []string{"close", "reopen", "allow"} {
		p.want(p.post(p.path+"/security/secrets/1/"+action, url.Values{"resolution": {"false_positive"}}, p.stranger), http.StatusNotFound, action)
	}
	if n := p.scan(`SELECT COUNT(*) FROM secret_scan_alerts WHERE repo_id = $1 AND state = 'open'`, p.repo.ID); n != 1 {
		t.Error("an uninvited writer closed the alert")
	}
}

func TestPrivateAlert_IsShownOncePublished(t *testing.T) {
	testutil.Parallel(t)
	merge := func(strategy string) func(*testing.T, *privateRepo) {
		return func(t *testing.T, p *privateRepo) {
			p.want(p.merge(p.openPull(quietBranch, "main", p.invited), strategy, true, p.invited), http.StatusOK, "merge")
		}
	}
	for name, tc := range map[string]struct {
		publish   func(*testing.T, *privateRepo)
		namesItIn bool
	}{
		"ff":     {merge("ff"), false},
		"merge":  {merge("merge"), false},
		"squash": {merge("squash"), false},
		"make visible": {func(t *testing.T, p *privateRepo) {
			p.want(p.send(http.MethodPost, p.api("/invite-lists/%d/make-visible", p.privateBranches()[quietBranch]), nil, p.invited), http.StatusOK, "make visible")
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			p, invited, _ := newPushedRepo(t)
			invited.leak(quietBranch, "origin/main", "-o", "private")
			if p.alertShown(p.stranger) {
				t.Fatal("shown before")
			}
			tc.publish(t, p)
			p.eventually("showing the alert", func() bool { return p.get(p.path+"/security/secrets/1", p.stranger).Code == http.StatusOK })
			if !p.alertShown(p.stranger) {
				t.Error("the list leaves the alert out")
			}
			body := p.get(p.path+"/security/secrets/1", p.stranger).Body.String()
			if strings.Contains(body, quietBranch) != tc.namesItIn {
				t.Errorf("the page names the branch: %v", !tc.namesItIn)
			}
			if !strings.Contains(body, "leak.env") {
				t.Error("the page names no file")
			}
		})
	}
}

func TestPrivateAlert_OfAVisibleBranchHidesItsPrivateSightings(t *testing.T) {
	p, invited, _ := newPushedRepo(t)
	open := invited.leak("open-work", "origin/main")
	invited.commit(quietBranch, "origin/main", "first.txt")
	private := invited.leak(quietBranch, quietBranch, "-o", "private")

	ctx := context.Background()
	alerts := store.NewSecretAlertStore(p.db)
	id := p.scan(`SELECT id FROM secret_scan_alerts WHERE repo_id = $1`, p.repo.ID)
	for name, tc := range map[string]struct {
		who   *http.Cookie
		sight store.PullSight
		want  []string
	}{
		"uninvited": {p.stranger, store.PullSight{}, []string{open}},
		"invited":   {p.invited, store.PullSight{Lists: []int64{p.privateBranches()[quietBranch]}}, []string{open, private}},
	} {
		if body := p.get(p.path+"/security/secrets/1", tc.who).Body.String(); strings.Contains(body, private[:7]) != (len(tc.want) == 2) || !strings.Contains(body, open[:7]) {
			t.Errorf("%s: the page shows the wrong commits", name)
		}
		locations, err := alerts.Locations(ctx, int64(id), tc.sight)
		events, err2 := alerts.Events(ctx, int64(id), tc.sight)
		if err != nil || err2 != nil {
			t.Fatal(err, err2)
		}
		var found, told []string
		for _, l := range locations {
			found = append(found, l.CommitSHA)
		}
		for _, e := range events {
			told = append(told, e.CommitSHA)
		}
		if !slices.Equal(found, tc.want) || !slices.Equal(told, tc.want) {
			t.Errorf("%s: locations %v and events %v, want %v", name, found, told, tc.want)
		}
	}
}

func TestPrivateAlert_GoesWithABranchMadePrivate(t *testing.T) {
	p, invited, _ := newPushedRepo(t)
	invited.leak("open-work", "origin/main")
	if !p.alertShown(p.stranger) {
		t.Fatal("a visible branch's alert is hidden")
	}
	p.eventually("the push event", func() bool {
		return p.scan(`SELECT COUNT(*) FROM events WHERE repo_id = $1 AND event_type = 'push' AND payload->>'branch' = 'open-work'`, p.repo.ID) > 0
	})
	p.want(p.send(http.MethodPost, p.api("/branches/make-private?name=open-work"), nil, p.invited), http.StatusOK, "make private")
	if p.alertShown(p.stranger) {
		t.Error("the alert stays")
	}
	if !p.alertShown(p.invited) {
		t.Error("the branch's own person lost it")
	}
}

func TestPrivateAlert_GoesWithACommitForcePushedAway(t *testing.T) {
	p, invited, _ := newPushedRepo(t)
	invited.leak("open-work", "origin/main")
	invited.commit("open-work", "origin/main", "clean.txt")
	invited.git("push", "-q", "-f", "origin", "open-work")
	p.want(p.send(http.MethodPost, p.api("/branches/make-private?name=open-work"), nil, p.invited), http.StatusOK, "make private")
	if p.alertShown(p.stranger) {
		t.Error("the alert of the commit that was replaced stays")
	}
}

func TestPrivateAlert_ACreateBlockedByTheScanIsOnTheList(t *testing.T) {
	p, _, _ := newPushedRepo(t)
	alerts := store.NewSecretAlertStore(p.db)
	refs, err := p.svc.RefAccess.View(context.Background(), p.repo, &p.invitedID)
	if err != nil {
		t.Fatal(err)
	}
	refused := errors.New("refused")
	blocked := func(_ *gogit.Repository, _, tip plumbing.Hash) error {
		sg := model.SecretSighting{CommitSHA: tip.String(), FilePath: "blocked.env", Line: 1, Ref: "refs/heads/unborn", ActorID: p.invitedID}
		if _, _, err := alerts.Record(context.Background(), p.repo.ID, "github_token", "h1", "ghp_", model.SecretEventBlocked, sg); err != nil {
			t.Error(err)
		}
		return refused
	}
	if err := p.svc.Code.CreateBranch(context.Background(), refs.CreatingPrivate(0), "unborn", "main", blocked); !errors.Is(err, refused) {
		t.Fatal(err)
	}
	if p.privateBranches()["unborn"] != 0 {
		t.Error("a row stays for the branch")
	}
	if n := p.scan(`SELECT COUNT(*) FROM secret_scan_locations l JOIN secret_scan_alerts a ON a.id = l.alert_id WHERE a.repo_id = $1 AND l.list_id IS NULL`, p.repo.ID); n != 0 {
		t.Error("every writer sees where it was blocked")
	}
}

func TestPrivateAlert_ABlockedPushNamesNothing(t *testing.T) {
	p, _, _ := newPushedRepo(t)
	alerts := store.NewSecretAlertStore(p.db)
	sg := model.SecretSighting{CommitSHA: p.hidden, FilePath: "blocked.env", Line: 1, Ref: "refs/heads/" + hiddenBranch, ActorID: p.invitedID}
	if _, _, err := alerts.Record(context.Background(), p.repo.ID, "github_token", "h1", "ghp_", model.SecretEventBlocked, sg); err != nil {
		t.Fatal(err)
	}
	if body := p.get(p.path+"/security/secrets?state=blocked", p.stranger).Body.String(); strings.Contains(body, "blocked.env") {
		t.Error("an uninvited writer sees what was pushed to the private branch")
	}
	if body := p.get(p.path+"/security/secrets?state=blocked", p.invited).Body.String(); !strings.Contains(body, "blocked.env") {
		t.Error("the pusher doesn't see it")
	}
}

func TestPrivateAlert_AHistoryScanKeepsTheList(t *testing.T) {
	p, _, _ := newPushedRepo(t)
	ctx := context.Background()
	author := service.GitAuthor{Name: "Tester", Email: "tester@example.com"}
	if _, err := p.svc.Code.CommitFile(ctx, service.FullView(p.repo), hiddenBranch, "leak.env", []byte("key="+leakedKey+"\n"), author, "leak"); err != nil {
		t.Fatal(err)
	}
	if _, incomplete, err := p.svc.SecretScan.ScanRepo(ctx, p.repo); err != nil || incomplete {
		t.Fatal(incomplete, err)
	}
	if p.alertShown(p.stranger) || !p.alertShown(p.invited) {
		t.Error("the alert of a history scan isn't on the branch's list")
	}
}

func TestPrivateAlert_AHistoryScanFilesTheSameFileOnBothSides(t *testing.T) {
	testutil.Parallel(t)
	p, _, _ := newPushedRepo(t)
	ctx := context.Background()
	author := service.GitAuthor{Name: "Tester", Email: "tester@example.com"}
	for _, branch := range []string{hiddenBranch, "main"} {
		if _, err := p.svc.Code.CommitFile(ctx, service.FullView(p.repo), branch, "leak.env", []byte("key="+leakedKey+"\n"), author, "leak"); err != nil {
			t.Fatal(err)
		}
		// Commit dates are whole seconds, and the hidden commit has to come first.
		time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)))
	}
	if _, incomplete, err := p.svc.SecretScan.ScanRepo(ctx, p.repo); err != nil || incomplete {
		t.Fatal(incomplete, err)
	}
	if !p.alertShown(p.stranger) {
		t.Error("the alert of the visible commit is hidden")
	}
	if n := p.scan(`SELECT COUNT(*) FROM secret_scan_locations l JOIN secret_scan_alerts a ON a.id = l.alert_id WHERE a.repo_id = $1 AND l.list_id = $2`, p.repo.ID, p.list.ID); n != 1 {
		t.Errorf("%d locations on the branch's list, want 1", n)
	}
}

func (p *privateRepo) counted(user int64) int {
	p.t.Helper()
	return p.scan(`SELECT COALESCE(SUM(commit_count), 0) FROM commit_day_counts WHERE repo_id = $1 AND user_id = $2`, p.repo.ID, user)
}

func TestPrivateCommit_CountsOnceItIsPublished(t *testing.T) {
	for name, publish := range map[string]func(*privateRepo){
		"merge": func(p *privateRepo) {
			p.want(p.merge(p.openPull(quietBranch, "main", p.invited), "ff", true, p.invited), http.StatusOK, "merge")
		},
		"make visible": func(p *privateRepo) {
			p.want(p.send(http.MethodPost, p.api("/invite-lists/%d/make-visible", p.privateBranches()[quietBranch]), nil, p.invited), http.StatusOK, "make visible")
		},
	} {
		t.Run(name, func(t *testing.T) {
			p, invited, _ := newPushedRepo(t)
			email := fmt.Sprintf("c%d@example.com", p.invitedID)
			testutil.Exec(t, p.db, `INSERT INTO user_emails (user_id, email, verified_at) VALUES ($1, $2, NOW())`, p.invitedID, email)
			commit := func(branch, file string, push ...string) {
				invited.commit(branch, "origin/main", file)
				invited.git("commit", "-q", "--amend", "--author", "T <"+email+">", "-m", file)
				invited.git(append(append([]string{"push", "-q"}, push...), "origin", branch)...)
			}
			commit(quietBranch, "quiet.txt", "-o", "private")
			commit("open-work", "open.txt")
			p.eventually("counting the visible commit", func() bool { return p.counted(p.invitedID) == 1 })
			testutil.WaitForBackground(t)
			if n := p.counted(p.invitedID); n != 1 {
				t.Fatalf("%d commits counted before publishing, want 1", n)
			}

			refs := service.NewRefAccessService(store.NewInviteListStore(p.db), nil, p.svc.Code)
			report, err := service.BackfillRepoStats(context.Background(), store.NewContributorStatsStore(p.db), refs, store.NewUserStore(p.db), *p.repo, true)
			if err != nil || report.CommitsWalked != 2 || p.counted(p.invitedID) != 1 {
				t.Errorf("a rebuild counted %+v, %v", report, err)
			}

			publish(p)
			p.eventually("counting the published commit", func() bool { return p.counted(p.invitedID) == 2 })
			testutil.WaitForBackground(t)
			if n := p.counted(p.invitedID); n != 2 {
				t.Errorf("%d commits counted, want 2", n)
			}
		})
	}
}

func (p *privateRepo) auditNames(name string) []string {
	p.t.Helper()
	rows, err := p.db.Query(`SELECT action || ' ' || COALESCE(metadata::text, '') FROM audit_log WHERE metadata::text LIKE '%' || $1 || '%' OR target_name LIKE '%' || $1 || '%'`, name)
	if err != nil {
		p.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			p.t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		p.t.Fatal(err)
	}
	return out
}

func TestPrivateBranch_TheAuditLogNamesNone(t *testing.T) {
	testutil.Parallel(t)
	p, _, _ := newPushedRepo(t)
	ctx := context.Background()
	srv := httptest.NewServer(p.h)
	t.Cleanup(srv.Close)
	owner := p.clone(srv, p.repo.OwnerID)
	suffix := testutil.UniqueSuffix(t)
	quiet, web, open := "quiet-"+suffix, "web-"+suffix, "open-"+suffix
	// One rule has the branch's own name as its pattern.
	for _, pattern := range []string{quiet, "web-*", "open-*"} {
		if err := p.svc.BranchProtection.Create(ctx, &model.BranchProtection{RepoID: p.repo.ID, Pattern: pattern, RequirePullRequest: true, AllowAdminBypass: true}); err != nil {
			t.Fatal(err)
		}
	}
	owner.commit(quiet, "origin/main", "a.txt")
	owner.git("push", "-q", "-o", "private", "origin", quiet)
	owner.commit(quiet, quiet, "b.txt")
	owner.git("push", "-q", "origin", quiet)
	p.want(p.send(http.MethodPost, p.api("/branches?name=%s&from=main&private=true", web), nil, p.owner), http.StatusCreated, "create in the browser")
	inherits := "inherits-" + suffix
	if err := p.svc.BranchProtection.Create(ctx, &model.BranchProtection{RepoID: p.repo.ID, Pattern: "inherits-*", RequirePullRequest: true, AllowAdminBypass: true}); err != nil {
		t.Fatal(err)
	}
	owner.git("push", "-q", "origin", quiet+":refs/heads/"+inherits)
	owner.commit(open, "origin/main", "c.txt")
	owner.git("push", "-q", "origin", open)
	owner.commit(open, open, "d.txt")
	owner.git("push", "-q", "origin", open)

	if err := p.svc.PushRule.Save(ctx, &model.PushRules{RepoID: p.repo.ID, CommitMessagePattern: "^OK", AllowAdminBypass: true}); err != nil {
		t.Fatal(err)
	}
	owner.commit(quiet, "origin/"+quiet, "subject.txt")
	owner.git("commit", "-q", "--amend", "-m", "telling-"+suffix)
	owner.git("push", "-q", "origin", quiet)
	if n := p.audited(model.AuditActionPushRulesBypass); n != 1 {
		t.Fatalf("%d push rule bypasses audited", n)
	}

	if n := p.audited(model.AuditActionBranchProtectionBypass); n < 5 {
		t.Fatalf("%d bypasses audited; the test bypasses less than it means to", n)
	}
	for _, name := range []string{quiet, web, inherits, "telling-" + suffix} {
		if got := p.auditNames(name); len(got) != 0 {
			t.Errorf("the audit log names %s: %v", name, got)
		}
	}
	if len(p.auditNames(open)) == 0 {
		t.Error("the entry for a visible branch lost its name")
	}
	path := p.svc.RefAccess.UnnamedPath(ctx, strings.TrimPrefix(p.path, "/"), p.api("/branches/%s", quiet))
	if strings.Contains(path, quiet) || !strings.HasSuffix(path, "/branches/(private branch)") {
		t.Errorf("admin mode audits the path %s", path)
	}
}

func TestPrivatePull_IsLeftOutOfAnExportOnceUninvited(t *testing.T) {
	p := newPrivateRepo(t)
	_, name, cookie := p.user("w", model.RoleWriter)
	member := p.api("/invite-lists/%d/members/%s", p.list.ID, name)
	p.want(p.send(http.MethodPut, member, nil, p.invited), http.StatusOK, "invite")
	var id int64
	if err := p.db.QueryRow(`SELECT id FROM users WHERE username = $1`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	number := p.openPull(hiddenBranch, "main", cookie)
	p.want(p.send(http.MethodPost, p.api("/pulls/%d/comments", number), map[string]any{"body": "a word"}, cookie), http.StatusCreated, "comment")
	exported := func() string {
		out := map[string]any{}
		exports := store.NewExportStore(p.db)
		var pulls []store.ExportPull
		var comments []store.ExportComment
		if err := exports.EachPull(context.Background(), id, func(v store.ExportPull) error { pulls = append(pulls, v); return nil }); err != nil {
			t.Fatal(err)
		}
		if err := exports.EachComment(context.Background(), id, func(v store.ExportComment) error { comments = append(comments, v); return nil }); err != nil {
			t.Fatal(err)
		}
		out["pulls"], out["comments"] = pulls, comments
		b, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := exported(); !strings.Contains(got, hiddenBranch) || !strings.Contains(got, "a word") {
		t.Fatalf("an invited person's export lacks their own work: %s", got)
	}
	p.want(p.send(http.MethodDelete, member, nil, p.owner), http.StatusOK, "uninvite")
	if got := exported(); got != `{"comments":null,"pulls":null}` {
		t.Errorf("the export of somebody no longer invited holds %s", got)
	}
}
