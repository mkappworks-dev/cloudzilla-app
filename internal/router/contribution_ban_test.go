package router_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const banned = "You can't contribute to this repository."

func (p *privateRepo) ban(id int64) {
	p.t.Helper()
	if _, _, err := store.NewContributionStore(p.db).Ban(context.Background(), p.repo.ID, id, p.invitedID, false); err != nil {
		p.t.Fatal(err)
	}
}

func TestBan_AWriterIsRefusedOnEveryWayToWrite(t *testing.T) {
	p, _, writer := newPushedRepo(t)
	writer.commit("work", "origin/main", "work.txt")
	writer.git("push", "-q", "origin", "work")
	number := p.openPull("work", "main", p.stranger)
	p.want(p.send(http.MethodPatch, p.api("/pulls/%d", number), map[string]any{"auto_merge": "enable", "auto_merge_strategy": "merge"}, p.stranger), http.StatusOK, "auto-merge")
	p.levels(model.ContributionEveryone)
	p.ban(p.strangerID)

	writer.git("fetch", "-q")
	writer.commit("more", "origin/main", "more.txt")
	writer.refused("push", "-q", "origin", "more")
	token, _, err := p.svc.AccessToken.Create(context.Background(), p.strangerID, service.NewToken{Name: "raw", Scopes: []string{"repo:write"}})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, p.path+".git/info/refs?service=git-receive-pack", nil)
	req.SetBasicAuth("git", token)
	if rr := serve(p.h, req); rr.Code != http.StatusForbidden || strings.TrimSpace(rr.Body.String()) != banned {
		t.Errorf("a push by a banned writer: %d %s", rr.Code, rr.Body)
	}
	if p.tip("more") != "" {
		t.Error("a banned writer pushed a branch")
	}
	for name, rr := range map[string]*httptest.ResponseRecorder{
		"web editor": p.post(p.path+"/edit/main/README.md", url.Values{"content": {"x"}, "path": {"README.md"}, "message": {"m"}, "branch": {"main"}}, p.stranger),
		"new branch": p.post(p.api("/branches"), url.Values{"name": {"x"}, "from": {"main"}}, p.stranger),
		"merge":      p.merge(number, "merge", false, p.stranger),
		"title":      p.send(http.MethodPatch, p.api("/pulls/%d", number), map[string]any{"title": "x"}, p.stranger),
		"status":     p.send(http.MethodPost, p.api("/statuses/%s", p.tip("work")), map[string]any{"state": "success", "context": "x"}, p.stranger),
		"settings":   p.get(p.path+"/settings", p.stranger),
	} {
		if rr.Code < 400 {
			t.Errorf("%s: %d", name, rr.Code)
		}
		if name == "new branch" && apiMessage(rr) != banned {
			t.Errorf("%s says %q", name, apiMessage(rr))
		}
	}

	p.passes("work")
	testutil.WaitForBackground(t)
	if p.pull(number).State != model.PRStateOpen {
		t.Error("the auto-merge that a banned person armed went through")
	}
}

func TestBan_ReadingStaysAndNothingElse(t *testing.T) {
	p := newPrivateRepo(t)
	ctx := context.Background()
	id, who := p.outsider("b")
	p.branch("work", "main", p.strangerID)
	p.levels(model.ContributionEveryone)
	owner, name := p.repo.OwnerName, p.repo.Name
	pull := p.openPull("work", "main", who)
	issue, err := p.svc.Issue.Create(ctx, owner, name, id, "Mine", "", "public")
	if err != nil {
		t.Fatal(err)
	}
	comment, err := p.svc.Comment.CreateForIssue(ctx, *p.repo, issue.ID, issue.Number, id, "x", "mine")
	if err != nil {
		t.Fatal(err)
	}
	line := p.send(http.MethodPost, p.api("/pulls/%d/line_comments", pull), map[string]any{"path": "work.txt", "line": 1, "body": "mine"}, who)
	var thread struct {
		ID       int64 `json:"id"`
		ThreadID int64 `json:"thread_id"`
	}
	if err := json.Unmarshal(line.Body.Bytes(), &thread); err != nil || thread.ThreadID == 0 {
		t.Fatalf("line comment: %d %s", line.Code, line.Body)
	}
	p.ban(id)

	body := map[string]any{"body": "changed"}
	for what, rr := range map[string]*httptest.ResponseRecorder{
		"open an issue":            p.send(http.MethodPost, p.api("/issues"), map[string]any{"title": "t"}, who),
		"comment on their issue":   p.send(http.MethodPost, p.api("/issues/%d/comments", issue.Number), body, who),
		"comment on their pull":    p.send(http.MethodPost, p.api("/pulls/%d/comments", pull), body, who),
		"react":                    p.post(p.api("/comments/%d/reactions", comment.ID), url.Values{"emoji": {"heart"}}, who),
		"edit their comment":       p.send(http.MethodPatch, p.api("/issues/%d/comments/%d", issue.Number, comment.ID), body, who),
		"delete their comment":     p.send(http.MethodDelete, p.api("/issues/%d/comments/%d", issue.Number, comment.ID), nil, who),
		"edit their line comment":  p.send(http.MethodPatch, p.api("/pulls/%d/line_comments/%d", pull, thread.ID), body, who),
		"delete a line comment":    p.send(http.MethodDelete, p.api("/pulls/%d/line_comments/%d", pull, thread.ID), nil, who),
		"resolve a conversation":   p.send(http.MethodPost, p.api("/pulls/%d/review_threads/%d/resolve", pull, thread.ThreadID), nil, who),
		"reply and resolve":        p.send(http.MethodPost, p.api("/pulls/%d/line_comments", pull), map[string]any{"thread_id": thread.ThreadID, "body": "x", "resolve": true}, who),
		"attach an image":          p.send(http.MethodPost, p.path+"/attachments", nil, who),
		"review":                   p.send(http.MethodPost, p.api("/pulls/%d/reviews", pull), map[string]any{"state": "comment", "body": "x"}, who),
		"open a pull request":      p.send(http.MethodPost, p.api("/pulls"), map[string]any{"title": "t", "head_branch": "work", "base_branch": "main"}, who),
		"edit their own issue":     p.send(http.MethodPatch, p.api("/issues/%d/edit", issue.Number), map[string]any{"title": "x"}, who),
		"close their own issue":    p.send(http.MethodPatch, p.api("/issues/%d", issue.Number), map[string]any{"state": "closed"}, who),
		"close their pull request": p.send(http.MethodPatch, p.api("/pulls/%d", pull), map[string]any{"state": "closed"}, who),
	} {
		if rr.Code != http.StatusForbidden {
			t.Errorf("%s: %d %s", what, rr.Code, clip(rr.Body.String()))
		}
	}
	if got := p.send(http.MethodPatch, p.api("/issues/%d/comments/%d", issue.Number, comment.ID), body, who); apiMessage(got) != banned {
		t.Errorf("the refusal says %q", apiMessage(got))
	}
	if p.pull(pull).State != model.PRStateOpen {
		t.Error("the pull request didn't stay open")
	}

	for _, path := range []string{p.path, p.path + "/issues/1", p.path + "/pulls/1", p.path + "/tree/main", p.path + ".git/info/refs?service=git-upload-pack"} {
		if rr := p.get(path, who); rr.Code != http.StatusOK {
			t.Errorf("GET %s: %d", path, rr.Code)
		}
	}
	for what, rr := range map[string]*httptest.ResponseRecorder{
		"star":  p.send(http.MethodPost, p.api("/star"), nil, who),
		"watch": p.send(http.MethodPut, p.api("/watch"), nil, who),
		"fork":  p.send(http.MethodPost, p.api("/fork"), map[string]any{}, who),
	} {
		if rr.Code >= 400 {
			t.Errorf("%s: %d %s", what, rr.Code, clip(rr.Body.String()))
		}
	}
}

