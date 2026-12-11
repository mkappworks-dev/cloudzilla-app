package handler_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type pendingFixture struct {
	repo           seededRepo
	author, writer signedInUser
	api            http.Handler
	commentID      int64
	threadID       int64
	base           string
}

// newPendingFixture has author hold one pending suggestion comment; writer has write access too.
func newPendingFixture(t *testing.T) pendingFixture {
	t.Helper()
	db := testutil.OpenTestDB(t)
	f := pendingFixture{api: newAPIRouter(t, db), repo: seedOwnedRepo(t, db, false)}
	seedOpenPull(t, db, f.repo)
	f.author, f.writer = seedSignedInUser(t, db), seedSignedInUser(t, db)
	for _, u := range []signedInUser{f.author, f.writer} {
		testutil.Exec(t, db, `INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'writer')`, f.repo.id, u.id)
	}
	c := postComment(t, f.api, f.repo, f.author.token, "{\"path\":\"a.txt\",\"line\":1,\"body\":\"```suggestion\\nx\\n```\",\"pending\":true}", http.StatusCreated)
	f.commentID, f.threadID = c.ID, c.ThreadID
	f.base = "/api/repos" + f.repo.path + "/pulls/1"
	return f
}

func listedIDs(t *testing.T, api http.Handler, path, token string) []int64 {
	t.Helper()
	rr := requestAPI(api, http.MethodGet, path, token)
	var got []struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatalf("list: %v %s", err, rr.Body.String())
	}
	ids := make([]int64, len(got))
	for i, c := range got {
		ids[i] = c.ID
	}
	return ids
}

func TestPendingComment_OnlyItsAuthorSeesIt(t *testing.T) {
	f := newPendingFixture(t)
	for name, token := range map[string]string{"writer": f.writer.token, "anonymous": ""} {
		if ids := listedIDs(t, f.api, f.base+"/line_comments", token); len(ids) != 0 {
			t.Errorf("%s list = %v; want no pending comment", name, ids)
		}
	}
	rr := requestAPI(f.api, http.MethodGet, f.base+"/line_comments", f.author.token)
	if !strings.Contains(rr.Body.String(), `"pending_review_id"`) {
		t.Errorf("author list lacks the pending mark: %s", rr.Body.String())
	}
	if ids := listedIDs(t, f.api, f.base+"/line_comments", f.author.token); len(ids) != 1 || ids[0] != f.commentID {
		t.Errorf("author list = %v; want their pending comment", ids)
	}
}

func TestPendingComment_EveryByIDEndpointIs404ForAnotherUser(t *testing.T) {
	f := newPendingFixture(t)
	cid, tid := strconv.FormatInt(f.commentID, 10), strconv.FormatInt(f.threadID, 10)
	for _, tc := range []struct{ name, method, path, body string }{
		{"edit", http.MethodPatch, "/line_comments/" + cid, `{"body":"hijacked"}`},
		{"delete", http.MethodDelete, "/line_comments/" + cid, ``},
		{"apply", http.MethodPost, "/line_comments/" + cid + "/apply", ``},
		{"batch apply", http.MethodPost, "/suggestions/apply", `{"ids":[` + cid + `]}`},
		{"reply", http.MethodPost, "/line_comments", `{"thread_id":` + tid + `,"body":"hi"}`},
		{"resolve", http.MethodPost, "/review_threads/" + tid + "/resolve", ``},
		{"unresolve", http.MethodPost, "/review_threads/" + tid + "/unresolve", ``},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := requestAPIBody(f.api, tc.method, f.base+tc.path, f.writer.token, tc.body)
			if rr.Code != http.StatusNotFound {
				t.Errorf("want 404, got %d %s", rr.Code, rr.Body.String())
			}
			missing := requestAPIBody(f.api, tc.method, f.base+strings.ReplaceAll(strings.ReplaceAll(tc.path, cid, "999999999"), tid, "999999999"), f.writer.token,
				strings.ReplaceAll(strings.ReplaceAll(tc.body, cid, "999999999"), tid, "999999999"))
			if missing.Code != rr.Code {
				t.Errorf("another user's pending comment answers %d, a missing one %d", rr.Code, missing.Code)
			}
		})
	}
	if ids := listedIDs(t, f.api, f.base+"/line_comments", f.author.token); len(ids) != 1 {
		t.Errorf("the pending comment must survive the attempts, got %v", ids)
	}
}

