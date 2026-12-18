package handler_test

// Integration tests: every path that writes git content refuses an archived
// repo and a pull mirror. All tests require TEST_DATABASE_DSN and skip otherwise.

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const archivedJSON = `{"error":"repository is archived"}` + "\n"

// readOnlyKinds make a seeded repo read-only, each with its refusal message.
var readOnlyKinds = []struct {
	name, msg string
	apply     func(t *testing.T, db *sql.DB, repoID int64)
}{
	{"archived", "repository is archived", archiveRepo},
	{"mirror", "repository is a pull mirror", makeMirror},
}

func archiveRepo(t *testing.T, db *sql.DB, repoID int64) {
	t.Helper()
	testutil.Exec(t, db, `UPDATE repositories SET is_archived = true, archived_at = NOW() WHERE id = $1`, repoID)
}

func makeMirror(t *testing.T, db *sql.DB, repoID int64) {
	t.Helper()
	testutil.Exec(t, db, `INSERT INTO repo_mirrors (repo_id, remote_url, interval_seconds, next_sync_at)
		VALUES ($1, 'https://example.com/upstream.git', 3600, NOW() + interval '1 hour')`, repoID)
}

func TestReadOnlyRepo_ContentWrites_Refused(t *testing.T) {
	tests := []struct {
		name string
		json bool
		send func(t *testing.T, api http.Handler, r raceRepo, suggestionID int64) *httptest.ResponseRecorder
	}{
		{"create branch", true, func(t *testing.T, api http.Handler, r raceRepo, _ int64) *httptest.ResponseRecorder {
			return postForm(t, api, r.owner.token, "/api/repos"+r.path+"/branches", url.Values{"name": {"new"}})
		}},
		{"delete branch", true, func(t *testing.T, api http.Handler, r raceRepo, _ int64) *httptest.ResponseRecorder {
			return requestDeleteBranch(api, r.seededRepo, "feature", false)
		}},
		{"create tag", true, func(t *testing.T, api http.Handler, r raceRepo, _ int64) *httptest.ResponseRecorder {
			return postForm(t, api, r.owner.token, "/api/repos"+r.path+"/tags", url.Values{"name": {"v1"}})
		}},
		{"delete tag", true, func(t *testing.T, api http.Handler, r raceRepo, _ int64) *httptest.ResponseRecorder {
			return requestAPI(api, http.MethodDelete, "/api/repos"+r.path+"/tags?name=v0", r.owner.token)
		}},
		{"merge pull", true, func(t *testing.T, api http.Handler, r raceRepo, _ int64) *httptest.ResponseRecorder {
			return requestAPIBody(api, http.MethodPatch, "/api/repos"+r.path+"/pulls/1", r.owner.token,
				`{"state":"merged","merge_strategy":"merge"}`)
		}},
		{"apply suggestion", true, func(t *testing.T, api http.Handler, r raceRepo, id int64) *httptest.ResponseRecorder {
			return requestAPI(api, http.MethodPost,
				"/api/repos"+r.path+"/pulls/1/line_comments/"+strconv.FormatInt(id, 10)+"/apply", r.owner.token)
		}},
		{"create release", true, func(t *testing.T, api http.Handler, r raceRepo, _ int64) *httptest.ResponseRecorder {
			return requestAPIBody(api, http.MethodPost, "/api/repos"+r.path+"/releases", r.owner.token,
				`{"tag_name":"v2","name":"v2"}`)
		}},
		{"upload files", false, func(t *testing.T, api http.Handler, r raceRepo, _ int64) *httptest.ResponseRecorder {
			return postFiles(t, api, r.owner.token, r.path+"/upload/main", nil, upFile("x.txt", "", "x\n"))
		}},
		{"upload page", false, func(t *testing.T, api http.Handler, r raceRepo, _ int64) *httptest.ResponseRecorder {
			return requestAPI(api, http.MethodGet, r.path+"/upload/main", r.owner.token)
		}},
		{"change default branch", false, func(t *testing.T, api http.Handler, r raceRepo, _ int64) *httptest.ResponseRecorder {
			return postForm(t, api, r.owner.token, r.path+"/settings/general",
				url.Values{"description": {"d"}, "default_branch": {"feature"}})
		}},
	}
	for _, kind := range readOnlyKinds {
		for _, tt := range tests {
			t.Run(kind.name+"/"+tt.name, func(t *testing.T) {
				db := testutil.OpenTestDB(t)
				reposRoot := t.TempDir()
				api := newAPIRouterAt(t, db, reposRoot)
				r := seedRaceRepo(t, db, reposRoot)
				if err := r.git.Storer.SetReference(plumbing.NewHashReference(plumbing.NewTagReferenceName("v0"), r.mainTip)); err != nil {
					t.Fatalf("seed tag: %v", err)
				}
				pullID := seedOpenPull(t, db, r.seededRepo)
				suggestionID := testutil.InsertLineComment(t, db, pullID, r.id, r.owner.id, r.owner.name, "f.txt", "right", 1, "try this", "uno")
				kind.apply(t, db, r.id)
				before := allRefs(t, r)

				rr := tt.send(t, api, r, suggestionID)

				want := kind.msg + "\n"
				if tt.json {
					want = `{"error":"` + kind.msg + `"}` + "\n"
				}
				if rr.Code != http.StatusForbidden || rr.Body.String() != want {
					t.Errorf("want 403 %q, got %d %q", want, rr.Code, rr.Body.String())
				}
				after := allRefs(t, r)
				if len(after) != len(before) {
					t.Errorf("refs = %v, want %v", after, before)
				}
				for name, ref := range before {
					if after[name] != ref {
						t.Errorf("%s = %s, want %s", name, after[name], ref)
					}
				}
			})
		}
	}
}

