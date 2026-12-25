package handler_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestApplySuggestion_LeftSide_Unprocessable(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)
	suggestionID := testutil.InsertLineComment(t, db, seedOpenPull(t, db, r.seededRepo), r.id, r.owner.id, r.owner.name, "a.txt", "left", 1, "try this", "uno")

	path := "/api/v1/repos" + r.path + "/pulls/1/line_comments/" + strconv.FormatInt(suggestionID, 10) + "/apply"
	rr := requestAPI(api, http.MethodPost, path, r.owner.token)

	if want := `{"error":"only right-side suggestions can be applied"}` + "\n"; rr.Code != http.StatusUnprocessableEntity || rr.Body.String() != want {
		t.Errorf("want 422 %s, got %d %s", want, rr.Code, rr.Body.String())
	}
	if got := branchHash(t, r.git, "feature"); got != r.featureTip {
		t.Errorf("feature = %s, want it still at %s", got, r.featureTip)
	}
}

func anchorThreadsToHead(t *testing.T, db *sql.DB, r raceRepo, pullID int64) {
	t.Helper()
	commit, err := r.git.CommitObject(branchHash(t, r.git, "feature"))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query(`SELECT id, path FROM pull_review_threads WHERE pull_id = $1`, pullID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	blobs := map[int64]string{}
	for rows.Next() {
		var id int64
		var path string
		if err := rows.Scan(&id, &path); err != nil {
			t.Fatal(err)
		}
		f, err := commit.File(path)
		if err != nil {
			t.Fatal(err)
		}
		blobs[id] = f.Hash.String()
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for id, blob := range blobs {
		testutil.Exec(t, db, `UPDATE pull_review_threads SET anchor_blob = $2 WHERE id = $1`, id, blob)
	}
}

func TestCreateLineComment_DiffSideMustBeLeftOrRight(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	seedOpenPull(t, db, repo)
	create := func(diffSide string) *httptest.ResponseRecorder {
		return requestAPIBody(api, http.MethodPost, "/api/v1/repos"+repo.path+"/pulls/1/line_comments", repo.owner.token,
			`{"path":"a.txt","line":1,"diff_side":"`+diffSide+`","body":"note"}`)
	}

	if rr := create("left"); rr.Code != http.StatusCreated {
		t.Errorf("left: want 201, got %d %s", rr.Code, rr.Body.String())
	}
	rr := create("middle")
	if want := `{"error":"diff_side must be left or right"}` + "\n"; rr.Code != http.StatusUnprocessableEntity || rr.Body.String() != want {
		t.Errorf("middle: want 422 %s, got %d %s", want, rr.Code, rr.Body.String())
	}
}

func TestCreateLineComment_RefusesABlankBodyOrAMissingPosition(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	seedOpenPull(t, db, repo)
	for _, body := range []string{
		`{"path":"a.txt","line":1,"body":" \n"}`,
		`{"path":"a.txt","line":0,"body":"note"}`,
		`{"path":"a.txt","line":-1,"body":"note"}`,
		`{"path":"","line":1,"body":"note"}`,
		`{"path":"` + strings.Repeat("a", 5000) + `","line":1,"body":"note"}`,
	} {
		rr := requestAPIBody(api, http.MethodPost, "/api/v1/repos"+repo.path+"/pulls/1/line_comments", repo.owner.token, body)
		if rr.Code != http.StatusUnprocessableEntity {
			t.Errorf("%.60s = %d, want 422", body, rr.Code)
		}
	}
}

func TestApplySuggestion_RecordsWhoAppliedItAndRefusesASecondApply(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)
	pullID := seedOpenPull(t, db, r.seededRepo)
	suggestionID := testutil.InsertLineComment(t, db, pullID, r.id, r.owner.id, r.owner.name, "f.txt", "right", 1, "try this", "uno")
	anchorThreadsToHead(t, db, r, pullID)
	path := "/api/v1/repos" + r.path + "/pulls/1/line_comments/" + strconv.FormatInt(suggestionID, 10) + "/apply"

	if rr := requestAPI(api, http.MethodPost, path, r.owner.token); rr.Code != http.StatusNoContent {
		t.Fatalf("apply: want 204, got %d %s", rr.Code, rr.Body.String())
	}
	var sha, by string
	var at sql.NullTime
	if err := db.QueryRow(`SELECT applied_at, applied_sha, applied_by FROM pull_line_comments WHERE id=$1`, suggestionID).Scan(&at, &sha, &by); err != nil {
		t.Fatalf("read applied columns: %v", err)
	}
	if want := branchHash(t, r.git, "feature").String(); !at.Valid || sha != want || by != r.owner.name {
		t.Errorf("applied = (%v, %q, %q), want a time, the new feature tip %q and %q", at.Valid, sha, by, want, r.owner.name)
	}
	if rr := requestAPI(api, http.MethodPost, path, r.owner.token); rr.Code != http.StatusConflict {
		t.Errorf("second apply: want 409, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestApplySuggestionBatch_CommitsOnceAndMarksEveryCommentApplied(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)
	pullID := seedOpenPull(t, db, r.seededRepo)
	seed := func(path string, line int, text string) int64 {
		return testutil.InsertLineComment(t, db, pullID, r.id, r.owner.id, r.owner.name, path, "right", line, "try this", text)
	}
	first, second := seed("f.txt", 1, "uno"), seed("f.txt", 2, "dos")
	anchorThreadsToHead(t, db, r, pullID)
	url := "/api/v1/repos" + r.path + "/pulls/1/suggestions/apply"

	rr := requestAPIBody(api, http.MethodPost, url, r.owner.token, `{"ids":[`+strconv.FormatInt(first, 10)+`,`+strconv.FormatInt(second, 10)+`]}`)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("batch: want 204, got %d %s", rr.Code, rr.Body.String())
	}
	tip := branchHash(t, r.git, "feature")
	commit, err := r.git.CommitObject(tip)
	if err != nil || len(commit.ParentHashes) != 1 || commit.ParentHashes[0] != r.featureTip {
		t.Fatalf("want one commit on top of %s, got %v (%v)", r.featureTip, commit, err)
	}
	var applied int
	if err := db.QueryRow(`SELECT count(*) FROM pull_line_comments WHERE id IN ($1, $2) AND applied_sha = $3`, first, second, tip.String()).Scan(&applied); err != nil || applied != 2 {
		t.Errorf("want both comments marked applied in %s, got %d (%v)", tip, applied, err)
	}

	if rr := requestAPIBody(api, http.MethodPost, url, r.owner.token, `{"ids":[`+strconv.FormatInt(first, 10)+`]}`); rr.Code != http.StatusConflict {
		t.Errorf("re-applying: want 409, got %d %s", rr.Code, rr.Body.String())
	}
}

func TestApplySuggestionBatch_OverlapChangesNothing(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)
	pullID := seedOpenPull(t, db, r.seededRepo)
	var ids [2]int64
	for i, text := range []string{"uno", "eins"} {
		ids[i] = testutil.InsertLineComment(t, db, pullID, r.id, r.owner.id, r.owner.name, "f.txt", "right", 1, "try this", text)
	}
	anchorThreadsToHead(t, db, r, pullID)
	rr := requestAPIBody(api, http.MethodPost, "/api/v1/repos"+r.path+"/pulls/1/suggestions/apply", r.owner.token,
		`{"ids":[`+strconv.FormatInt(ids[0], 10)+`,`+strconv.FormatInt(ids[1], 10)+`]}`)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("want 422, got %d %s", rr.Code, rr.Body.String())
	}
	if got := branchHash(t, r.git, "feature"); got != r.featureTip {
		t.Errorf("feature = %s, want it left at %s", got, r.featureTip)
	}
}

