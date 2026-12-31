package router_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type feedEnv struct{ metaEnv }

func newFeedEnv(t *testing.T) feedEnv {
	t.Helper()
	e := feedEnv{newMetaEnv(t)}
	testutil.Exec(t, e.db, `INSERT INTO watches (user_id, repo_id, level) VALUES ($1, $2, 'watching')`, e.outsider.id, e.repoID)
	return e
}

func (e feedEnv) waitForEvents(t *testing.T, want int) {
	t.Helper()
	waitFor(t, "feed events", func() bool {
		return e.count(t, `SELECT COUNT(*) FROM events WHERE repo_id = $1`, e.repoID) == want
	})
}

func (e feedEnv) feedPages(actor metaUser) map[string]metaReq {
	return map[string]metaReq{
		"the actor's profile, signed out": {method: "GET", target: "/" + actor.name},
		"the feed of a watcher":           {method: "GET", target: "/activity", token: e.outsider.token},
		"the Watching filter":             {method: "GET", target: "/activity?filter=watching", token: e.outsider.token},
		"the actor's own activity":        {method: "GET", target: "/activity?filter=yours", token: actor.token},
	}
}

func (e feedEnv) wantOn(t *testing.T, pages map[string]metaReq, text string, want bool) {
	t.Helper()
	for name, page := range pages {
		rr := e.do(t, page)
		wantStatus(t, rr, http.StatusOK)
		if got := strings.Contains(rr.Body.String(), text); got != want {
			t.Errorf("%s: shows %q = %v, want %v", name, text, got, want)
		}
	}
}

