package router_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func (p *privateRepo) auditAddress(action string) string {
	p.t.Helper()
	var ip string
	if err := p.db.QueryRow(`SELECT COALESCE(ip_address, '') FROM audit_log WHERE action = $1 AND target_id = $2 ORDER BY id DESC LIMIT 1`, action, p.repo.ID).Scan(&ip); err != nil {
		p.t.Fatalf("%s: %v", action, err)
	}
	return ip
}

func TestAuditAddress_IsRecordedForWhatAPersonDid(t *testing.T) {
	p := newPrivateRepo(t)
	outsiderID, _ := p.outsider("x")
	outsider := p.username(outsiderID)
	_, reader, _ := p.user("r", model.RoleReader)
	closed := p.openPull(hiddenBranch, "main", p.invited)
	p.want(p.send(http.MethodPatch, p.api("/pulls/%d", closed), map[string]any{"state": "closed"}, p.invited), http.StatusOK, "close")
	member := p.api("/invite-lists/%d/members/%s", p.list.ID, reader)
	settings := p.path + "/settings"
	posts := func(path string, form url.Values) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder { return p.post(path, form, p.owner) }
	}
	sends := func(method, path string, body any) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder { return p.send(method, path, body, p.owner) }
	}
	for _, step := range []struct {
		action string
		do     func() *httptest.ResponseRecorder
	}{
		{model.AuditActionContributionsUpdate, posts(settings+"/contributions", url.Values{"pull_requests": {"approved"}, "issues": {"writers"}, "discussions": {"writers"}, "comments": {"everyone"}, "deletion_requests": {"off"}})},
		{model.AuditActionContributionsBan, posts(settings+"/contributions/bans", url.Values{"username": {outsider}})},
		{model.AuditActionPrivateBranchInvite, sends(http.MethodPut, member, nil)},
		{model.AuditActionPrivateBranchUninvite, sends(http.MethodDelete, member, nil)},
		{model.AuditActionPullReveal, sends(http.MethodPost, p.api("/pulls/%d/reveal", closed), nil)},
		{model.AuditActionPrivateBranchMakeVisible, sends(http.MethodPost, p.api("/invite-lists/%d/make-visible", p.list.ID), nil)},
		{model.AuditActionPrivateBranchMakePrivate, sends(http.MethodPost, p.api("/branches/make-private?name=%s", hiddenBranch), nil)},
		{model.AuditActionPrivateBranchCreate, posts(p.api("/branches"), url.Values{"name": {"quiet"}, "private": {"true"}})},
		{model.AuditActionCISourceSharing, posts(settings+"/ci/sharing", url.Values{"share_ci_sources": {"on"}})},
		{model.AuditActionCIEnvironmentCreate, posts(settings+"/environments", url.Values{"name": {"production"}})},
	} {
		if rr := step.do(); rr.Code >= 400 {
			t.Errorf("%s: %d %s", step.action, rr.Code, rr.Body)
			continue
		}
		if got := p.auditAddress(step.action); got != "192.0.2.1" {
			t.Errorf("%s: address = %q, want the request's", step.action, got)
		}
	}
}

func TestAuditAddress_IsRecordedForAPushOverHTTP(t *testing.T) {
	p := newPrivateRepo(t)
	srv := httptest.NewServer(p.h)
	t.Cleanup(srv.Close)
	if err := p.svc.BranchProtection.Create(context.Background(), &model.BranchProtection{RepoID: p.repo.ID, Pattern: "main", RequirePullRequest: true, AllowAdminBypass: true}); err != nil {
		t.Fatal(err)
	}
	owner := p.clone(srv, p.repo.OwnerID)
	owner.commit("main", "origin/main", "a.txt")
	owner.git("push", "-q", "origin", "main")
	if got := p.auditAddress(model.AuditActionBranchProtectionBypass); got != "127.0.0.1" {
		t.Errorf("address = %q, want the client's", got)
	}
}
