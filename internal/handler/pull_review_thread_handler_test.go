package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type commentJSON struct {
	ID       int64  `json:"id"`
	ThreadID int64  `json:"thread_id"`
	Path     string `json:"path"`
	DiffSide string `json:"diff_side"`
	Line     int    `json:"line"`
}

func postComment(t *testing.T, api http.Handler, repo seededRepo, token, body string, want int) commentJSON {
	t.Helper()
	rr := requestAPIBody(api, http.MethodPost, "/api/v1/repos"+repo.path+"/pulls/1/line_comments", token, body)
	if rr.Code != want {
		t.Fatalf("post %s: want %d, got %d %s", body, want, rr.Code, rr.Body.String())
	}
	var c commentJSON
	_ = json.Unmarshal(rr.Body.Bytes(), &c)
	return c
}

func TestCreateLineComment_ReplyJoinsTheThreadAndKeepsItsPosition(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	seedOpenPull(t, db, repo)
	reader := seedSignedInUser(t, db)

	first := postComment(t, api, repo, reader.token, `{"path":"a.txt","line":4,"diff_side":"left","body":"why?"}`, http.StatusCreated)
	reply := postComment(t, api, repo, repo.owner.token, `{"thread_id":`+strconv.FormatInt(first.ThreadID, 10)+`,"path":"ignored","line":9,"body":"because"}`, http.StatusCreated)
	again := postComment(t, api, repo, reader.token, `{"path":"a.txt","line":4,"diff_side":"left","body":"second thread"}`, http.StatusCreated)

	if first.ThreadID == 0 || reply.ThreadID != first.ThreadID {
		t.Errorf("thread ids = %d, %d; want the reply in the first thread", first.ThreadID, reply.ThreadID)
	}
	if reply.Path != "a.txt" || reply.Line != 4 || reply.DiffSide != "left" {
		t.Errorf("reply position = %s:%d on %s, want the thread's a.txt:4 on left", reply.Path, reply.Line, reply.DiffSide)
	}
	if again.ThreadID == first.ThreadID {
		t.Error("a new comment on the same line must start its own thread")
	}

	rr := requestAPI(api, http.MethodGet, "/api/v1/repos"+repo.path+"/pulls/1/line_comments", "")
	var listed []commentJSON
	if err := json.Unmarshal(rr.Body.Bytes(), &listed); err != nil || len(listed) != 3 {
		t.Fatalf("list = %d comments, %v; want 3: %s", len(listed), err, rr.Body.String())
	}
	for _, c := range listed {
		if c.Path != "a.txt" || c.Line != 4 || c.DiffSide != "left" || c.ThreadID == 0 {
			t.Errorf("listed comment %+v lacks the thread's position or thread_id", c)
		}
	}
}

func TestCreateLineComment_ClosedOrMergedPullRequestIsUnprocessable(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	pullID := seedOpenPull(t, db, repo)
	open := postComment(t, api, repo, repo.owner.token, `{"path":"a.txt","line":1,"body":"nit"}`, http.StatusCreated)

	for _, state := range []string{"closed", "merged"} {
		testutil.Exec(t, db, `UPDATE pull_requests SET state = $2 WHERE id = $1`, pullID, state)
		postComment(t, api, repo, repo.owner.token, `{"path":"a.txt","line":1,"body":"late"}`, http.StatusUnprocessableEntity)
		postComment(t, api, repo, repo.owner.token, `{"thread_id":`+strconv.FormatInt(open.ThreadID, 10)+`,"body":"late reply"}`, http.StatusUnprocessableEntity)
	}
}

