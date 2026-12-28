package router_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestWebhooks_PrivateIssueIsNeverSent(t *testing.T) {
	e := newGitMetaEnv(t)
	var orgID int64
	t.Cleanup(func() { testutil.Exec(t, e.db, `DELETE FROM repositories WHERE id = $1`, e.repoID) })
	if err := e.db.QueryRow(`INSERT INTO organizations (name, display_name) VALUES ($1, 'o') RETURNING id`, "org"+testutil.UniqueSuffix(t)).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'owner')`, orgID, e.owner.id)
	testutil.Exec(t, e.db, `UPDATE repositories SET org_id = $2, owner_id = NULL WHERE id = $1`, e.repoID, orgID)
	e.seedHook(t, "issues,issue_comment")
	testutil.Exec(t, e.db, `INSERT INTO webhooks (org_id, url, events) VALUES ($1, 'http://127.0.0.1:1/hook', 'issues,issue_comment')`, orgID)

	walk := func(visibility string) {
		title := visibility + "-title"
		rr := e.do(t, metaReq{method: "POST", target: e.path("/issues"), token: e.owner.token,
			json: fmt.Sprintf(`{"title":%q,"visibility":%q}`, title, visibility)})
		wantStatus(t, rr, http.StatusCreated)
		var issue model.Issue
		if err := json.Unmarshal(rr.Body.Bytes(), &issue); err != nil {
			t.Fatal(err)
		}
		wantStatus(t, e.do(t, metaReq{method: "POST", target: e.path("/issues/%d/comments", issue.Number), token: e.owner.token,
			json: fmt.Sprintf(`{"body":"%s-comment"}`, visibility)}), http.StatusCreated)
		for _, state := range []string{"closed", "open"} {
			wantStatus(t, e.do(t, metaReq{method: "PATCH", target: e.path("/issues/%d", issue.Number), token: e.owner.token,
				json: fmt.Sprintf(`{"state":%q}`, state)}), http.StatusOK)
		}
		wantStatus(t, e.do(t, metaReq{method: "POST", target: e.pagePath("/issues/new"), token: e.owner.token,
			form: url.Values{"title": {title + "-from-the-form"}, "visibility": {visibility}}}), http.StatusSeeOther)
	}
	sent := func(what string) int {
		return e.count(t, `SELECT COUNT(*) FROM webhook_deliveries d JOIN webhooks w ON w.id = d.webhook_id
			WHERE (w.repo_id = $1 OR w.org_id = $2) AND d.payload LIKE $3`, e.repoID, orgID, "%"+what+"%")
	}

	walk("private")
	walk("public")
	waitFor(t, "the public issues' deliveries to both hooks", func() bool { return sent("public-title") == 10 })
	time.Sleep(250 * time.Millisecond)
	if n := sent("private-"); n != 0 {
		t.Errorf("%d deliveries about a private issue, want 0", n)
	}
}

func TestWebhooks_StoredDeliveryOfSomethingPrivateIsNotSentAgain(t *testing.T) {
	e := newGitMetaEnv(t)
	hook := e.seedHook(t, "issues")
	org := "org" + testutil.UniqueSuffix(t)
	var orgID, orgHook int64
	if err := e.db.QueryRow(`INSERT INTO organizations (name, display_name) VALUES ($1, 'o') RETURNING id`, org).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.Exec(t, e.db, `DELETE FROM organizations WHERE id = $1`, orgID) })
	testutil.Exec(t, e.db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'owner')`, orgID, e.owner.id)
	if err := e.db.QueryRow(`INSERT INTO webhooks (org_id, url, events) VALUES ($1, 'http://127.0.0.1:1/hook', 'issues') RETURNING id`, orgID).Scan(&orgHook); err != nil {
		t.Fatal(err)
	}
	issueID, _ := e.seedIssue(t, "hush", "open")
	testutil.Exec(t, e.db, `UPDATE issues SET visibility = 'private' WHERE id = $1`, issueID)
	pullID, _ := e.seedPull(t, "hush", "open")
	testutil.Exec(t, e.db, `WITH l AS (INSERT INTO invite_lists (repo_id) VALUES ($1) RETURNING id)
		UPDATE pull_requests SET head_list_id = l.id FROM l WHERE pull_requests.id = $2`, e.repoID, pullID)
	stored := func(hook int64, subject string) int64 {
		t.Helper()
		var d int64
		if err := e.db.QueryRow(`INSERT INTO webhook_deliveries (webhook_id, event, payload, response_code) VALUES ($1, 'issues', $2, 200) RETURNING id`,
			hook, fmt.Sprintf(`{"action":"opened",%s}`, subject)).Scan(&d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	for name, subject := range map[string]string{
		"a private issue":             fmt.Sprintf(`"issue":{"id":%d}`, issueID),
		"an issue that is gone":       `"issue":{"id":999999999}`,
		"a private pull request":      fmt.Sprintf(`"pull_request":{"id":%d}`, pullID),
		"a pull request that is gone": `"pull_request":{"id":999999999}`,
	} {
		orgRR := e.do(t, metaReq{method: "POST", token: e.owner.token,
			target: fmt.Sprintf("/api/v1/orgs/%s/hooks/%d/redeliver?delivery_id=%d", org, orgHook, stored(orgHook, subject))})
		wantStatus(t, orgRR, http.StatusUnprocessableEntity)

		d := stored(hook, subject)
		rr := e.do(t, metaReq{method: "POST", target: e.path("/hooks/%d/redeliver?delivery_id=%d", hook, d), token: e.owner.token})
		wantStatus(t, rr, http.StatusUnprocessableEntity)
		if !strings.Contains(rr.Body.String(), "private or deleted") {
			t.Errorf("%s: body = %s", name, rr.Body)
		}
		if n := e.count(t, `SELECT attempt_count FROM webhook_deliveries WHERE id = $1`, d); n != 1 {
			t.Errorf("%s: %d attempts after the refusal, want the first one only", name, n)
		}

		testutil.Exec(t, e.db, `UPDATE webhook_deliveries SET next_retry_at = NOW() - INTERVAL '1 minute', attempt_count = 1 WHERE id = $1`, d)
		if err := e.svc.Webhook.RetryPending(t.Context()); err != nil {
			t.Fatal(err)
		}
		if n := e.count(t, `SELECT COUNT(*) FROM webhook_deliveries WHERE id = $1 AND attempt_count = 1 AND next_retry_at IS NULL`, d); n != 1 {
			t.Errorf("%s: the waiting retry was sent or kept", name)
		}
	}
}
