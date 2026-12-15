package router_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestNotificationsPage_SearchAndFilters(t *testing.T) {
	e := newTransferEnv(t)
	me, actor := e.account(t), e.account(t)
	ctx := t.Context()
	suffix := testutil.UniqueSuffix(t)
	mkRepo := func(name string) (int64, string) {
		name += "_" + suffix
		r, err := e.svc.Repo.Create(ctx, me.id, me.name, name, "", false, service.RepoInitOptions{AddREADME: true})
		if err != nil {
			t.Fatal(err)
		}
		return r.ID, name
	}
	repoA, nameA := mkRepo("alpha")
	repoB, nameB := mkRepo("beta")
	add := func(repoID int64, repoName, title string, number int, typ string) {
		testutil.Exec(t, e.db, `INSERT INTO notifications (user_id, actor_id, actor_name, type, repo_id, repo_name, owner_name, subject_id, subject_url, subject_title, subject_kind)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, '/x', $9, 'issue')`, me.id, actor.id, actor.name, typ, repoID, repoName, me.name, number, title)
	}
	crash, login := "crash-"+suffix, "login-"+suffix
	add(repoA, nameA, crash, 1, "mention")
	add(repoB, nameB, login, 2, "issue_comment")

	get := func(query string) string {
		t.Helper()
		rr := serve(e.h, browserRequest(http.MethodGet, "/notifications"+query, me.session, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /notifications%s = %d", query, rr.Code)
		}
		return rr.Body.String()
	}
	has := func(body, s string) bool { return strings.Contains(body, s) }

	if b := get("?q=" + crash); !has(b, `aria-label="Select notification"`) || has(b, login) {
		t.Error("text search should keep only the matching thread")
	}
	if b := get("?repo=" + me.name + "/" + nameB); has(b, crash) || !has(b, login) {
		t.Error("repo filter should keep only that repository's thread")
	}
	if b := get("?reason=mention"); !has(b, crash) || has(b, login) {
		t.Error("reason filter should keep only mentions")
	}
	if b := get("?q=repo:" + me.name + "/" + nameA + "+reason:mention"); !has(b, crash) || has(b, login) {
		t.Error("qualifiers typed into the search should filter too")
	}
	if b := get("?q=" + crash + "&repo=" + me.name + "/" + nameB); has(b, `aria-label="Select notification"`) || !has(b, "No notifications match these filters.") {
		t.Error("text and repo together match nothing here, with the filtered empty state")
	}

	rr := serve(e.h, browserRequest(http.MethodGet, "/notifications?f=is:unread+repo:"+me.name+"/"+nameA+"&q=crash", me.session, nil))
	want := "/notifications?filter=unread&q=crash&repo=" + me.name + "%2F" + nameA
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != want {
		t.Errorf("the search form should redirect to %q, got %d %q", want, rr.Code, rr.Header().Get("Location"))
	}
}
