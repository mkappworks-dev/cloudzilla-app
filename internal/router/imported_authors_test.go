package router_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const sourceHost = "code.example.test"

func (e metaEnv) seedImported(t *testing.T) (first, second int64) {
	t.Helper()
	scan := func(q string, args ...any) (id int64) {
		t.Helper()
		if err := e.db.QueryRow(q, args...).Scan(&id); err != nil {
			t.Fatalf("seed %s: %v", q, err)
		}
		return id
	}
	author := func(accountID, login string) int64 {
		return scan(`INSERT INTO imported_authors (repo_id, host, account_id, login) VALUES ($1, $2, $3, $4) RETURNING id`, e.repoID, sourceHost, accountID, login)
	}
	first, second = author("1", e.outsider.name), author("2", "octo-bob")
	name, other := e.outsider.name+"@"+sourceHost, "octo-bob@"+sourceHost

	issue := scan(`INSERT INTO issues (repo_id, number, author_id, imported_author_id, title, body, state, closed_at) VALUES ($1, 5, ghost_user_id(), $2, 'old issue', $3, 'closed', NOW()) RETURNING id`,
		e.repoID, first, "ask @"+e.outsider.name)
	for _, c := range []struct {
		id   int64
		name string
	}{{first, name}, {second, other}} {
		scan(`INSERT INTO comments (repo_id, issue_id, author_id, author_name, imported_author_id, body) VALUES ($1, $2, ghost_user_id(), $3, $4, 'x') RETURNING id`, e.repoID, issue, c.name, c.id)
	}
	scan(`INSERT INTO issue_events (issue_id, actor_id, actor_name, imported_author_id, event_type) VALUES ($1, ghost_user_id(), $2, $3, 'closed') RETURNING id`, issue, name, first)

	pull := scan(`INSERT INTO pull_requests (repo_id, number, author_id, imported_author_id, title, state, head_branch, base_branch) VALUES ($1, 6, ghost_user_id(), $2, 'old pull', 'open', 'main', 'main') RETURNING id`, e.repoID, first)
	review := scan(`INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, imported_author_id, state, submitted_at) VALUES ($1, $2, ghost_user_id(), $3, $4, 'approved', NOW()) RETURNING id`, pull, e.repoID, name, first)
	scan(`INSERT INTO comments (repo_id, pull_id, author_id, author_name, imported_author_id, body, review_id, review_state) VALUES ($1, $2, ghost_user_id(), $3, $4, 'fine', $5, 'approved') RETURNING id`, e.repoID, pull, name, first, review)
	thread := scan(`INSERT INTO pull_review_threads (pull_id, repo_id, path, diff_side, line, started_by_id, started_by_name, imported_author_id) VALUES ($1, $2, 'README.md', 'right', 1, ghost_user_id(), $3, $4) RETURNING id`, pull, e.repoID, name, first)
	for _, c := range []struct {
		id   int64
		name string
	}{{first, name}, {second, other}} {
		scan(`INSERT INTO pull_line_comments (pull_id, repo_id, author_id, author_name, imported_author_id, thread_id, body) VALUES ($1, $2, ghost_user_id(), $3, $4, $5, 'y') RETURNING id`, pull, e.repoID, c.name, c.id, thread)
	}
	scan(`INSERT INTO pull_events (pull_id, actor_id, actor_name, imported_author_id, event_type) VALUES ($1, ghost_user_id(), $2, $3, 'closed') RETURNING id`, pull, name, first)
	scan(`INSERT INTO releases (repo_id, tag_name, name, author_id, imported_author_id, published_at) VALUES ($1, 'v1', 'one', ghost_user_id(), $2, NOW()) RETURNING id`, e.repoID, first)
	discussion := scan(`INSERT INTO discussions (repo_id, category_id, number, title, body, author_id, author_name, imported_author_id)
		SELECT $1, id, 7, 'old discussion', 'x', ghost_user_id(), $2, $3 FROM discussion_categories WHERE name = 'Q&A' RETURNING id`, e.repoID, name, first)
	var parent any
	for _, c := range []struct {
		id   int64
		name string
	}{{first, name}, {second, other}} {
		parent = scan(`INSERT INTO discussion_replies (discussion_id, parent_id, reply_to_id, author_id, author_name, imported_author_id, body) VALUES ($1, $2, $2, ghost_user_id(), $3, $4, 'z') RETURNING id`, discussion, parent, c.name, c.id)
	}
	return first, second
}

