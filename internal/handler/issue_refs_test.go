package handler_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestBodies_LinkIssueAndPullNumbers(t *testing.T) {
	db := testutil.OpenTestDB(t)
	api := newAPIRouter(t, db)
	repo := seedOwnedRepo(t, db, false)
	reader := seedSignedInUser(t, db)
	const body = "Closes #2, after #1. Not #99, nor `#2`. Hidden #3"
	testutil.Exec(t, db, `UPDATE repositories SET allow_discussions = TRUE WHERE id = $1`, repo.id)
	pullID := seedOpenPull(t, db, repo)
	testutil.Exec(t, db, `UPDATE pull_requests SET body = $2 WHERE id = $1`, pullID, body)
	testutil.Exec(t, db, `INSERT INTO issues (repo_id, number, author_id, title, body, visibility)
		VALUES ($1, 2, $2, 'bug', $3, 'public'), ($1, 3, $2, 'secret', '', 'private')`, repo.id, repo.owner.id, body)
	testutil.InsertLineComment(t, db, pullID, repo.id, repo.owner.id, repo.owner.name, "a.txt", "right", 1, "line: "+body, "")

	link := func(kind, n string) string {
		return `<a href="` + repo.path + "/" + kind + "/" + n + `">#` + n + `</a>`
	}
	public := "Closes " + link("issues", "2") + ", after " + link("pulls", "1") + ". Not #99, nor <code>#2</code>. Hidden "
	forReader, forOwner := public+"#3", public+link("issues", "3")

	apiBase, form := "/api/v1/repos"+repo.path, url.Values{"body": {body}, "title": {"bug"}}
	created := func(rr string) string {
		t.Helper()
		var out struct {
			ID     int64 `json:"id"`
			Number int   `json:"number"`
		}
		if err := json.Unmarshal([]byte(rr), &out); err != nil || out.ID == 0 {
			t.Fatalf("create: %v in %s", err, rr)
		}
		if out.Number != 0 {
			return strconv.Itoa(out.Number)
		}
		return strconv.FormatInt(out.ID, 10)
	}
	jsonBody, _ := json.Marshal(map[string]string{"body": body})
	issueComment := created(requestAPIBody(api, http.MethodPost, apiBase+"/issues/2/comments", repo.owner.token, string(jsonBody)).Body.String())
	pullComment := created(requestAPIBody(api, http.MethodPost, apiBase+"/pulls/1/comments", repo.owner.token, string(jsonBody)).Body.String())
	var category int64
	if err := db.QueryRow(`SELECT MIN(id) FROM discussion_categories`).Scan(&category); err != nil {
		t.Fatal(err)
	}
	discussionJSON, _ := json.Marshal(map[string]any{"category_id": category, "title": "t", "body": body})
	discussion := created(requestAPIBody(api, http.MethodPost, apiBase+"/discussions", repo.owner.token, string(discussionJSON)).Body.String())

	for _, tc := range []struct {
		name, method, path string
		form               url.Values
		want               int
	}{
		{"comment added to an issue", http.MethodPost, apiBase + "/issues/2/comments", form, 1},
		{"comment added to a pull request", http.MethodPost, apiBase + "/pulls/1/comments", form, 1},
		{"issue comment edited", http.MethodPatch, apiBase + "/issues/2/comments/" + issueComment, form, 1},
		{"pull request comment edited", http.MethodPatch, apiBase + "/pulls/1/comments/" + pullComment, form, 1},
		{"issue description edited", http.MethodPatch, apiBase + "/issues/2/body", form, 1},
		{"issue title and description edited", http.MethodPatch, apiBase + "/issues/2/edit", form, 1},
		{"issue description", http.MethodGet, apiBase + "/issues/2/body", nil, 1},
		{"line comment added", http.MethodPost, apiBase + "/pulls/1/line_comments",
			url.Values{"body": {body}, "path": {"a.txt"}, "line": {"1"}, "diff_side": {"right"}}, 1},
		{"discussion reply added", http.MethodPost, apiBase + "/discussions/" + discussion + "/replies", form, 1},
		{"issue page", http.MethodGet, repo.path + "/issues/2", nil, 3},
		{"pull request page", http.MethodGet, repo.path + "/pulls/1", nil, 1},
		{"pull request conversation", http.MethodGet, repo.path + "/pulls/1/conversation", nil, 4},
		{"discussion page", http.MethodGet, repo.path + "/discussions/" + discussion, nil, 2},
	} {
		rr := adminRequest(t, api, tc.method, tc.path, repo.owner.token, tc.form, "HX-Request", "true")
		if got := strings.Count(rr.Body.String(), forOwner); got != tc.want {
			t.Errorf("%s: %d bodies with every link, want %d (status %d)", tc.name, got, tc.want, rr.Code)
		}
	}
	for _, path := range []string{"/issues/2", "/pulls/1", "/pulls/1/conversation", "/discussions/" + discussion} {
		page := requestAPI(api, http.MethodGet, repo.path+path, reader.token).Body.String()
		if !strings.Contains(page, forReader) || strings.Contains(page, link("issues", "3")) {
			t.Errorf("%s: a reader must see #3 as plain text beside the links", path)
		}
	}
}
