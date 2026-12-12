package handler_test

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// protectHead adds a rule on pattern; with allowedUser > 0 only that user may push.
func protectHead(t *testing.T, db *sql.DB, repoID int64, pattern string, signed bool, allowedUser int64) {
	t.Helper()
	var ruleID int64
	if err := db.QueryRow(
		`INSERT INTO branch_protections (repo_id, pattern, block_force_push, restrict_pushes, require_signed_commits)
		 VALUES ($1, $2, FALSE, $3, $4) RETURNING id`, repoID, pattern, allowedUser > 0, signed,
	).Scan(&ruleID); err != nil {
		t.Fatal(err)
	}
	if allowedUser > 0 {
		testutil.Exec(t, db, `INSERT INTO branch_protection_allowances (protection_id, kind, user_id) VALUES ($1, 'push', $2)`, ruleID, allowedUser)
	}
}

func TestUpdatePullBranch_JudgedLikeAPushToTheHeadBranch(t *testing.T) {
	for _, tc := range []struct {
		name    string
		protect func(t *testing.T, db *sql.DB, f boxFixture)
		want    int
		msg     string
	}{
		{"push list excludes the user", func(t *testing.T, db *sql.DB, f boxFixture) {
			protectHead(t, db, f.id, "feature", false, f.owner.id)
		}, http.StatusUnprocessableEntity, "push allowlist"},
		{"unsigned base commit brought in", func(t *testing.T, db *sql.DB, f boxFixture) {
			protectHead(t, db, f.id, "feature", true, 0)
		}, http.StatusUnprocessableEntity, "not verified"},
		{"unprotected head", func(t *testing.T, db *sql.DB, f boxFixture) {
			protectHead(t, db, f.id, "release*", true, 0)
		}, http.StatusNoContent, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.OpenTestDB(t)
			f := newBoxFixture(t, db)
			tc.protect(t, db, f)
			rr := postHTMXForm(f.app, "/api/repos"+f.path+"/pulls/1/update-branch", f.writer.token, nil)
			if rr.Code != tc.want || !strings.Contains(rr.Body.String(), tc.msg) {
				t.Fatalf("update-branch = %d %.200s, want %d containing %q", rr.Code, rr.Body.String(), tc.want, tc.msg)
			}
			if tc.want != http.StatusNoContent {
				assertRef(t, f.raceRepo, "feature", f.featureTip)
			}
		})
	}
}

func TestApplySuggestion_JudgedLikeAPushToTheHeadBranch(t *testing.T) {
	for _, tc := range []struct {
		name   string
		signed bool
		allow  bool
		want   int
	}{
		{"push list excludes the user", false, true, http.StatusUnprocessableEntity},
		{"unsigned suggestion commit", true, false, http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.OpenTestDB(t)
			reposRoot := t.TempDir()
			api := newAPIRouterAt(t, db, reposRoot)
			r := seedRaceRepo(t, db, reposRoot)
			var allowed int64
			if tc.allow {
				allowed = testutil.SeedUser(t, db, testutil.UniqueSuffix(t))
			}
			protectHead(t, db, r.id, "feature", tc.signed, allowed)
			pullID := seedOpenPull(t, db, r.seededRepo)
			id := testutil.InsertLineComment(t, db, pullID, r.id, r.owner.id, r.owner.name, "f.txt", "right", 1, "try this", "uno")
			anchorThreadsToHead(t, db, r, pullID)

			path := "/api/repos" + r.path + "/pulls/1/line_comments/" + strconv.FormatInt(id, 10) + "/apply"
			rr := requestAPI(api, http.MethodPost, path, r.owner.token)
			if rr.Code != tc.want {
				t.Fatalf("apply = %d %.200s, want %d", rr.Code, rr.Body.String(), tc.want)
			}
			assertRef(t, r, "feature", r.featureTip)
		})
	}
}