func TestBan_AHiddenThingStaysNotFound(t *testing.T) {
	p := newPrivateRepo(t)
	number := p.openPull(hiddenBranch, "main", p.invited)
	id, who := p.outsider("b")
	p.ban(id)
	for path, method := range map[string]string{
		p.api("/pulls/%d/comments/1", number): http.MethodPatch, p.api("/pulls/%d/line_comments/1", number): http.MethodPatch,
		p.api("/pulls/%d/review_threads/1/resolve", number): http.MethodPost,
	} {
		hidden, missing := p.send(method, path, map[string]any{"body": "x"}, who), p.send(method, strings.Replace(path, "/pulls/1/", "/pulls/99/", 1), map[string]any{"body": "x"}, who)
		if hidden.Code != http.StatusNotFound || hidden.Body.String() != missing.Body.String() || hidden.Code != missing.Code {
			t.Errorf("%s: hidden %d %s, missing %d %s", path, hidden.Code, hidden.Body, missing.Code, missing.Body)
		}
	}
}

func TestBan_StopsLFSUploads(t *testing.T) {
	e := newLFSEnv(t, nil)
	content, oid := lfsContent(t)
	if err := store.NewRepoStore(e.db).AddPermission(context.Background(), e.pub.ID, e.readerID, string(model.RoleWriter)); err != nil {
		t.Fatal(err)
	}
	if code, _ := e.batch(t, "pub", basic(e.readerPAT), "upload", oid, len(content)); code != http.StatusOK {
		t.Fatalf("a writer's upload: %d", code)
	}
	if _, _, err := store.NewContributionStore(e.db).Ban(context.Background(), e.pub.ID, e.readerID, e.ownerID, false); err != nil {
		t.Fatal(err)
	}
	if code, _ := e.batch(t, "pub", basic(e.readerPAT), "upload", oid, len(content)); code != http.StatusForbidden {
		t.Errorf("a banned writer's upload: %d", code)
	}
	if code, _ := e.batch(t, "pub", basic(e.readerPAT), "download", oid, len(content)); code != http.StatusOK {
		t.Errorf("a banned writer's download: %d", code)
	}
}

func TestBan_StopsPackagePushes(t *testing.T) {
	e := newRegistryEnv(t, nil)
	if err := store.NewRepoStore(e.db).AddPermission(context.Background(), e.pubRepoID, e.strangerID, string(model.RoleWriter)); err != nil {
		t.Fatal(err)
	}
	granted := func(image string) string {
		return strings.Join(actionsFor(t, e.token(e.strangerPAT, "repository:"+image+":pull,push"), image), " ")
	}
	if got := granted(e.pubImage) + ", " + granted(e.newImage); !strings.Contains(got, "push") {
		t.Fatalf("a writer is granted %q", got)
	}
	if _, _, err := store.NewContributionStore(e.db).Ban(context.Background(), e.pubRepoID, e.strangerID, e.ownerID, false); err != nil {
		t.Fatal(err)
	}
	if got := granted(e.pubImage); got != "pull" {
		t.Errorf("a banned writer is granted %q on the repository's image", got)
	}
	if got := granted(e.newImage); got != "" {
		t.Errorf("a banned writer is granted %q on a new image", got)
	}
}