func TestMergePull_UsesTheEditedCommitMessageAndRecordsTheCommitCount(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)
	pullID := seedOpenPull(t, db, r.seededRepo)

	rr := requestAPIBody(api, http.MethodPatch, "/api/v1/repos"+r.path+"/pulls/1", r.owner.token,
		`{"state":"merged","merge_strategy":"squash","merge_title":"  Tidy the fixtures ","merge_message":"Covers f.txt.\n"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("merge: want 200, got %d %s", rr.Code, rr.Body.String())
	}
	tip, err := r.git.CommitObject(branchHash(t, r.git, "main"))
	if err != nil {
		t.Fatalf("read main tip: %v", err)
	}
	if want := "Tidy the fixtures\n\nCovers f.txt."; tip.Message != want {
		t.Errorf("commit message = %q, want %q", tip.Message, want)
	}
	var detail string
	if err := db.QueryRow(`SELECT detail FROM pull_events WHERE pull_id=$1 AND event_type='merged'`, pullID).Scan(&detail); err != nil || detail != "1" {
		t.Errorf("merged event detail = %q (%v), want the 1 commit that merged", detail, err)
	}
}

func TestEditedSuggestionBodyRefreshesTheStoredSuggestion(t *testing.T) {
	db := testutil.OpenTestDB(t)
	r := seedRaceRepo(t, db, t.TempDir())
	id := testutil.InsertLineComment(t, db, seedOpenPull(t, db, r.seededRepo), r.id, r.owner.id, r.owner.name, "f.txt", "right", 1, "x", "old")
	svc := service.NewPullLineCommentService(store.NewPullLineCommentStore(db), store.NewPullReviewThreadStore(db), store.NewPullStore(db), store.NewRepoStore(db), nil)
	c, err := svc.Update(context.Background(), id, r.owner.id, "```suggestion\nnew\n```")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if !c.IsSuggestion || c.SuggestionBody != "new" {
		t.Errorf("after edit = (%v, %q), want the new suggestion", c.IsSuggestion, c.SuggestionBody)
	}
	c, err = svc.Update(context.Background(), id, r.owner.id, "never mind")
	if err != nil || c.IsSuggestion {
		t.Errorf("removing the block: suggestion=%v err=%v, want a plain comment", c != nil && c.IsSuggestion, err)
	}
}

func TestGetLineCommentForm_PostsTheSideItWasAskedFor(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	seedOpenPull(t, db, repo)
	form := func(query string) *httptest.ResponseRecorder {
		return requestAPI(api, http.MethodGet, "/api/v1/repos"+repo.path+"/pulls/1/line_comments/form?path=a.txt&line=4"+query, repo.owner.token)
	}

	for query, side := range map[string]string{"&side=left": "left", "&side=right": "right", "": "right"} {
		rr := form(query)
		if want := `name="diff_side" value="` + side + `"`; rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), want) {
			t.Errorf("%q: want 200 with %s, got %d %s", query, want, rr.Code, rr.Body.String())
		}
	}
	for _, query := range []string{"&side=middle", "&start_line=5", "&start_line=-1"} {
		if rr := form(query); rr.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d", query, rr.Code)
		}
	}
	if rr := form("&start_line=2"); !strings.Contains(rr.Body.String(), `name="start_line" value="2"`) || !strings.Contains(rr.Body.String(), "Commenting on lines 2 to 4") {
		t.Errorf("a range form = %d %s", rr.Code, rr.Body.String())
	}
}

func TestApplySuggestion_OutdatedOrStaleThreadIsRefusedAndCommitsNothing(t *testing.T) {
	for name, mark := range map[string]string{
		"outdated": `UPDATE pull_review_threads SET outdated_at = NOW() WHERE pull_id = $1`,
		"stale":    `UPDATE pull_review_threads SET anchor_blob = 'an-older-blob' WHERE pull_id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			db := testutil.OpenTestDB(t)
			reposRoot := t.TempDir()
			api := newAPIRouterAt(t, db, reposRoot)
			r := seedRaceRepo(t, db, reposRoot)
			pullID := seedOpenPull(t, db, r.seededRepo)
			id := testutil.InsertLineComment(t, db, pullID, r.id, r.owner.id, r.owner.name, "f.txt", "right", 1, "try this", "uno")
			anchorThreadsToHead(t, db, r, pullID)
			testutil.Exec(t, db, mark, pullID)
			ids := strconv.FormatInt(id, 10)

			single := requestAPI(api, http.MethodPost, "/api/v1/repos"+r.path+"/pulls/1/line_comments/"+ids+"/apply", r.owner.token)
			batch := requestAPIBody(api, http.MethodPost, "/api/v1/repos"+r.path+"/pulls/1/suggestions/apply", r.owner.token, `{"ids":[`+ids+`]}`)

			for what, rr := range map[string]*httptest.ResponseRecorder{"single": single, "batch": batch} {
				if rr.Code != http.StatusConflict {
					t.Errorf("%s: want 409, got %d %s", what, rr.Code, rr.Body.String())
				}
			}
			if got := branchHash(t, r.git, "feature"); got != r.featureTip {
				t.Errorf("feature = %s, want it left at %s", got, r.featureTip)
			}
		})
	}
}
