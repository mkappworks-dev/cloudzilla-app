package router_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (p *privateRepo) makePrivate(name string, who *http.Cookie) *httptest.ResponseRecorder {
	p.t.Helper()
	return p.post(p.api("/branches/make-private"), url.Values{"name": {name}}, who)
}

// mayMake checks the dialog, the API and, for a branch that isn't offered, the menu. A want of nil is a yes.
func (p *privateRepo) mayMake(name string, who *http.Cookie, want error) {
	p.t.Helper()
	code, text := http.StatusOK, ""
	if want != nil {
		code, text = http.StatusForbidden, want.Error()
	}
	dialog := p.get(p.path+"/refs/make-private?name="+url.QueryEscape(name), who)
	if dialog.Code != code || !strings.Contains(dialog.Body.String(), text) {
		p.t.Errorf("%s, the dialog: %d %.300s, want %d %s", name, dialog.Code, dialog.Body, code, text)
	}
	offered := strings.Contains(p.get(p.path+"/refs", who).Body.String(), "/refs/make-private?name="+url.QueryEscape(name)+`"`)
	if offered != (want == nil) && !errors.Is(want, service.ErrCommitsShared) {
		p.t.Errorf("%s: the menu offers it: %v", name, offered)
	}
	if want == nil {
		return
	}
	rr := p.makePrivate(name, who)
	if rr.Code != code || !strings.Contains(rr.Body.String(), text) {
		p.t.Errorf("%s, the API: %d %s, want %d %s", name, rr.Code, rr.Body, code, text)
	}
	if p.privateBranches()[name] != 0 {
		p.t.Errorf("%s became private", name)
	}
}

// pushed waits until the server handled a push: its answer reaches Git before the work that follows it.
func (p *privateRepo) pushed(branch, sha string, by int64, sole bool) {
	p.t.Helper()
	p.eventually("the push to "+branch, func() bool {
		tips, err := store.NewInviteListStore(p.db).SolePusherTips(context.Background(), p.repo.ID, by, []string{branch})
		return err == nil && (tips[branch] == sha) == sole
	})
}

func (p *privateRepo) addFile(branch, file string, who *http.Cookie) {
	p.t.Helper()
	form := url.Values{"path": {file}, "content": {file}, "message": {"add"}, "branch": {branch}}
	p.want(p.post(p.path+"/new/"+branch, form, who), http.StatusSeeOther, "add "+file)
}

func TestMakePrivate_OnlyTheSolePusher(t *testing.T) {
	p, invited, stranger := newPushedRepo(t)
	first := stranger.commit("shared", "origin/main", "one.txt")
	stranger.git("push", "-q", "origin", "shared")
	p.pushed("shared", first, p.strangerID, true)
	second := stranger.commit("shared", "shared", "two.txt")
	stranger.git("push", "-q", "origin", "shared")
	p.pushed("shared", second, p.strangerID, true)
	p.mayMake("shared", p.stranger, nil)
	p.mayMake("shared", p.invited, service.ErrNotYourBranch)

	invited.git("fetch", "-q")
	third := invited.commit("shared", "origin/shared", "three.txt")
	invited.git("push", "-q", "origin", "shared")
	p.pushed("shared", second, p.strangerID, false)
	p.mayMake("shared", p.stranger, service.ErrNotYourBranch)
	p.mayMake("shared", p.invited, service.ErrNotYourBranch)

	// Back at the commit where they were the only one.
	stranger.git("push", "-q", "--force", "origin", second+":shared")
	p.eventually("the force push", func() bool {
		return p.svc.Code.RefHash(context.Background(), service.FullView(p.repo), plumbing.NewBranchReferenceName("shared")) == second
	})
	p.mayMake("shared", p.stranger, service.ErrNotYourBranch)
	if third == second {
		t.Fatal("the other person's push changed nothing")
	}

	// A new branch of the name starts over.
	stranger.git("push", "-q", "origin", ":shared")
	stranger.git("push", "-q", "origin", "shared")
	p.pushed("shared", second, p.strangerID, true)
	p.want(p.makePrivate("shared", p.stranger), http.StatusOK, "the only pusher")
}

