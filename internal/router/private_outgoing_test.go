package router_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const everyEvent = "push,create,delete,pull_request,issue_comment,pull_request_review"

func (p *privateRepo) gitDir(r *model.Repository) string {
	p.t.Helper()
	// The router made its repository root with t.TempDir, whose directories share a parent.
	dirs, err := filepath.Glob(filepath.Join(filepath.Dir(p.t.TempDir()), "*", r.OwnerName, r.Name+".git"))
	if err != nil || len(dirs) != 1 {
		p.t.Fatalf("repository directory: %v, %v", dirs, err)
	}
	return dirs[0]
}

func (p *privateRepo) scan(query string, args ...any) (n int) {
	p.t.Helper()
	if err := p.db.QueryRow(query, args...).Scan(&n); err != nil {
		p.t.Fatal(err)
	}
	return n
}

// heard counts what the outside was told: webhook deliveries, feed events, and a push mirror that is due.
type heard struct{ hooks, events, mirrors int }

func (p *privateRepo) listen() {
	p.t.Helper()
	testutil.Exec(p.t, p.db, `INSERT INTO webhooks (repo_id, url, events) VALUES ($1, 'http://127.0.0.1:1/hook', $2)`, p.repo.ID, everyEvent)
	testutil.Exec(p.t, p.db, `INSERT INTO push_mirrors (repo_id, remote_url, interval_seconds, next_sync_at) VALUES ($1, 'https://example.test/x.git', 86400, NOW() + INTERVAL '1 day')`, p.repo.ID)
}

func (p *privateRepo) heard() heard {
	p.t.Helper()
	return heard{
		p.scan(`SELECT COUNT(*) FROM webhook_deliveries d JOIN webhooks w ON w.id = d.webhook_id WHERE w.repo_id = $1`, p.repo.ID),
		p.scan(`SELECT COUNT(*) FROM events WHERE repo_id = $1`, p.repo.ID),
		p.scan(`SELECT COUNT(*) FROM push_mirrors WHERE repo_id = $1 AND next_sync_at < NOW() + INTERVAL '1 hour'`, p.repo.ID),
	}
}

func (p *privateRepo) silent(what string, do func()) {
	p.t.Helper()
	before := p.heard()
	do()
	time.Sleep(250 * time.Millisecond)
	if after := p.heard(); after != before {
		p.t.Errorf("%s: heard %+v, before it %+v", what, after, before)
	}
}

