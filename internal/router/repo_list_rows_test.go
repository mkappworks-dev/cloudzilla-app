package router_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func listRow(t *testing.T, body, title string) string {
	t.Helper()
	i := strings.Index(body, ">"+title+"<")
	if i < 0 {
		t.Fatalf("no row %q", title)
	}
	start := strings.LastIndex(body[:i], "<li")
	return body[start : i+strings.Index(body[i:], "</li>")]
}

func TestRepoPulls_RowsShowOneStatusAndTheTabsDate(t *testing.T) {
	e := newTransferEnv(t)
	owner, reader, reviewer := e.account(t), e.account(t), e.account(t)
	repo, err := e.svc.Repo.Create(t.Context(), owner.id, owner.name, "cols_"+testutil.UniqueSuffix(t), "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	add := func(number int, title, state string, draft bool) int64 {
		t.Helper()
		var id int64
		if err := e.db.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, is_draft, head_branch, base_branch, created_at, merged_at, closed_at)
			VALUES ($1, $2, $3, $4, $5, $6, 'gone', 'main', '2020-01-01',
				CASE WHEN $5 = 'merged' THEN '2021-02-02'::timestamptz END, CASE WHEN $5 IN ('merged', 'closed') THEN '2022-03-03'::timestamptz END)
			RETURNING id`, repo.ID, number, owner.id, title, state, draft).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	review := func(pullID int64, state string) {
		t.Helper()
		testutil.Exec(t, e.db, `INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, state, submitted_at)
			VALUES ($1, $2, $3, $4, $5, now())`, pullID, repo.ID, reviewer.id, reviewer.name, state)
	}
	add(1, "waiting", "open", false)
	review(add(2, "blocked", "open", false), "changes_requested")
	review(add(3, "agreed", "open", false), "approved")
	review(add(4, "wip", "open", true), "approved")
	add(5, "landed", "merged", false)
	add(6, "dropped", "closed", false)

	get := func(session, query string) string {
		t.Helper()
		rr := serve(e.h, browserRequest(http.MethodGet, "/"+owner.name+"/"+repo.Name+"/pulls"+query, session, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("GET pulls%s = %d", query, rr.Code)
		}
		return rr.Body.String()
	}

	open := get(owner.session, "")
	statuses := []string{"Awaiting review", "Changes requested", "Approved", "Draft"}
	for i, title := range []string{"waiting", "blocked", "agreed", "wip"} {
		row := listRow(t, open, title)
		for j, status := range statuses {
			if strings.Contains(row, status) != (i == j) {
				t.Errorf("%s: status %q shown = %v, want only %q: %s", title, status, i != j, statuses[i], row)
			}
		}
		if !strings.Contains(row, "Jan 1, 2020") {
			t.Errorf("%s: an open row shows when it was opened: %s", title, row)
		}
	}
	if merged := get(owner.session, "?q=is:merged"); !strings.Contains(merged, ">Merged</span>") || !strings.Contains(listRow(t, merged, "landed"), "Feb 2, 2021") {
		t.Error("the Merged tab shows the merge date")
	}
	if closed := get(owner.session, "?q=is:closed"); !strings.Contains(closed, ">Closed</span>") || !strings.Contains(listRow(t, closed, "dropped"), "Mar 3, 2022") {
		t.Error("the Closed tab shows the close date")
	}
	if found := get(owner.session, "?q=wait"); !strings.Contains(found, ">waiting</mark>") {
		t.Error("matched search text is not marked")
	}

	if !strings.Contains(open, `name="ids"`) || !strings.Contains(open, "Select all pull requests on this page") {
		t.Error("a writer can select rows")
	}
	if body := get(reader.session, ""); strings.Contains(body, `name="ids"`) || strings.Contains(body, "Select all") || !strings.Contains(body, "<span>Reviewers</span>") {
		t.Error("a reader sees the headings and no checkboxes")
	}
}