func TestMakePrivate_WebCommitsCountAsPushes(t *testing.T) {
	p := newPrivateRepo(t)
	p.want(p.post(p.api("/branches"), url.Values{"name": {"web"}}, p.stranger), http.StatusCreated, "create")
	p.mayMake("web", p.stranger, nil)
	p.addFile("web", "mine.txt", p.stranger)
	p.mayMake("web", p.stranger, nil)
	p.addFile("web", "theirs.txt", p.invited)
	p.mayMake("web", p.stranger, service.ErrNotYourBranch)
	p.mayMake("web", p.owner, nil)
}

func TestMakePrivate_AnUnrecordedMoveCountsAsSomebodyElses(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("old", "main", p.strangerID)
	testutil.Exec(t, p.db, `DELETE FROM branch_pushers WHERE repo_id = $1`, p.repo.ID)
	p.mayMake("old", p.stranger, service.ErrNotYourBranch)

	p.branch("moved", "main", p.strangerID)
	testutil.Exec(t, p.db, `UPDATE branch_pushers SET tip = $2 WHERE repo_id = $1`, p.repo.ID, p.visible)
	p.mayMake("moved", p.stranger, service.ErrNotYourBranch)
}

func TestMakePrivate_NothingOfOthersGoesAlong(t *testing.T) {
	p := newPrivateRepo(t)
	ctx := context.Background()
	for _, name := range []string{"below", "target", "merged-into", "taken", "ruled", "under-ruled", "copied"} {
		p.branch(name, "main", p.strangerID)
	}
	p.branch("above", "below", p.invitedID)
	p.openPull("above", "below", p.invited)
	p.mayMake("below", p.stranger, service.ErrOthersBuildOnIt)

	p.branch("theirs", "main", p.invitedID)
	p.openPull("theirs", "target", p.invited)
	p.mayMake("target", p.stranger, service.ErrOthersBuildOnIt)

	number := p.openPull("theirs", "merged-into", p.invited)
	testutil.Exec(t, p.db, `UPDATE pull_requests SET state = 'merged' WHERE id = $1`, p.pull(number).ID)
	p.mayMake("merged-into", p.stranger, service.ErrOthersBuildOnIt)

	p.openPull("taken", "main", p.invited)
	p.mayMake("taken", p.stranger, service.ErrOthersBuildOnIt)

	p.branch("release-1", "under-ruled", p.strangerID)
	p.openPull("release-1", "under-ruled", p.stranger)
	for _, pattern := range []string{"ruled", "release-*"} {
		if err := p.svc.BranchProtection.Create(ctx, &model.BranchProtection{RepoID: p.repo.ID, Pattern: pattern}); err != nil {
			t.Fatal(err)
		}
	}
	p.mayMake("ruled", p.stranger, service.ErrBranchHasRule)
	p.mayMake("under-ruled", p.stranger, service.ErrBranchHasRule)

	p.branch("copy", "copied", p.invitedID)
	p.mayMake("copied", p.stranger, service.ErrCommitsShared)

	for _, name := range []string{"below", "target", "ruled", "under-ruled", "copied"} {
		p.want(p.makePrivate(name, p.owner), http.StatusOK, name+" by an administrator")
	}
}