func TestResolveReviewThread_StarterAuthorAndWriterMayResolveAndUnresolve(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	pullID := seedOpenPull(t, db, repo)
	author := seedSignedInUser(t, db)
	testutil.Exec(t, db, `UPDATE pull_requests SET author_id = $2 WHERE id = $1`, pullID, author.id)
	starter, bystander := seedSignedInUser(t, db), seedSignedInUser(t, db)
	thread := postComment(t, api, repo, starter.token, `{"path":"a.txt","line":1,"body":"nit"}`, http.StatusCreated).ThreadID
	base := "/api/v1/repos" + repo.path + "/pulls/1/review_threads/" + strconv.FormatInt(thread, 10)

	if rr := requestAPI(api, http.MethodPost, base+"/resolve", bystander.token); rr.Code != http.StatusForbidden {
		t.Errorf("another reader resolving: want 403, got %d %s", rr.Code, rr.Body.String())
	}
	if rr := requestAPI(api, http.MethodPost, base+"/resolve", ""); rr.Code < 400 {
		t.Errorf("signed out: want an error, got %d", rr.Code)
	}
	for name, token := range map[string]string{"starter": starter.token, "author": author.token, "writer": repo.owner.token} {
		rr := requestAPI(api, http.MethodPost, base+"/resolve", token)
		var got struct {
			ResolvedByName string `json:"resolved_by_name"`
			ResolvedAt     string `json:"resolved_at"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &got); rr.Code != http.StatusOK || err != nil || got.ResolvedAt == "" {
			t.Errorf("%s resolve: got %d %s", name, rr.Code, rr.Body.String())
		}
		if rr := requestAPI(api, http.MethodPost, base+"/unresolve", token); rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "resolved_at") {
			t.Errorf("%s unresolve: got %d %s", name, rr.Code, rr.Body.String())
		}
	}
	if rr := requestAPI(api, http.MethodPost, base+"/unresolve", bystander.token); rr.Code != http.StatusForbidden {
		t.Errorf("another reader unresolving: want 403, got %d", rr.Code)
	}
}

func TestResolveReviewThread_WorksOnAClosedPullRequestButNotAcrossRepos(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	pullID := seedOpenPull(t, db, repo)
	other := seedOwnedRepo(t, db, false)
	seedOpenPull(t, db, other)
	thread := postComment(t, api, repo, repo.owner.token, `{"path":"a.txt","line":1,"body":"nit"}`, http.StatusCreated).ThreadID
	id := strconv.FormatInt(thread, 10)
	testutil.Exec(t, db, `UPDATE pull_requests SET state = 'merged' WHERE id = $1`, pullID)

	if rr := requestAPI(api, http.MethodPost, "/api/v1/repos"+repo.path+"/pulls/1/review_threads/"+id+"/resolve", repo.owner.token); rr.Code != http.StatusOK {
		t.Errorf("resolve on a merged pull request: want 200, got %d %s", rr.Code, rr.Body.String())
	}
	if rr := requestAPI(api, http.MethodPost, "/api/v1/repos"+other.path+"/pulls/1/review_threads/"+id+"/resolve", other.owner.token); rr.Code != http.StatusNotFound {
		t.Errorf("another repo's thread: want 404, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestDeleteLineComment_HTMXAnswersWithTheThreadOrNothingWhenItIsGone(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	seedOpenPull(t, db, repo)
	first := postComment(t, api, repo, repo.owner.token, `{"path":"a.txt","line":1,"body":"first"}`, http.StatusCreated)
	reply := postComment(t, api, repo, repo.owner.token, `{"thread_id":`+strconv.FormatInt(first.ThreadID, 10)+`,"body":"reply"}`, http.StatusCreated)

	del := func(id int64) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodDelete, "/api/v1/repos"+repo.path+"/pulls/1/line_comments/"+strconv.FormatInt(id, 10), nil)
		req.Header.Set("Authorization", "Bearer "+repo.owner.token)
		req.Header.Set("HX-Request", "true")
		rr := httptest.NewRecorder()
		api.ServeHTTP(rr, req)
		return rr
	}
	rr := del(first.ID)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "reply") || strings.Contains(rr.Body.String(), ">first<") {
		t.Errorf("deleting the first comment: want the thread with only the reply, got %d %s", rr.Code, rr.Body.String())
	}
	rr = del(reply.ID)
	if rr.Code != http.StatusOK || rr.Body.Len() != 0 {
		t.Errorf("deleting the last comment: want 200 and an empty body, got %d %q", rr.Code, rr.Body.String())
	}
}

func TestCreateLineComment_ReplyAndResolve(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	seedOpenPull(t, db, repo)
	starter, bystander := seedSignedInUser(t, db), seedSignedInUser(t, db)
	thread := postComment(t, api, repo, starter.token, `{"path":"a.txt","line":1,"body":"nit"}`, http.StatusCreated).ThreadID
	id := strconv.FormatInt(thread, 10)
	state := func() (comments int, resolved bool) {
		t.Helper()
		err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM pull_line_comments WHERE thread_id = t.id), resolved_at IS NOT NULL FROM pull_review_threads t WHERE id = $1`, thread).Scan(&comments, &resolved)
		if err != nil {
			t.Fatal(err)
		}
		return comments, resolved
	}

	postComment(t, api, repo, bystander.token, `{"thread_id":`+id+`,"body":"done","resolve":true}`, http.StatusForbidden)
	postComment(t, api, repo, repo.owner.token, `{"thread_id":`+id+`,"body":"done","resolve":true,"pending":true}`, http.StatusUnprocessableEntity)
	postComment(t, api, repo, repo.owner.token, `{"path":"a.txt","line":1,"body":"done","resolve":true}`, http.StatusUnprocessableEntity)
	if n, resolved := state(); n != 1 || resolved {
		t.Fatalf("refused requests left %d comments, resolved %v", n, resolved)
	}

	postComment(t, api, repo, starter.token, `{"thread_id":`+id+`,"body":"done","resolve":true}`, http.StatusCreated)
	if n, resolved := state(); n != 2 || !resolved {
		t.Errorf("%d comments, resolved %v; want 2, resolved", n, resolved)
	}
}
