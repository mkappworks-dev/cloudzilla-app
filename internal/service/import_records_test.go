package service

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type obj = map[string]any

func day(n int) string { return fmt.Sprintf("2024-01-%02dT10:00:00Z", n%28) }

func ghUser(id int, login string) obj { return obj{"id": id, "login": login} }

func glUser(id int, login string) obj { return obj{"id": id, "username": login} }

const (
	ghRepo = "/api/v3/repos/octo/rocket"
	glRepo = "/api/v4/projects/octo%2Frocket"
)

func merged(objs ...obj) obj {
	out := obj{}
	for _, o := range objs {
		for k, v := range o {
			out[k] = v
		}
	}
	return out
}

func githubThings(t *testing.T) *testutil.FakeSource {
	t.Helper()
	src := fakeProject(t, model.ImportProviderGitHub, false)
	web := src.URL + "/octo/rocket"
	issue := func(n int, extra obj) obj {
		return merged(obj{
			"number": n, "title": fmt.Sprintf("Issue %d", n), "body": "", "state": "open", "user": ghUser(1, "octo-alice"),
			"created_at": day(n), "updated_at": day(n + 1), "html_url": fmt.Sprintf("%s/issues/%d", web, n),
		}, extra)
	}
	src.Set(ghRepo+"/labels", []obj{
		{"name": "bug", "color": "D73A4A", "description": "Broken"}, {"name": "odd", "color": "red;x:y"}, {"name": "docs", "color": "0075ca"},
	})
	src.Set(ghRepo+"/milestones", []obj{
		{"number": 4, "title": "v1", "description": "First", "state": "closed", "due_on": day(9), "created_at": day(1), "updated_at": day(8), "closed_at": day(8)},
		{"number": 6, "title": "v2", "state": "open", "created_at": day(2), "updated_at": day(2)},
	})
	src.Set(ghRepo+"/issues", []obj{
		issue(3, obj{
			"body":   "See #5, " + web + "/issues/5 and `" + web + "/issues/5`. Thanks @octo-bob",
			"labels": []obj{{"name": "bug"}, {"name": "docs"}}, "milestone": obj{"number": 4},
			"state": "closed", "state_reason": "not_planned", "closed_at": day(6), "closed_by": ghUser(2, "octo-bob"), "locked": true,
		}),
		issue(5, obj{"user": nil, "title": strings.Repeat("é", 200)}),
		issue(7, obj{"pull_request": obj{}}),
		issue(12, obj{"created_at": "2999-01-01T10:00:00Z"}),
		issue(42, obj{"created_at": "2024-01-20T10:00:00Z"}),
		issue(41, obj{"created_at": "2024-02-01T10:00:00Z", "updated_at": "2024-02-01T10:00:00Z"}),
	})
	src.Set("/api/v3/repos/octo/rocket/issues/comments", []obj{
		{"id": 101, "body": "Mine too", "user": ghUser(2, "octo-bob"), "created_at": day(4), "updated_at": day(5), "html_url": web + "/issues/3#issuecomment-101", "issue_url": src.URL + ghRepo + "/issues/3"},
		{"id": 102, "body": "On a pull request", "user": ghUser(2, "octo-bob"), "created_at": day(4), "html_url": web + "/pull/7#issuecomment-102", "issue_url": src.URL + ghRepo + "/issues/7"},
		{"id": 103, "body": "Again", "user": ghUser(1, "octo-alice"), "created_at": day(5), "updated_at": day(5), "html_url": web + "/issues/3#issuecomment-103", "issue_url": src.URL + ghRepo + "/issues/3"},
	})
	release := func(id int, tag string) obj {
		return obj{"id": id, "tag_name": tag, "draft": tag != "v1", "author": ghUser(1, "octo-alice"), "created_at": day(id), "published_at": day(id),
			"assets": []obj{{"id": 10 * id, "name": "a.txt"}, {"id": 10*id + 1, "name": "b.txt"}}}
	}
	src.Set(ghRepo+"/releases", []obj{release(1, "v1"), release(2, "v2"), release(3, "v3")})
	src.Handle(ghRepo+"/releases/assets/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(r.URL.Path)) }))
	src.Handle("/api/graphql", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"repository":{"pinnedIssues":{"nodes":[{"issue":{"number":5}}]}}}}`))
	}))
	return src
}

func gitlabThings(t *testing.T) *testutil.FakeSource {
	t.Helper()
	src := fakeProject(t, model.ImportProviderGitLab, false)
	web := src.URL + "/octo/rocket/-"
	issue := func(n int, extra obj) obj {
		return merged(obj{
			"iid": n, "title": fmt.Sprintf("Issue %d", n), "description": "", "state": "opened", "author": glUser(1, "octo-alice"),
			"created_at": day(n), "updated_at": day(n + 1), "web_url": fmt.Sprintf("%s/issues/%d", web, n),
		}, extra)
	}
	src.Set(glRepo+"/labels", []obj{{"name": "bug", "color": "#d73a4a"}, {"name": "docs", "color": "#0075ca"}})
	src.Set(glRepo+"/milestones", []obj{
		{"id": 900, "iid": 1, "group_id": 5, "title": "group", "state": "active", "created_at": day(1), "updated_at": day(1)},
		{"id": 901, "iid": 1, "project_id": 5, "title": "v1", "state": "closed", "due_date": "2024-01-09", "created_at": day(1), "updated_at": day(8)},
	})
	src.Set(glRepo+"/issues", []obj{
		issue(3, obj{
			"description": "Fixed by !41, " + web + "/merge_requests/41 and `!41`, not other/repo!41 or !99",
			"labels":      []string{"bug"}, "milestone": obj{"id": 900}, "state": "closed", "closed_at": day(6), "closed_by": glUser(2, "octo-bob"),
			"discussion_locked": true,
		}),
		issue(5, obj{"confidential": true}),
	})
	note := func(id int, body string, extra obj) obj {
		return merged(obj{"id": id, "body": body, "author": glUser(2, "octo-bob"), "created_at": day(4), "updated_at": day(4)}, extra)
	}
	src.Set(glRepo+"/issues/3/notes", []obj{
		note(201, "Mine too", nil), note(202, "changed the title", obj{"system": true}), note(203, "Between us", obj{"internal": true}),
	})
	src.Set(glRepo+"/issues/5/notes", []obj{note(204, "Quietly", nil)})
	return src
}

func (f *importFixture) start(t *testing.T, src *testutil.FakeSource, provider string, change func(*ImportRequest)) ImportJob {
	t.Helper()
	req := ImportRequest{CloneURL: src.URL + "/octo/rocket.git", AuthToken: "s3cret", Name: "rocket", Private: true, Provider: provider, Issues: true}
	if change != nil {
		change(&req)
	}
	job, err := f.imports.Start(context.Background(), f.userID, f.user, req)
	if err != nil {
		t.Fatal(err)
	}
	return job
}

func (f *importFixture) importAll(t *testing.T, src *testutil.FakeSource, provider string, change func(*ImportRequest)) int64 {
	t.Helper()
	got := f.finish(t, f.start(t, src, provider, change).ID)
	if got.Status != ImportDone {
		t.Fatalf("%s: %s", got.Status, got.Error)
	}
	return *got.RepoID
}

func rows(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	res, err := db.Query(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Close()
	columns, err := res.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for res.Next() {
		row, dest := make([]string, len(columns)), make([]any, len(columns))
		for i := range row {
			dest[i] = &row[i]
		}
		if err := res.Scan(dest...); err != nil {
			t.Fatal(err)
		}
		out = append(out, strings.Join(row, " | "))
	}
	if err := res.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func wantRows(t *testing.T, name string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %s\nwant %s", name, strings.Join(got, "\n     "), strings.Join(want, "\n     "))
	}
}

const (
	issueRows = `SELECT i.number, left(i.title, 30), i.state, COALESCE(i.close_reason, '-'), i.visibility, i.is_locked, i.is_pinned,
		to_char(i.created_at AT TIME ZONE 'UTC', 'MM-DD'), COALESCE(to_char(i.closed_at AT TIME ZONE 'UTC', 'MM-DD'), '-'), a.login, i.author_id = ghost_user_id(),
		COALESCE((SELECT string_agg(l.name, ',' ORDER BY l.name) FROM issue_labels il JOIN labels l ON l.id = il.label_id WHERE il.issue_id = i.id), '-'),
		COALESCE((SELECT title FROM milestones WHERE id = i.milestone_id), '-')
		FROM issues i JOIN imported_authors a ON a.id = i.imported_author_id WHERE i.repo_id = $1 ORDER BY i.number`
	commentRows = `SELECT i.number, c.body, c.author_name, to_char(c.created_at AT TIME ZONE 'UTC', 'MM-DD'), to_char(c.updated_at AT TIME ZONE 'UTC', 'MM-DD')
		FROM comments c JOIN issues i ON i.id = c.issue_id WHERE c.repo_id = $1 ORDER BY c.created_at, c.id`
	eventRows = `SELECT i.number, e.event_type, e.actor_name, COALESCE(e.reason, '-'), to_char(e.created_at AT TIME ZONE 'UTC', 'MM-DD')
		FROM issue_events e JOIN issues i ON i.id = e.issue_id WHERE i.repo_id = $1 ORDER BY i.number`
	milestoneRows = `SELECT number, title, state, COALESCE(to_char(due_date AT TIME ZONE 'UTC', 'MM-DD'), '-'), COALESCE(to_char(closed_at AT TIME ZONE 'UTC', 'MM-DD'), '-')
		FROM milestones WHERE repo_id = $1 ORDER BY number`
	itemRows = `SELECT kind, source_key, state, reason FROM import_items WHERE repo_id = $1 AND state <> 'done' ORDER BY kind, source_key`
)

func TestImport_IssuesFromGitHub(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := githubThings(t)
	host := strings.TrimPrefix(src.URL, "http://")
	repo := f.importAll(t, src, model.ImportProviderGitHub, nil)
	wantRows(t, "issues", rows(t, f.db, issueRows, repo),
		"3 | Issue 3 | closed | not_planned | public | true | false | 01-03 | 01-06 | octo-alice | true | bug,docs | v1",
		"5 | "+strings.Repeat("é", 30)+" | open | - | public | false | true | 01-05 | - | ghost | true | - | -",
		"41 | Issue 41 | open | - | public | false | false | 02-01 | - | octo-alice | true | - | -")
	wantRows(t, "comments", rows(t, f.db, commentRows, repo),
		"3 | Mine too | octo-bob@"+host+" | 01-04 | 01-05", "3 | Again | octo-alice@"+host+" | 01-05 | 01-05")
	wantRows(t, "events", rows(t, f.db, eventRows, repo), "3 | closed | octo-bob@"+host+" | not_planned | 01-06")
	wantRows(t, "milestones", rows(t, f.db, milestoneRows, repo), "4 | v1 | closed | 01-09 | 01-08", "6 | v2 | open | - | -")
	wantRows(t, "labels", rows(t, f.db, `SELECT name, color, description FROM labels WHERE repo_id = $1 ORDER BY name`, repo),
		"bug | #d73a4a | Broken", "docs | #0075ca | ", "odd | #e5e5e5 | ")
	wantRows(t, "bodies", rows(t, f.db, `SELECT body FROM issues WHERE repo_id = $1 AND number IN (3, 5) ORDER BY number`, repo),
		"See #5, [#5](/"+f.user+"/rocket/issues/5) and `"+src.URL+"/octo/rocket/issues/5`. Thanks @octo-bob",
		"\n\n[Shortened by the import. Read the original.](<"+src.URL+"/octo/rocket/issues/5>)")
	wantRows(t, "problems", rows(t, f.db, itemRows, repo), "issue | 42 | problem | Its number is higher than the highest one the source named at the start.")
}

func TestImport_IssuesFromGitLab(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := gitlabThings(t)
	host := strings.TrimPrefix(src.URL, "http://")
	repo := f.importAll(t, src, model.ImportProviderGitLab, func(r *ImportRequest) { r.Pulls = true })
	wantRows(t, "issues", rows(t, f.db, issueRows, repo),
		"3 | Issue 3 | closed | completed | public | true | false | 01-03 | 01-06 | octo-alice | true | bug | group",
		"5 | Issue 5 | open | - | private | false | false | 01-05 | - | octo-alice | true | - | -")
	wantRows(t, "comments", rows(t, f.db, commentRows, repo),
		"3 | Mine too | octo-bob@"+host+" | 01-04 | 01-04", "5 | Quietly | octo-bob@"+host+" | 01-04 | 01-04")
	wantRows(t, "milestones", rows(t, f.db, milestoneRows, repo), "1 | v1 | closed | 01-09 | 01-08", "2 | group | open | - | -")
	link := "[!41](/" + f.user + "/rocket/pulls/41)"
	wantRows(t, "body", rows(t, f.db, `SELECT body FROM issues WHERE repo_id = $1 AND number = 3`, repo),
		"Fixed by "+link+", "+link+" and `!41`, not other/repo!41 or !99")
	wantRows(t, "left out", rows(t, f.db, itemRows, repo), "comment | 203 | left_out | Internal notes have no place here.")
}

func TestImport_WhatTheTokenMayNotReadIsAProblem(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := githubThings(t)
	src.Before(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != ghRepo+"/issues/comments" {
			return false
		}
		w.WriteHeader(http.StatusForbidden)
		return true
	})
	repo := f.importAll(t, src, model.ImportProviderGitHub, nil)
	wantRows(t, "problems", rows(t, f.db, itemRows, repo), "comment | * | problem | GitHub refused to list them. Check what the token may read.",
		"issue | 42 | problem | Its number is higher than the highest one the source named at the start.")
}

func importedState(t *testing.T, f *importFixture, repo int64) []string {
	t.Helper()
	var out []string
	for _, q := range []string{issueRows, pullRows, commentRows, summaryRows, reviewRows, threadRows, releaseRows, eventRows, milestoneRows, discussionRows, replyRows, imageRows, packageFileRows, itemRows} {
		out = append(out, rows(t, f.db, q, repo)...)
	}
	return out
}

func TestImport_AStopAnywhereLeavesNoGapAndNoDuplicate(t *testing.T) {
	t.Parallel()
	pulls := func(provider string) func(*testing.T) *testutil.FakeSource {
		return func(t *testing.T) *testutil.FakeSource {
			src := newPullProject(t, provider)
			src.addTalk(t, provider)
			return src.FakeSource
		}
	}
	for name, things := range map[string]func(*testing.T) *testutil.FakeSource{
		"github": func(t *testing.T) *testutil.FakeSource { return newDiscussionProject(t).FakeSource }, "gitlab": gitlabThings, "github pulls": pulls("github"), "gitlab pulls": pulls("gitlab"),
	} {
		t.Run(name, func(t *testing.T) {
			provider, _, long := strings.Cut(name, " ")
			every := int64(3)
			if long {
				every = 11
			} else if provider == model.ImportProviderGitHub {
				every = 7
			}
			f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), localImports)
			src := things(t)
			var images *imageProject
			if name == "github" {
				images = newImageProject(t, f, src)
				images.things()
			}
			if name == "gitlab" {
				files := gitlabFileProject(t, src)
				files.pack("tool", "1.0", files.file("a.bin", day(4), nil), files.file("b.bin", day(3), nil), files.file("a.bin", day(3), nil))
				files.pack("tool", "2.0", files.file("c.bin", day(5), nil), files.file("d.bin", day(5), obj{"size": 1}))
				gitlabImageProject(t, src)
				src.Set(glRepo+"/packages", append(files.all, obj{"id": 9, "name": "lib", "package_type": "npm"}))
			}
			serveWiki(t, src, provider, map[string]string{"Home.md": "[[Set up!]]", "Set-up!.md": "x"})
			options := func(r *ImportRequest) {
				r.Pulls, r.Releases, r.Wiki, r.Discussions = true, true, true, provider == model.ImportProviderGitHub
				r.Packages = !long
			}
			want := importedState(t, f, f.importAll(t, src, provider, options))

			testutil.Exec(t, f.db, `DELETE FROM packages`)

			var requests, wikiStops, stops atomic.Int64
			var current atomic.Pointer[ImportService]
			src.Before(func(_ http.ResponseWriter, r *http.Request) bool {
				wiki := strings.Contains(r.URL.Path, ".wiki.git/") && wikiStops.Add(1) == 2
				if wiki || strings.HasPrefix(r.URL.Path, "/api/") && requests.Add(1) > 6 && requests.Load()%(every+stops.Load()/4) == 0 {
					stops.Add(1)
					current.Load().stop(errImportStopping)
				}
				return false
			})
			if images != nil {
				var layers atomic.Int64
				images.ghcr.before = func(w http.ResponseWriter, r *http.Request, content []byte) bool {
					switch layers.Add(1) % 6 {
					case 0:
						current.Load().stop(errImportStopping)
					case 3:
						w.Header().Set("Content-Length", strconv.Itoa(len(content)))
						_, _ = w.Write(content[:len(content)/2])
						current.Load().stop(errImportStopping)
						return true
					}
					return false
				}
			}
			current.Store(f.imports)
			job := f.start(t, src, provider, func(r *ImportRequest) { options(r); r.Name = "again" })
			restarts := 0
			for deadline := time.Now().Add(time.Minute); ; {
				f.stopWhenIdle(t)
				got, err := f.store.Get(context.Background(), job.ID)
				if err != nil {
					t.Fatal(err)
				}
				if got.Finished() || got.Status == ImportPaused {
					if got.Status != ImportDone {
						t.Fatalf("%s: %s", got.Status, got.Error)
					}
					if state := importedState(t, f, *got.RepoID); !slices.Equal(state, normalized(want, "/rocket/", "/again/")) {
						t.Errorf("after %d restarts:\n got %s\nwant %s", restarts, strings.Join(state, "\n     "), strings.Join(want, "\n     "))
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the import didn't end")
				}
				restarts++
				f.boot(t)
				current.Store(f.imports)
				f.imports.takeOver(context.Background())
			}
			if restarts < 2 {
				t.Errorf("only %d restarts", restarts)
			}
		})
	}
}

func normalized(in []string, from, to string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.ReplaceAll(s, from, to)
	}
	return out
}

func (f *importFixture) stopWhenIdle(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		f.imports.mu.Lock()
		n := len(f.imports.runs)
		f.imports.mu.Unlock()
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the worker didn't stop")
		}
	}
}

var importTables = []string{
	"imports", "import_items", "imported_authors", "repositories", "repo_secret_scans", "labels", "milestones", "issues", "issue_labels", "issue_events", "comments",
	"pull_requests", "pull_labels", "pull_events", "pull_reviews", "pull_review_threads", "pull_line_comments",
	"releases", "release_assets", "discussions", "discussion_replies", "discussion_labels",
	"packages", "package_blobs", "package_manifests", "package_manifest_blobs", "package_manifest_children", "package_tags", "registry_blobs",
}

func TestImport_HasNoSideEffects(t *testing.T) {
	f := newImportFixtureOn(t, testutil.OpenFreshTestDB(t), config.ImportConfig{AllowLocalNetworks: true, Timeout: time.Minute, MetadataTimeout: time.Hour})
	src := newDiscussionProject(t).FakeSource
	newImageProject(t, f, src).things()
	counts := func() []string {
		var out []string
		for _, table := range rows(t, f.db, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE' ORDER BY 1`) {
			if !slices.Contains(importTables, table) {
				out = append(out, table+": "+rows(t, f.db, `SELECT COUNT(*) FROM "`+table+`"`)[0])
			}
		}
		return out
	}
	watcher := testutil.SeedUser(t, f.db, "octo-bob")
	var before []string
	src.Before(func(_ http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == ghRepo+"/labels" && before == nil {
			testutil.Exec(t, f.db, `INSERT INTO watches (user_id, repo_id, level) SELECT $1, id, 'watching' FROM repositories WHERE name = 'rocket'`, watcher)
			testutil.Exec(t, f.db, `INSERT INTO webhooks (repo_id, url, secret, events, active) SELECT id, 'http://127.0.0.1:1/', 's', '*', TRUE FROM repositories WHERE name = 'rocket'`)
			before = counts()
		}
		return false
	})
	repo := f.importAll(t, src, model.ImportProviderGitHub, func(r *ImportRequest) { r.Pulls, r.Releases, r.Discussions, r.Packages = true, true, true, true })
	if n := len(rows(t, f.db, imageRows, repo)); n != 5 {
		t.Fatalf("%d image tags", n)
	}
	if n := len(rows(t, f.db, issueRows, repo)); n != 4 {
		t.Fatalf("%d issues", n)
	}
	if n := len(rows(t, f.db, discussionRows, repo)); n != 5 {
		t.Fatalf("%d discussions", n)
	}
	wantRows(t, "other tables", counts(), before...)
}