func TestPrivateBranch_ANewOneFollowsTheRulesToo(t *testing.T) {
	p, invited, stranger := newPushedRepo(t)
	if err := p.svc.BranchProtection.Create(context.Background(), &model.BranchProtection{RepoID: p.repo.ID, Pattern: "release-*"}); err != nil {
		t.Fatal(err)
	}
	refused := func(c *gitClone, spec string, want error, options ...string) {
		t.Helper()
		out, err := c.run(c.dir, append(append([]string{"push"}, options...), "origin", spec)...)
		if err == nil || !strings.Contains(out, want.Error()) {
			t.Errorf("push %s: %v\n%s", spec, err, out)
		}
	}
	form := url.Values{"name": {"release-1"}, "private": {"true"}}
	rr := p.post(p.api("/branches"), form, p.stranger)
	if p.want(rr, http.StatusUnprocessableEntity, "create"); !strings.Contains(rr.Body.String(), service.ErrBranchHasRule.Error()) {
		t.Errorf("create: %s", rr.Body)
	}
	stranger.commit("mine", "origin/main", "mine.txt")
	refused(stranger, "mine:release-1", service.ErrBranchHasRule, "-o", "private")
	// Private by itself, because of what it holds.
	invited.commit("built", "origin/"+hiddenBranch, "built.txt")
	refused(invited, "built:release-2", service.ErrBranchHasRule)
	p.want(p.post(p.api("/branches"), form, p.owner), http.StatusCreated, "an administrator creates it")

	p.branch("base", "main", p.invitedID)
	p.branch("theirs", "main", p.invitedID)
	p.openPull("theirs", "base", p.invited)
	p.deleteBranch("base")
	rr = p.post(p.api("/branches"), url.Values{"name": {"base"}, "private": {"true"}}, p.stranger)
	if p.want(rr, http.StatusUnprocessableEntity, "a name in use"); !strings.Contains(rr.Body.String(), service.ErrOthersBuildOnIt.Error()) {
		t.Errorf("a name in use: %s", rr.Body)
	}
	refused(stranger, "mine:base", service.ErrOthersBuildOnIt, "-o", "private")
}

func TestInviteList_OnlyAnAdministratorRemovesSomebodyWithWork(t *testing.T) {
	p := newPrivateRepo(t)
	_, reader, _ := p.user("r", model.RoleReader)
	authorID, author, authorCookie := p.user("a", model.RoleWriter)
	makerID, maker, _ := p.user("m", model.RoleWriter)
	member := func(name string) string { return p.api("/invite-lists/%d/members/%s", p.list.ID, name) }
	for _, name := range []string{reader, author, maker} {
		p.want(p.send(http.MethodPut, member(name), nil, p.invited), http.StatusOK, "invite")
	}
	number := p.openPull(hiddenBranch, "main", authorCookie)
	testutil.Exec(t, p.db, `UPDATE pull_requests SET state = 'closed' WHERE id = $1`, p.pull(number).ID)
	p.branch("made", hiddenBranch, makerID)

	for _, name := range []string{author, maker} {
		rr := p.send(http.MethodDelete, member(name), nil, p.invited)
		if p.want(rr, http.StatusForbidden, "the creator removes "+name); !strings.Contains(rr.Body.String(), service.ErrHasWorkOnList.Error()) {
			t.Errorf("the refusal: %s", rr.Body)
		}
	}
	dialog := func(who *http.Cookie) string {
		req := httptest.NewRequest(http.MethodGet, p.api("/invite-lists/%d", p.list.ID), nil)
		req.Header.Set("HX-Request", "true")
		return serve(p.h, req, who).Body.String()
	}
	for name, want := range map[string]bool{reader: true, author: false, maker: false} {
		if got := strings.Contains(dialog(p.invited), `aria-label="Remove `+name+`"`); got != want {
			t.Errorf("Remove for %s: %v", name, got)
		}
		if !strings.Contains(dialog(p.owner), `aria-label="Remove `+name+`"`) {
			t.Errorf("an administrator can't remove %s", name)
		}
	}
	p.want(p.send(http.MethodDelete, member(reader), nil, p.invited), http.StatusOK, "the creator removes a reader")
	p.want(p.send(http.MethodDelete, member(author), nil, p.owner), http.StatusOK, "an administrator removes the author")
	if d, err := p.svc.InviteList.Get(context.Background(), p.repo, p.invitedID, p.list.ID); err != nil || len(d.People) != 2 {
		t.Errorf("the list = %+v, %v; author %d", d, err, authorID)
	}
}