func (e feedEnv) comment(t *testing.T, kind string, number int, by metaUser, body string) int64 {
	t.Helper()
	rr := e.do(t, metaReq{method: "POST", target: e.path("/%s/%d/comments", kind, number), token: by.token, json: fmt.Sprintf(`{"body":%q}`, body)})
	wantStatus(t, rr, http.StatusCreated)
	var c model.Comment
	if err := json.Unmarshal(rr.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func TestActivity_PrivateIssueShowsOnlyToItsReaders(t *testing.T) {
	e := newFeedEnv(t)
	rr := e.do(t, metaReq{method: "POST", target: e.path("/issues"), token: e.writer.token, json: `{"title":"quiet-title","visibility":"private"}`})
	wantStatus(t, rr, http.StatusCreated)
	var issue model.Issue
	if err := json.Unmarshal(rr.Body.Bytes(), &issue); err != nil {
		t.Fatal(err)
	}
	e.comment(t, "issues", issue.Number, e.writer, "quiet-comment")
	wantStatus(t, e.do(t, metaReq{method: "PATCH", target: e.path("/issues/%d", issue.Number), token: e.writer.token, json: `{"state":"closed"}`}), http.StatusOK)
	e.waitForEvents(t, 3)

	readers := map[string]metaReq{
		"the owner's feed":           {method: "GET", target: "/activity", token: e.owner.token},
		"the author's own activity":  {method: "GET", target: "/activity?filter=yours", token: e.writer.token},
		"the author's involved feed": {method: "GET", target: "/activity", token: e.writer.token},
	}
	others := e.feedPages(e.writer)
	delete(others, "the actor's own activity")
	others["a watcher's home page"] = metaReq{method: "GET", target: "/", token: e.outsider.token}
	for _, text := range []string{"quiet-title", "quiet-comment"} {
		e.wantOn(t, others, text, false)
		e.wantOn(t, readers, text, true)
	}

	for user, want := range map[metaUser]map[string]int{
		e.outsider: {"all": 0, "yours": 0, "watching": 0},
		e.owner:    {"all": 3, "yours": 0, "watching": 0},
		e.writer:   {"all": 3, "yours": 3, "watching": 0},
	} {
		counts, err := e.svc.Event.FeedCounts(context.Background(), int(user.id))
		if err != nil {
			t.Fatal(err)
		}
		for filter, n := range want {
			if counts[filter] != n {
				t.Errorf("%s: count of %q = %d, want %d", user.name, filter, counts[filter], n)
			}
		}
	}
}

func TestActivity_AssigneeWithoutWriteAccessDoesNotSeeAPrivateIssue(t *testing.T) {
	e := newFeedEnv(t)
	rr := e.do(t, metaReq{method: "POST", target: e.path("/issues"), token: e.writer.token, json: `{"title":"quiet-title","visibility":"private"}`})
	wantStatus(t, rr, http.StatusCreated)
	e.waitForEvents(t, 1)
	testutil.Exec(t, e.db, `INSERT INTO issue_assignees (issue_id, user_id) SELECT id, $2 FROM issues WHERE repo_id = $1 AND title = 'quiet-title'`, e.repoID, e.outsider.id)
	e.wantOn(t, map[string]metaReq{"the assignee's feed": {method: "GET", target: "/activity", token: e.outsider.token}}, "quiet-title", false)
}

func TestActivity_CommentFollowsItsEditsAndGoesWhenDeleted(t *testing.T) {
	testutil.Parallel(t)
	for _, kind := range []string{"issues", "pulls"} {
		for _, replied := range []bool{false, true} {
			if kind == "issues" && replied {
				continue
			}
			t.Run(fmt.Sprintf("%s, replied to: %v", kind, replied), func(t *testing.T) {
				e := newFeedEnv(t)
				id := e.comment(t, kind, 1, e.writer, "first-words")
				events := 1
				if replied {
					rr := e.do(t, metaReq{method: "POST", target: e.path("/pulls/1/comments"), token: e.owner.token,
						form: url.Values{"body": {"an answer"}, "parent_id": {fmt.Sprint(id)}}})
					wantStatus(t, rr, http.StatusSeeOther)
					events++
				}
				e.waitForEvents(t, events)
				pages := e.feedPages(e.writer)
				e.wantOn(t, pages, "first-words", true)

				one := e.path("/%s/1/comments/%d", kind, id)
				wantStatus(t, e.do(t, metaReq{method: "PATCH", target: one, token: e.writer.token, json: `{"body":"second-words"}`}), http.StatusOK)
				e.wantOn(t, pages, "first-words", false)
				e.wantOn(t, pages, "second-words", true)

				wantStatus(t, e.do(t, metaReq{method: "DELETE", target: one, token: e.writer.token}), http.StatusNoContent)
				e.wantOn(t, pages, "first-words", false)
				e.wantOn(t, pages, "second-words", false)
				counts, err := e.svc.Event.FeedCounts(context.Background(), int(e.writer.id))
				if err != nil || counts["yours"] != 0 {
					t.Errorf("own activity after the delete = %d, %v; want 0", counts["yours"], err)
				}
			})
		}
	}
}

func TestActivity_DeletedRepositoryLeavesTheFeedUntilRestored(t *testing.T) {
	e := newFeedEnv(t)
	e.comment(t, "issues", 1, e.writer, "first-words")
	e.waitForEvents(t, 1)
	pages := e.feedPages(e.writer)
	e.wantOn(t, pages, "first-words", true)
	testutil.Exec(t, e.db, `UPDATE repositories SET deleted_at = NOW() WHERE id = $1`, e.repoID)
	e.wantOn(t, pages, "first-words", false)
	testutil.Exec(t, e.db, `UPDATE repositories SET deleted_at = NULL WHERE id = $1`, e.repoID)
	e.wantOn(t, pages, "first-words", true)
}

func TestActivity_OwnActivityEndsWithAccessToAPrivateRepository(t *testing.T) {
	e := newFeedEnv(t)
	testutil.Exec(t, e.db, `UPDATE repositories SET private = TRUE WHERE id = $1`, e.repoID)
	e.comment(t, "issues", 1, e.writer, "first-words")
	e.waitForEvents(t, 1)
	own := map[string]metaReq{"the actor's own activity": {method: "GET", target: "/activity?filter=yours", token: e.writer.token}}
	e.wantOn(t, own, "first-words", true)
	testutil.Exec(t, e.db, `DELETE FROM permissions WHERE repo_id = $1 AND user_id = $2`, e.repoID, e.writer.id)
	e.wantOn(t, own, e.repoName, false)
}

func TestActivity_ShowsTheCurrentTitle(t *testing.T) {
	e := newFeedEnv(t)
	for table, event := range map[string]string{"issues": model.EventIssueOpened, "pull_requests": model.EventPROpened} {
		e.svc.Event.Record(context.Background(), e.writer.id, e.writer.name, &e.repoID, e.repoName, e.owner.name, event,
			map[string]any{"number": 1, "title": "first-title"})
		testutil.Exec(t, e.db, `UPDATE `+table+` SET title = $2 WHERE repo_id = $1`, e.repoID, "new-title-of-"+table)
	}
	pages := e.feedPages(e.writer)
	e.wantOn(t, pages, "first-title", false)
	e.wantOn(t, pages, "new-title-of-issues", true)
	e.wantOn(t, pages, "new-title-of-pull_requests", true)
}

func TestActivity_PullRequestMadePrivateLaterLeavesTheFeed(t *testing.T) {
	e := newFeedEnv(t)
	e.comment(t, "pulls", 1, e.writer, "first-words")
	e.svc.Event.Record(context.Background(), e.writer.id, e.writer.name, &e.repoID, e.repoName, e.owner.name, model.EventPROpened,
		map[string]any{"number": 1, "title": "p"})
	e.waitForEvents(t, 2)
	testutil.Exec(t, e.db, `WITH l AS (INSERT INTO invite_lists (repo_id) VALUES ($1) RETURNING id)
		UPDATE pull_requests SET title = 'later-title', head_list_id = l.id FROM l WHERE repo_id = $1`, e.repoID)
	pages := e.feedPages(e.writer)
	delete(pages, "the actor's own activity")
	for _, text := range []string{"first-words", "later-title"} {
		e.wantOn(t, pages, text, false)
	}
	counts, err := e.svc.Event.FeedCounts(context.Background(), int(e.outsider.id))
	if err != nil || counts["all"] != 0 || counts["watching"] != 0 {
		t.Errorf("counts = %v, %v; want none", counts, err)
	}
}
