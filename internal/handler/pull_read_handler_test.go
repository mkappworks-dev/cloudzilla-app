package handler_test

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPullReads_AnyReaderMarksOnlyWhatTheyCanSee(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	pullID := seedOpenPull(t, db, repo)
	reader := seedSignedInUser(t, db)
	var commentID int64
	if err := db.QueryRow(`INSERT INTO comments (repo_id, pull_id, author_id, body) VALUES ($1, $2, $3, 'c') RETURNING id`, repo.id, pullID, repo.owner.id).Scan(&commentID); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/repos" + repo.path + "/pulls/1"
	at := "?at=" + strconv.FormatInt(time.Now().UnixMicro(), 10)
	seen := "/comments/" + strconv.FormatInt(commentID, 10) + "/seen"

	for _, tc := range []struct {
		name, path, token string
		want              int
	}{
		{"visit", base + "/visit" + at, reader.token, http.StatusNoContent},
		{"comment", base + seen + at, reader.token, http.StatusNoContent},
		{"no time", base + seen, reader.token, http.StatusBadRequest},
		{"unknown comment", base + "/comments/0/seen" + at, reader.token, http.StatusNotFound},
		{"unknown thread", base + "/review_threads/0/seen" + at, reader.token, http.StatusNotFound},
		{"signed out", base + "/visit" + at, "not-a-session", http.StatusUnauthorized},
	} {
		if rr := hxRequest(api, http.MethodPost, tc.path, tc.token); rr.Code != tc.want {
			t.Errorf("%s: %d %s, want %d", tc.name, rr.Code, rr.Body.String(), tc.want)
		}
	}
	testutil.Exec(t, db, `UPDATE repositories SET private = true WHERE id = $1`, repo.id)
	if rr := hxRequest(api, http.MethodPost, base+seen+at, reader.token); rr.Code != http.StatusNotFound {
		t.Errorf("private repository: %d, want 404", rr.Code)
	}
}