func TestInviteList_InAnArchivedRepository(t *testing.T) {
	p := newPrivateRepo(t)
	_, reader, _ := p.user("r", model.RoleReader)
	_, other, _ := p.user("x", model.RoleReader)
	number := p.openPull(hiddenBranch, "main", p.invited)
	testutil.Exec(t, p.db, `UPDATE pull_requests SET state = 'closed' WHERE id = $1`, p.pull(number).ID)
	member := func(name string) string { return p.api("/invite-lists/%d/members/%s", p.list.ID, name) }
	p.want(p.send(http.MethodPut, member(reader), nil, p.owner), http.StatusOK, "invite")
	testutil.Exec(t, p.db, `UPDATE repositories SET is_archived = TRUE WHERE id = $1`, p.repo.ID)

	for _, who := range []*http.Cookie{p.owner, p.invited} {
		p.want(p.send(http.MethodPut, member(other), nil, who), http.StatusForbidden, "invite")
		p.want(p.send(http.MethodPost, p.api("/invite-lists/%d/make-visible", p.list.ID), nil, who), http.StatusForbidden, "make visible")
		p.want(p.send(http.MethodPost, p.api("/pulls/%d/reveal", number), nil, who), http.StatusForbidden, "reveal")
		req := httptest.NewRequest(http.MethodGet, p.api("/invite-lists/%d", p.list.ID), nil)
		req.Header.Set("HX-Request", "true")
		body := serve(p.h, req, who).Body.String()
		if !strings.Contains(body, "This repository is archived") || strings.Contains(body, "invite-username") || strings.Contains(body, "/make-visible") {
			t.Errorf("the dialog: %s", body)
		}
		if got := strings.Contains(body, `aria-label="Remove `); got != (who == p.owner) {
			t.Errorf("Remove shown: %v", got)
		}
		if strings.Contains(p.get(fmt.Sprintf("%s/pulls/%d", p.path, number), who).Body.String(), "/reveal") {
			t.Error("the pull request offers Reveal")
		}
	}
	p.want(p.send(http.MethodDelete, member(reader), nil, p.invited), http.StatusForbidden, "the creator removes")
	p.want(p.send(http.MethodDelete, member(reader), nil, p.owner), http.StatusOK, "an administrator removes")
}