func TestImportedAuthors_NeverPassForALocalAccount(t *testing.T) {
	e := newGitMetaEnv(t)
	first, _ := e.seedImported(t)
	testutil.Exec(t, e.db, `UPDATE users SET avatar_key = 'local-avatar-key' WHERE id = $1`, e.outsider.id)
	name := e.outsider.name
	shown := name + " (" + sourceHost + ")"
	for _, tc := range []struct{ path, want string }{
		{"/issues?state=closed", shown},
		{"/issues/5", "imported from " + sourceHost},
		{"/pulls", shown},
		{"/pulls/6", "imported from " + sourceHost},
		{"/pulls/6/conversation", "imported from " + sourceHost},
		{"/pulls/6/files", "imported from " + sourceHost},
		{"/pulls/6/commits", "imported from " + sourceHost},
		{"/pulls/6/checks", "imported from " + sourceHost},
		{"/discussions", shown},
		{"/discussions/7", "imported from " + sourceHost},
		{"/releases", "imported from " + sourceHost},
		{"/releases/tag/v1", "imported from " + sourceHost},
	} {
		rec := e.page(t, e.pagePath("%s", tc.path), e.owner.token, false)
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status %d", tc.path, rec.Code)
			continue
		}
		if !strings.Contains(body, tc.want) {
			t.Errorf("%s: no %q", tc.path, tc.want)
		}
		for _, bad := range []string{`href="/` + name + `"`, `href="/` + name + `@`, "local-avatar-key", "@" + name + "</a>", ">" + name + "@" + sourceHost} {
			if strings.Contains(body, bad) {
				i := strings.Index(body, bad)
				t.Errorf("%s: contains %q: %s", tc.path, bad, body[max(0, i-200):i+len(bad)])
			}
		}
	}

	byAuthor := func(author string) bool {
		return strings.Contains(e.page(t, e.pagePath("/issues?q=is%%3Aclosed+author%%3A%s", author), e.owner.token, false).Body.String(), "old issue")
	}
	if byAuthor(name) || !byAuthor("ghost") {
		t.Error("author: should find an unclaimed issue under ghost and never under the local namesake")
	}

	testutil.Exec(t, e.db, `UPDATE issues SET author_id = $2 WHERE imported_author_id = $1`, first, e.writer.id)
	body := e.page(t, e.pagePath("/issues/5"), e.owner.token, false).Body.String()
	for _, want := range []string{`href="/` + e.writer.name + `"`, "imported from " + sourceHost + " · " + name} {
		if !strings.Contains(body, want) {
			t.Errorf("claimed issue: no %q", want)
		}
	}
}

func TestImportedAuthors_JSONNamesTheSource(t *testing.T) {
	e := newGitMetaEnv(t)
	e.seedImported(t)
	want := fmt.Sprintf(`"imported_author":"%s@%s"`, e.outsider.name, sourceHost)
	for _, path := range []string{"/issues/5", "/pulls/6", "/pulls/6/reviews", "/pulls/6/line_comments", "/releases"} {
		rec := e.do(t, metaReq{method: "GET", target: e.path("%s", path), token: e.owner.token})
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
}

func TestImportedAuthors_AMatchedAccountIsNotAskedToReview(t *testing.T) {
	e := newGitMetaEnv(t)
	first, _ := e.seedImported(t)
	reviewable := func() bool {
		t.Helper()
		body := e.page(t, e.pagePath("/pulls/6"), e.writer.token, false).Body.String()
		return strings.Contains(body, "data-review ")
	}
	if !reviewable() {
		t.Fatal("a writer with no offer has no Review button")
	}
	testutil.Exec(t, e.db, `UPDATE imported_authors SET offered_to = $2 WHERE id = $1`, first, e.writer.id)
	for _, set := range []string{"dismissed_at = NULL", "dismissed_at = NOW()"} {
		testutil.Exec(t, e.db, `UPDATE imported_authors SET `+set+` WHERE id = $1`, first)
		if reviewable() {
			t.Errorf("%s: the account the author is matched to is offered a review", set)
		}
		rec := e.do(t, metaReq{method: "POST", target: e.path("/pulls/6/reviews"), token: e.writer.token, json: `{"state":"approved"}`})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: approve: %d %s", set, rec.Code, rec.Body)
		}
	}
	if body := e.do(t, metaReq{method: "GET", target: e.path("/pulls/6"), token: e.owner.token}).Body.String(); strings.Contains(body, "ImportedAccountID") || strings.Contains(body, "account_id") {
		t.Errorf("the pull request names the matched account: %s", body)
	}
}