// allRefs maps every ref, HEAD included, to its hash or symbolic target.
func allRefs(t *testing.T, r raceRepo) map[string]string {
	t.Helper()
	iter, err := r.git.Storer.IterReferences()
	if err != nil {
		t.Fatalf("iterate refs: %v", err)
	}
	refs := map[string]string{}
	_ = iter.ForEach(func(ref *plumbing.Reference) error {
		refs[ref.Name().String()] = ref.Strings()[1]
		return nil
	})
	head, err := r.git.Storer.Reference(plumbing.HEAD)
	if err != nil {
		t.Fatalf("read HEAD: %v", err)
	}
	refs["HEAD"] = head.Strings()[1]
	return refs
}

func TestArchivedRepo_ArmedAutoMerge_DoesNotMerge(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)
	pullID := seedOpenPull(t, db, r.seededRepo)
	author := seedSignedInUser(t, db)
	testutil.Exec(t, db, `UPDATE pull_requests SET author_id = $1 WHERE id = $2`, author.id, pullID)
	rr := requestAPIBody(api, http.MethodPatch, "/api/repos"+r.path+"/pulls/1", r.owner.token,
		`{"auto_merge":"enable","auto_merge_strategy":"merge"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("enable auto-merge: want 200, got %d %s", rr.Code, rr.Body.String())
	}
	testutil.Exec(t, db, `UPDATE repositories SET is_archived = true, archived_at = NOW() WHERE id = $1`, r.id)

	// An approval starts tryAutoMerge in a goroutine after the response.
	rr = requestAPIBody(api, http.MethodPost, "/api/repos"+r.path+"/pulls/1/reviews", r.owner.token, `{"state":"approved"}`)
	if rr.Code != http.StatusCreated && rr.Code != http.StatusOK {
		t.Fatalf("approve: got %d %s", rr.Code, rr.Body.String())
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if got := pullState(t, db, pullID); got != "open" {
			t.Fatalf("pull state = %q on an archived repo, want open", got)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := branchHash(t, r.git, "main"); got != r.mainTip {
		t.Errorf("main = %s, want it left at %s", got, r.mainTip)
	}
}

func TestArchivedRepo_EnableAutoMerge_Refused(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)
	seedOpenPull(t, db, r.seededRepo)
	testutil.Exec(t, db, `UPDATE repositories SET is_archived = true, archived_at = NOW() WHERE id = $1`, r.id)

	rr := requestAPIBody(api, http.MethodPatch, "/api/repos"+r.path+"/pulls/1", r.owner.token,
		`{"auto_merge":"enable","auto_merge_strategy":"merge"}`)

	if rr.Code != http.StatusForbidden || rr.Body.String() != archivedJSON {
		t.Errorf("want 403 %q, got %d %q", archivedJSON, rr.Code, rr.Body.String())
	}
}

func TestArchivedRepo_DescriptionStillEditable(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)
	testutil.Exec(t, db, `UPDATE repositories SET is_archived = true, archived_at = NOW() WHERE id = $1`, r.id)
	var branch string
	if err := db.QueryRow(`SELECT default_branch FROM repositories WHERE id = $1`, r.id).Scan(&branch); err != nil {
		t.Fatalf("read default branch: %v", err)
	}

	rr := postForm(t, api, r.owner.token, r.path+"/settings/general",
		url.Values{"description": {"kept for reference"}, "default_branch": {branch}})

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("want 303, got %d %q", rr.Code, rr.Body.String())
	}
	var desc string
	if err := db.QueryRow(`SELECT description FROM repositories WHERE id = $1`, r.id).Scan(&desc); err != nil {
		t.Fatalf("read description: %v", err)
	}
	if desc != "kept for reference" {
		t.Errorf("description = %q, want it saved", desc)
	}
}

func TestReadOnlyRepo_PagesHideContentWriteControls(t *testing.T) {
	for _, kind := range append([]struct {
		name, msg string
		apply     func(t *testing.T, db *sql.DB, repoID int64)
	}{{"active", "", nil}}, readOnlyKinds...) {
		archived := kind.apply != nil
		t.Run(kind.name, func(t *testing.T) {
			db := testutil.OpenTestDB(t)
			reposRoot := t.TempDir()
			api := newAPIRouterAt(t, db, reposRoot)
			r := seedRaceRepo(t, db, reposRoot)
			seedOpenPull(t, db, r.seededRepo)
			if archived {
				kind.apply(t, db, r.id)
			}
			controls := []struct{ page, marker string }{
				{"", `href="` + r.path + `/new/main"`},
				{"/refs", `aria-label="Delete branch feature"`},
				{"/refs", `hx-post="/api/repos` + r.path + `/branches"`},
				{"/refs", `hx-post="/api/repos` + r.path + `/tags"`},
				{"/releases", `href="` + r.path + `/releases/new"`},
				{"/pulls/1", `merge_strategy`},
			}
			for _, c := range controls {
				rr := requestAPI(api, http.MethodGet, r.path+c.page, r.owner.token)
				if rr.Code != http.StatusOK {
					t.Fatalf("GET %s: %d", c.page, rr.Code)
				}
				if got := strings.Contains(rr.Body.String(), c.marker); got == archived {
					t.Errorf("%s: shows %s = %v, want %v", c.page, c.marker, got, !archived)
				}
			}
			rr := requestAPI(api, http.MethodGet, r.path+"/settings", r.owner.token)
			tag := regexp.MustCompile(`<select[^>]*id="repo-default-branch"[^>]*>`).FindString(rr.Body.String())
			readOnly := regexp.MustCompile(` disabled[\s>/]`).MatchString(tag)
			if readOnly != archived {
				t.Errorf("default branch field readonly = %v, want %v", readOnly, archived)
			}
		})
	}
}