func TestPendingComment_AuthorCannotApplyOrResolveIt(t *testing.T) {
	f := newPendingFixture(t)
	cid, tid := strconv.FormatInt(f.commentID, 10), strconv.FormatInt(f.threadID, 10)
	if rr := requestAPI(f.api, http.MethodPost, f.base+"/line_comments/"+cid+"/apply", f.author.token); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("apply own pending suggestion: want 422, got %d %s", rr.Code, rr.Body.String())
	}
	if rr := requestAPIBody(f.api, http.MethodPost, f.base+"/suggestions/apply", f.author.token, `{"ids":[`+cid+`]}`); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("batch apply own pending suggestion: want 422, got %d %s", rr.Code, rr.Body.String())
	}
	if rr := requestAPI(f.api, http.MethodPost, f.base+"/review_threads/"+tid+"/resolve", f.author.token); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("resolve own pending thread: want 422, got %d %s", rr.Code, rr.Body.String())
	}
	if rr := requestAPIBody(f.api, http.MethodPatch, f.base+"/line_comments/"+cid, f.author.token, `{"body":"edited"}`); rr.Code != http.StatusOK {
		t.Errorf("edit own pending: want 200, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestPendingComment_ReaderCannotStartAReview(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	seedOpenPull(t, db, repo)
	reader := seedSignedInUser(t, db)
	postComment(t, api, repo, reader.token, `{"path":"a.txt","line":1,"body":"x","pending":true}`, http.StatusForbidden)
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pull_pending_reviews`).Scan(&n); err != nil || n != 0 {
		t.Errorf("pending reviews = %d, %v; want none", n, err)
	}
}

func TestPendingReview_DiscardThenSubmitPublishes(t *testing.T) {
	f := newPendingFixture(t)
	// Another user's discard leaves the author's review alone.
	if rr := requestAPI(f.api, http.MethodDelete, f.base+"/reviews/pending", f.writer.token); rr.Code != http.StatusNoContent {
		t.Errorf("discard with nothing pending: want 204, got %d", rr.Code)
	}
	if ids := listedIDs(t, f.api, f.base+"/line_comments", f.author.token); len(ids) != 1 {
		t.Fatalf("another user's discard removed the comment: %v", ids)
	}
	rr := requestAPIBody(f.api, http.MethodPost, f.base+"/reviews", f.author.token, `{"state":"commented","body":""}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("submit with pending comments and no summary: want 201, got %d %s", rr.Code, rr.Body.String())
	}
	if ids := listedIDs(t, f.api, f.base+"/line_comments", f.writer.token); len(ids) != 1 {
		t.Errorf("after submit the writer sees %v; want the published comment", ids)
	}
	f2 := fmt.Sprintf("%s/line_comments", f.base)
	postComment(t, f.api, f.repo, f.author.token, `{"path":"a.txt","line":2,"body":"again","pending":true}`, http.StatusCreated)
	if rr := requestAPI(f.api, http.MethodDelete, f.base+"/reviews/pending", f.author.token); rr.Code != http.StatusNoContent {
		t.Fatalf("discard: %d", rr.Code)
	}
	if ids := listedIDs(t, f.api, f2, f.author.token); len(ids) != 1 {
		t.Errorf("after discard the author sees %v; want only the published comment", ids)
	}
}

func hxLineComment(api http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	return rr
}

func TestPendingComment_HTMXRerendersTheReviewControlsButAPublishedOneDoesNot(t *testing.T) {
	f := newPendingFixture(t)
	path := f.base + "/line_comments"
	const partialButton = `<hx-partial hx-target="#files-review-button" hx-swap="outerHTML">`
	pending := hxLineComment(f.api, http.MethodPost, path, f.author.token, "path=a.txt&diff_side=right&line=1&body=held&pending=true")
	if body := pending.Body.String(); pending.Code != http.StatusOK || !strings.Contains(body, partialButton) || !strings.Contains(body, "Finish your review") {
		t.Errorf("pending create = %d; want the review button and dialog re-rendered:\n%s", pending.Code, body)
	}
	if pending.Header().Get("HX-Refresh") != "" {
		t.Error("pending create asks for a page reload")
	}
	published := hxLineComment(f.api, http.MethodPost, path, f.author.token, "path=a.txt&diff_side=right&line=1&body=now")
	if published.Code != http.StatusOK || strings.Contains(published.Body.String(), "files-review-button") {
		t.Errorf("published create = %d; want no review controls in the body", published.Code)
	}
	del := hxLineComment(f.api, http.MethodDelete, path+"/"+strconv.FormatInt(f.commentID, 10), f.author.token, ``)
	if !strings.Contains(del.Body.String(), partialButton) {
		t.Errorf("pending delete = %d; want the review controls re-rendered:\n%s", del.Code, del.Body.String())
	}
}