const aboutRow = `SELECT description, website, license, COALESCE((SELECT string_agg(t.name, ',' ORDER BY t.name) FROM repo_topics rt JOIN topics t ON t.id = rt.topic_id
	WHERE rt.repo_id = r.id), '-') FROM repositories r WHERE id = $1`

func TestImport_BringsTheAboutSection(t *testing.T) {
	github := func(t *testing.T) *testutil.FakeSource {
		src := fakeProject(t, model.ImportProviderGitHub, false)
		src.Set(ghRepo+"/releases", []obj{})
		src.Set(ghRepo, obj{"private": false, "description": " A  rocket\n", "homepage": "rocket.example.com", "license": obj{"spdx_id": "MIT"},
			"topics": []string{"space", "far-too-long-to-be-a-topic", "go"}})
		return src
	}
	onlyReleases := func(r *ImportRequest) { r.Issues, r.Releases = false, true }

	t.Run("GitHub", func(t *testing.T) {
		f, src := newImportFixture(t, localImports), github(t)
		repo := f.importAll(t, src, model.ImportProviderGitHub, onlyReleases)
		wantRows(t, "about", rows(t, f.db, aboutRow, repo), "A rocket | https://rocket.example.com | MIT | go,space")
	})
	t.Run("GitLab", func(t *testing.T) {
		f, src := newImportFixture(t, localImports), fakeProject(t, model.ImportProviderGitLab, false)
		src.Set(glRepo+"/releases", []obj{})
		src.Set(glRepo, obj{"visibility": "public", "description": "A rocket", "topics": []string{"Machine Learning"}})
		repo := f.importAll(t, src, model.ImportProviderGitLab, onlyReleases)
		wantRows(t, "about", rows(t, f.db, aboutRow, repo), "A rocket |  |  | machine-learning")
	})
	t.Run("a description typed here and a later retry", func(t *testing.T) {
		f, src := newImportFixture(t, localImports), github(t)
		src.Handle(ghRepo+"/releases", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
		job := f.finish(t, f.start(t, src, model.ImportProviderGitHub, func(r *ImportRequest) { onlyReleases(r); r.Description = "Mine" }).ID)
		wantRows(t, "about", rows(t, f.db, aboutRow, *job.RepoID), "Mine | https://rocket.example.com | MIT | go,space")
		testutil.Exec(t, f.db, `UPDATE repositories SET website = '' WHERE id = $1`, *job.RepoID)
		testutil.Exec(t, f.db, `DELETE FROM repo_topics WHERE repo_id = $1`, *job.RepoID)
		f.retry(t, job.ID, RetryRequest{AuthToken: "s3cret"})
		wantRows(t, "about after a retry", rows(t, f.db, aboutRow, *job.RepoID), "Mine |  | MIT | -")
	})
}

func TestImport_RecentListsWhatThePersonMayGoBackTo(t *testing.T) {
	f := newImportFixture(t, localImports)
	src := fakeProject(t, model.ImportProviderGitHub, false)
	src.Set(ghRepo+"/releases", []obj{})
	records := func(name string) func(*ImportRequest) {
		return func(r *ImportRequest) { r.Name, r.Issues, r.Releases = name, false, true }
	}
	f.importAll(t, src, model.ImportProviderGitHub, records("ended"))
	f.importAll(t, src, model.ImportProviderGitHub, records("old"))
	testutil.Exec(t, f.db, `UPDATE imports SET finished_at = NOW() - INTERVAL '8 days' WHERE user_id = $1 AND name = 'old'`, f.userID)
	src.Set(ghRepo, obj{"private": true})
	paused := func(name string) {
		f.finish(t, f.start(t, src, model.ImportProviderGitHub, func(r *ImportRequest) { records(name)(r); r.Private = false }).ID)
	}
	paused("again")
	paused("again")
	jobs, err := f.imports.Recent(context.Background(), f.userID)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, j := range jobs {
		got = append(got, j.Name+" "+string(j.Status))
	}
	wantRows(t, "recent", got, "again paused", "ended done")
	if jobs, err := f.imports.Recent(context.Background(), testutil.SeedUser(t, f.db, testutil.UniqueSuffix(t))); err != nil || len(jobs) != 0 {
		t.Errorf("someone else sees %d, %v", len(jobs), err)
	}
}