func (p *privateRepo) loud(what string, want heard, do func()) {
	p.t.Helper()
	testutil.Exec(p.t, p.db, `UPDATE push_mirrors SET next_sync_at = NOW() + INTERVAL '1 day' WHERE repo_id = $1`, p.repo.ID)
	before := p.heard()
	do()
	want.hooks, want.events = want.hooks+before.hooks, want.events+before.events
	var got heard
	for range 500 {
		if got = p.heard(); got == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	p.t.Errorf("%s: heard %+v, want %+v", what, got, want)
}

func TestPrivateBranch_NothingOutsideHearsOfAPush(t *testing.T) {
	p, invited, stranger := newPushedRepo(t)
	p.listen()
	p.silent("a push to it", func() {
		invited.commit("work", "origin/"+hiddenBranch, "more.txt")
		invited.git("push", "-q", "origin", "work:"+hiddenBranch)
	})
	p.silent("a new one", func() { invited.git("push", "-q", "-o", "private", "origin", "origin/main:refs/heads/quiet") })
	p.silent("its deletion", func() { invited.git("push", "-q", "origin", ":quiet") })
	p.silent("a branch made from it", func() { invited.git("push", "-q", "origin", "work:refs/heads/inherits") })

	p.loud("a visible branch beside a private one", heard{hooks: 2, events: 1, mirrors: 1}, func() {
		stranger.commit("open", "origin/main", "open.txt")
		stranger.git("push", "-q", "origin", "open")
	})
}

func TestPrivateBranch_NothingOutsideHearsOfTheWeb(t *testing.T) {
	p := newPrivateRepo(t)
	p.listen()
	remove := func(name string) {
		p.want(p.send(http.MethodDelete, p.api("/branches?name=%s", name), nil, p.invited), http.StatusOK, "delete "+name)
	}
	p.silent("a new one", func() {
		p.want(p.post(p.api("/branches"), url.Values{"name": {"quiet"}, "private": {"true"}}, p.invited), http.StatusCreated, "create")
	})
	p.silent("its deletion", func() { remove("quiet") })

	var number int
	p.silent("a pull request, its comment and its close", func() {
		number = p.openPull(hiddenBranch, "main", p.invited)
		p.want(p.send(http.MethodPost, p.api("/pulls/%d/comments", number), map[string]any{"body": "hush"}, p.invited), http.StatusCreated, "comment")
		p.want(p.send(http.MethodPatch, p.api("/pulls/%d", number), map[string]any{"state": "closed"}, p.invited), http.StatusOK, "close")
		p.want(p.send(http.MethodPatch, p.api("/pulls/%d", number), map[string]any{"state": "open"}, p.invited), http.StatusOK, "reopen")
	})
	// The merge itself is public: one push of main.
	p.loud("its merge", heard{hooks: 1, mirrors: 1}, func() {
		p.want(p.merge(number, "merge", true, p.invited), http.StatusOK, "merge")
	})
	p.loud("made visible", heard{hooks: 1, mirrors: 1}, func() {
		p.want(p.send(http.MethodPost, p.api("/invite-lists/%d/make-visible", p.list.ID), nil, p.invited), http.StatusOK, "make visible")
	})
	p.loud("a visible one", heard{hooks: 1, mirrors: 1}, func() { remove(hiddenBranch) })
}

func (p *privateRepo) inbox(user int64, who *http.Cookie, kind string) (rows int, shown bool) {
	p.t.Helper()
	rows = p.scan(`SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND repo_id = $2 AND type = $3`, user, p.repo.ID, kind)
	return rows, strings.Contains(p.get("/notifications", who).Body.String(), hiddenBranch)
}

func TestPrivatePull_NotifiesOnlyWhoSeesIt(t *testing.T) {
	p := newPrivateRepo(t)
	number := p.openPull(hiddenBranch, "main", p.invited)
	inserted := func(user int64) int {
		return p.scan(`SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND repo_id = $2`, user, p.repo.ID)
	}
	testutil.Exec(t, p.db, `INSERT INTO watches (user_id, repo_id, level) VALUES ($1, $2, 'watching')`, p.strangerID, p.repo.ID)
	comment := func(body string, who *http.Cookie) {
		p.want(p.send(http.MethodPost, p.api("/pulls/%d/comments", number), map[string]any{"body": body}, who), http.StatusCreated, "comment")
	}
	comment("ask @"+p.username(p.strangerID), p.invited)
	comment("hello @"+p.username(p.invitedID), p.owner)
	for range 500 {
		if inserted(p.invitedID) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if inserted(p.invitedID) == 0 {
		t.Error("somebody who sees it isn't told")
	}
	if n := inserted(p.strangerID); n != 0 {
		t.Errorf("%d notifications for an uninvited watcher", n)
	}
}

func TestBranchInvite_IsToldAndEndsWithTheInvite(t *testing.T) {
	p := newPrivateRepo(t)
	number := p.openPull(hiddenBranch, "main", p.invited)
	member := p.api("/invite-lists/%d/members/%s", p.list.ID, p.username(p.strangerID))
	for range 2 {
		if rr := p.send(http.MethodPut, member, nil, p.invited); rr.Code >= 300 {
			t.Fatalf("invite: %d %s", rr.Code, rr.Body)
		}
	}
	if rows, shown := p.inbox(p.strangerID, p.stranger, "branch_invite"); rows != 1 || !shown {
		t.Errorf("after two invites: %d rows, shown %v", rows, shown)
	}
	page := p.get("/notifications", p.stranger).Body.String()
	if !strings.Contains(page, "invited you to a private branch") || !strings.Contains(page, fmt.Sprintf("%s/tree/%s", p.path, hiddenBranch)) {
		t.Error("the row doesn't say what it is or link to the branch")
	}
	p.want(p.send(http.MethodPost, p.api("/pulls/%d/comments", number), map[string]any{"body": "ask @" + p.username(p.strangerID)}, p.invited), http.StatusCreated, "comment")
	for range 500 {
		if rows, _ := p.inbox(p.strangerID, p.stranger, "mention"); rows == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(p.get("/notifications", p.stranger).Body.String(), "PR of "+hiddenBranch) {
		t.Error("an invited person doesn't see the mention")
	}

	if rr := p.send(http.MethodDelete, member, nil, p.invited); rr.Code >= 300 {
		t.Fatalf("uninvite: %d %s", rr.Code, rr.Body)
	}
	if body := p.get("/notifications", p.stranger).Body.String(); strings.Contains(body, hiddenBranch) || strings.Contains(body, "private branch") {
		t.Error("old rows stay after the invite ended")
	}

	testutil.Exec(t, p.db, `UPDATE notifications SET read = TRUE WHERE user_id = $1`, p.strangerID)
	p.want(p.send(http.MethodPut, member, nil, p.owner), http.StatusOK, "invite again")
	if rows, shown := p.inbox(p.strangerID, p.stranger, "branch_invite"); rows != 1 || !shown {
		t.Errorf("invited again: %d rows, shown %v", rows, shown)
	}
	if p.scan(`SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND type = 'branch_invite' AND NOT read AND actor_id = $2`, p.strangerID, p.repo.OwnerID) != 1 {
		t.Error("the row isn't unread, or doesn't name who invited last")
	}
}

func TestPrivateBranch_CopiesOfTheRepositoryLeaveItOut(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	p := newPrivateRepo(t)
	ctx := context.Background()
	p.branch("visible", "main", p.strangerID)
	p.openPull(hiddenBranch, "main", p.invited)
	author := service.GitAuthor{Name: "T", Email: "t@example.com"}
	big := map[string]string{"visible": strings.Repeat("a", 64), hiddenBranch: strings.Repeat("b", 64)}
	for branch, oid := range big {
		pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + oid + "\nsize 5\n"
		if _, err := p.svc.Code.CommitFile(ctx, service.FullView(p.repo), branch, "big.bin", []byte(pointer), author, "big"); err != nil {
			t.Fatal(err)
		}
		testutil.Exec(t, p.db, `INSERT INTO lfs_blobs (oid, size) VALUES ($1, 5) ON CONFLICT DO NOTHING`, oid)
		testutil.Exec(t, p.db, `INSERT INTO lfs_objects (repo_id, oid) VALUES ($1, $2)`, p.repo.ID, oid)
	}
	testutil.Exec(t, p.db, `UPDATE repositories SET is_template = TRUE WHERE id = $1`, p.repo.ID)
	src, err := p.svc.Repo.Get(ctx, p.repo.OwnerName, p.repo.Name)
	if err != nil {
		t.Fatal(err)
	}
	name := p.username(p.invitedID)
	git := func(r *model.Repository, args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", p.gitDir(r)}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	fork, err := p.svc.Repo.Fork(ctx, src.OwnerName, src.Name, p.invitedID, name, service.ForkOptions{Name: "fork"})
	if err != nil {
		t.Fatal(err)
	}
	small, err := p.svc.Repo.Fork(ctx, src.OwnerName, src.Name, p.strangerID, p.username(p.strangerID), service.ForkOptions{Name: "small", DefaultBranchOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if n := p.scan(`SELECT COUNT(*) FROM lfs_objects WHERE repo_id = $1`, fork.ID); n != 1 {
		t.Errorf("the fork has %d large files, want the visible one", n)
	}
	copied, err := p.svc.Repo.CreateFromTemplate(ctx, src.ID, p.invitedID, name, "copied", "")
	if err != nil {
		t.Fatal(err)
	}
	for what, c := range map[string]struct {
		repo *model.Repository
		refs string
	}{
		"template copy":            {copied, "refs/heads/main\nrefs/heads/visible\n"},
		"fork":                     {fork, "refs/heads/main\nrefs/heads/visible\n"},
		"fork of the default only": {small, "refs/heads/main\n"},
	} {
		if got := git(c.repo, "for-each-ref", "--format=%(refname)"); got != c.refs {
			t.Errorf("%s: refs %q", what, got)
		}
		if objects := git(c.repo, "cat-file", "--batch-check", "--batch-all-objects"); strings.Contains(objects, p.hidden) || !strings.Contains(objects, p.visible) {
			t.Errorf("%s holds the hidden commit, or not the visible one", what)
		}
		git(c.repo, "fsck", "--strict")
		if head, err := os.ReadFile(filepath.Join(p.gitDir(c.repo), "HEAD")); err != nil || strings.TrimSpace(string(head)) != "ref: refs/heads/main" {
			t.Errorf("%s: HEAD %s, %v", what, head, err)
		}
	}
}