func TestDefaultBranch_CannotBePrivate(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("next", "main", p.strangerID)
	save := func(branch, about string) *httptest.ResponseRecorder {
		return p.post(p.path+"/settings/general", url.Values{"description": {about}, "default_branch": {branch}}, p.owner)
	}
	column := func() (name string) {
		if err := p.db.QueryRow(`SELECT default_branch FROM repositories WHERE id = $1`, p.repo.ID).Scan(&name); err != nil {
			t.Fatal(err)
		}
		return name
	}
	settings := p.get(p.path+"/settings", p.owner).Body.String()
	if strings.Contains(settings, `value="`+hiddenBranch+`"`) || !strings.Contains(settings, `value="next"`) {
		t.Error("the settings offer a private branch as the default one, or not a visible one")
	}
	rr := save(hiddenBranch, "changed")
	if p.want(rr, http.StatusUnprocessableEntity, "a private branch"); !strings.Contains(rr.Body.String(), service.ErrDefaultPrivate.Error()) {
		t.Errorf("the refusal: %s", rr.Body)
	}
	if got := column(); got != "main" {
		t.Fatalf("the default branch is %s", got)
	}

	// The request read the repository before the default branch changed.
	if rr := save("next", ""); rr.Code >= 400 {
		t.Fatalf("a visible branch: %d %s", rr.Code, rr.Body)
	}
	v, err := p.svc.RefAccess.View(context.Background(), p.repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	owner := p.repo.OwnerID
	if _, err := p.svc.InviteList.MakePrivate(context.Background(), v, p.repo, owner, "next"); !errors.Is(err, service.ErrDefaultPrivate) {
		t.Errorf("Make private of the new default branch: %v", err)
	}

	// As a build before the rule could leave it.
	testutil.Exec(t, p.db, `UPDATE repositories SET default_branch = $2 WHERE id = $1`, p.repo.ID, hiddenBranch)
	if rr := save(hiddenBranch, "still saved"); rr.Code >= 400 {
		t.Errorf("saving the rest: %d %s", rr.Code, rr.Body)
	}
	if rr := save("main", ""); rr.Code >= 400 || column() != "main" {
		t.Errorf("changing it: %d %s", rr.Code, rr.Body)
	}
}

func (p *privateRepo) indexed() map[string]string {
	p.t.Helper()
	rows, err := p.db.Query(`SELECT file_path, ref FROM code_search_index WHERE repo_id = $1`, p.repo.ID)
	if err != nil {
		p.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var path, ref string
		if err := rows.Scan(&path, &ref); err != nil {
			p.t.Fatal(err)
		}
		out[path] = ref
	}
	if err := rows.Err(); err != nil {
		p.t.Fatal(err)
	}
	return out
}

func TestCodeSearch_HoldsTheDefaultBranchOnly(t *testing.T) {
	p, _, owner := newPushedRepo(t)
	ctx := context.Background()
	index := func() map[string]string {
		t.Helper()
		if err := p.svc.Index.IndexRepo(ctx, p.repo); err != nil {
			t.Fatal(err)
		}
		return p.indexed()
	}
	owner.commit("next", "origin/main", "go.mod")
	owner.commit("next", "next", "soon.txt")
	owner.git("push", "-q", "origin", "next")
	owner.commit("work", "origin/main", "gone.txt")
	owner.git("push", "-q", "origin", "work:main")
	if got := index(); got["gone.txt"] != "main" || got["README.md"] != "main" {
		t.Fatalf("indexed %v", got)
	}

	owner.git("rm", "-q", "gone.txt")
	owner.git("commit", "-q", "-m", "remove")
	owner.git("push", "-q", "origin", "work:main")
	p.eventually("the removed file leaves the index", func() bool { _, there := p.indexed()["gone.txt"]; return !there })

	testutil.Exec(t, p.db, `INSERT INTO code_search_index (repo_id, ref, file_path, content) VALUES ($1, 'main', 'leftover.txt', 'x'), ($1, 'older', 'elsewhere.txt', 'x')`, p.repo.ID)
	if got := index(); len(got) != 1 || got["README.md"] != "main" {
		t.Errorf("after leftovers: %v", got)
	}

	if rr := p.post(p.path+"/settings/general", url.Values{"default_branch": {"next"}}, p.owner); rr.Code >= 400 {
		t.Fatalf("change the default branch: %d %s", rr.Code, rr.Body)
	}
	p.eventually("the new default branch is indexed", func() bool {
		got := p.indexed()
		return got["soon.txt"] == "next" && got["README.md"] == "next" && got["go.mod"] == "next"
	})
	// A run that started before the change.
	if err := store.NewCodeSearchStore(p.db).Index(ctx, p.repo.ID, "main", "late.txt", "x"); err != nil {
		t.Fatal(err)
	}
	if _, late := p.indexed()["late.txt"]; late {
		t.Error("a file of the former default branch was indexed")
	}

	testutil.Exec(t, p.db, `UPDATE repositories SET default_branch = 'main' WHERE id = $1`, p.repo.ID)
	p.want(p.makePrivate("next", p.owner), http.StatusOK, "make the former default branch private")
	for path, ref := range p.indexed() {
		if ref == "next" {
			t.Errorf("%s of a private branch stays in the index", path)
		}
	}
}

func TestFeed_NoPushToAPrivateBranch(t *testing.T) {
	p := newPrivateRepo(t)
	ctx := context.Background()
	for _, name := range []string{hiddenBranch, "main"} {
		p.svc.Event.RecordPush(ctx, p.invitedID, "x", &p.repo.ID, p.repo.Name, p.repo.OwnerName, model.PushSummary{Branch: name})
	}
	testutil.Exec(t, p.db, `UPDATE private_branches SET deleted_at = NOW() WHERE repo_id = $1`, p.repo.ID)
	p.svc.Event.RecordPush(ctx, p.invitedID, "x", &p.repo.ID, p.repo.Name, p.repo.OwnerName, model.PushSummary{Branch: hiddenBranch, PushedAt: time.Now().Add(-time.Minute)})
	var names string
	if err := p.db.QueryRow(`SELECT COALESCE(string_agg(payload->>'branch', ','), '') FROM events WHERE repo_id = $1 AND event_type = 'push'`, p.repo.ID).Scan(&names); err != nil || names != "main" {
		t.Errorf("events for %q, %v", names, err)
	}
}
