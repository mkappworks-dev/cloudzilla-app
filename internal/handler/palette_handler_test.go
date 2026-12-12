package handler_test

// Integration tests for /search/palette and /search/palette/files; they require TEST_DATABASE_DSN and skip otherwise.

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func paletteGet(f codeSearchFixture, params url.Values, token string) (code int, cache, body string) {
	rr := requestAPI(f.app, http.MethodGet, "/search/palette?"+params.Encode(), token)
	return rr.Code, rr.Header().Get("Cache-Control"), rr.Body.String()
}

func TestPaletteResults_UnreadableScopeLooksLikeMissing(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := seedCodeSearchFixture(t, db)
	privateOwner, privateName := f.private.owner.name, f.private.name
	stranger := seedSignedInUser(t, db)

	for _, tok := range []struct{ name, token string }{{"anonymous", ""}, {"stranger", stranger.token}} {
		t.Run(tok.name, func(t *testing.T) {
			private := url.Values{"q": {"nee"}, "owner": {privateOwner}, "repo": {privateName}}
			missing := url.Values{"q": {"nee"}, "owner": {privateOwner}, "repo": {"norepo_" + testutil.UniqueSuffix(t)}}
			noOwner := url.Values{"q": {"nee"}, "owner": {"nobody_" + testutil.UniqueSuffix(t)}}
			repoOnly := url.Values{"q": {"nee"}, "repo": {privateName}}

			for name, p := range map[string]url.Values{"private": private, "missing": missing, "no owner": noOwner, "repo only": repoOnly} {
				code, cache, _ := paletteGet(f, p, tok.token)
				if code != http.StatusNotFound {
					t.Errorf("%s scope: want 404, got %d", name, code)
				}
				if cache != "private, no-store" {
					t.Errorf("%s scope: Cache-Control %q", name, cache)
				}
			}
			_, _, a := paletteGet(f, private, tok.token)
			_, _, b := paletteGet(f, missing, tok.token)
			if a != b {
				t.Errorf("a private scope must answer like a missing one:\n%q\n%q", a, b)
			}
		})
	}
}

func TestPaletteResults_PeopleRowsCarryNoEmail(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := seedCodeSearchFixture(t, db)
	user := seedSignedInUser(t, db)

	code, cache, body := paletteGet(f, url.Values{"q": {user.name[:len(user.name)-1]}, "mode": {"people"}}, "")
	if code != http.StatusOK {
		t.Fatalf("want 200, got %d", code)
	}
	if cache != "private, no-store" {
		t.Errorf("Cache-Control %q", cache)
	}
	assertContains(t, body, `data-title="`+user.name+`"`)
	if strings.Contains(body, "@") {
		t.Errorf("people rows must not carry an email address:\n%s", body)
	}
}

func TestPaletteResults_OneDigitNumberIsLookedUp(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := seedCodeSearchFixture(t, db)
	seedRepoIssue(t, db, f.public.id, f.public.owner.id, 2)

	code, _, body := paletteGet(f, url.Values{"q": {"#2"}, "mode": {"issues"}, "owner": {f.public.owner.name}, "repo": {f.public.name}}, "")
	if code != http.StatusOK {
		t.Fatalf("want 200, got %d", code)
	}
	assertContains(t, body, `data-hint="#2"`)
}

func TestPaletteResults_EmptyQueryInRepoListsOpenIssues(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := seedCodeSearchFixture(t, db)
	seedRepoIssue(t, db, f.public.id, f.public.owner.id, 3)
	closed := seedRepoIssue(t, db, f.public.id, f.public.owner.id, 4)
	if _, err := db.Exec(`UPDATE issues SET state = 'closed' WHERE id = $1`, closed); err != nil {
		t.Fatalf("close issue: %v", err)
	}
	inRepo := url.Values{"q": {""}, "owner": {f.public.owner.name}, "repo": {f.public.name}}

	for _, mode := range []string{"", "issues"} {
		inRepo.Set("mode", mode)
		code, _, body := paletteGet(f, inRepo, "")
		if code != http.StatusOK {
			t.Fatalf("mode %q: want 200, got %d", mode, code)
		}
		assertContains(t, body, `data-hint="#3"`)
		if strings.Contains(body, `data-hint="#4"`) {
			t.Errorf("mode %q: a closed issue is listed", mode)
		}
	}

	_, _, body := paletteGet(f, url.Values{"q": {""}, "owner": {f.public.owner.name}}, "")
	if strings.Contains(body, `data-hint="#3"`) {
		t.Errorf("an empty query outside a repository must list nothing:\n%s", body)
	}
}

func TestPaletteResults_PublicRepoScopeIsOK(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := seedCodeSearchFixture(t, db)

	code, _, _ := paletteGet(f, url.Values{"q": {"nee"}, "owner": {f.public.owner.name}, "repo": {f.public.name}}, "")
	if code != http.StatusOK {
		t.Errorf("want 200, got %d", code)
	}
}

type paletteFilesBody struct {
	Ref       string   `json:"ref"`
	Files     []string `json:"files"`
	Truncated bool     `json:"truncated"`
}

func paletteFilesGet(app http.Handler, owner, repo, token string) (int, string, string) {
	params := url.Values{"owner": {owner}, "repo": {repo}}
	rr := requestAPI(app, http.MethodGet, "/search/palette/files?"+params.Encode(), token)
	return rr.Code, rr.Header().Get("Cache-Control"), rr.Body.String()
}

func TestPaletteFiles_UnreadableOrMissingIs404(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := seedCodeSearchFixture(t, db)
	stranger := seedSignedInUser(t, db)

	for _, tok := range []struct{ name, token string }{{"anonymous", ""}, {"stranger", stranger.token}} {
		t.Run(tok.name, func(t *testing.T) {
			for name, c := range map[string][2]string{
				"private":   {f.private.owner.name, f.private.name},
				"missing":   {f.private.owner.name, "norepo_" + testutil.UniqueSuffix(t)},
				"no owner":  {"", f.private.name},
				"no repo":   {f.private.owner.name, ""},
				"no params": {"", ""},
			} {
				code, cache, _ := paletteFilesGet(f.app, c[0], c[1], tok.token)
				if code != http.StatusNotFound {
					t.Errorf("%s: want 404, got %d", name, code)
				}
				if cache != "private, no-store" {
					t.Errorf("%s: Cache-Control %q", name, cache)
				}
			}
		})
	}
}

func TestPaletteFiles_EmptyRepositoryIsAnEmptyList(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	app := newAPIRouterAt(t, db, reposRoot)
	r := seedOwnedRepo(t, db, false)
	if _, err := gogit.PlainInit(filepath.Join(reposRoot, r.owner.name, r.name+".git"), true); err != nil {
		t.Fatalf("init bare repo: %v", err)
	}

	code, cache, body := paletteFilesGet(app, r.owner.name, r.name, "")
	if code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", code, body)
	}
	if cache != "private, no-store" {
		t.Errorf("Cache-Control %q", cache)
	}
	var got paletteFilesBody
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	if got.Files == nil || len(got.Files) != 0 || got.Truncated {
		t.Errorf("want an empty, untruncated list, got %s", body)
	}
}

func TestPaletteFiles_ListsTheDefaultBranch(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	app := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)
	commitOnMain(t, reposRoot, r, "docs/guide.md", []byte("x\n"))
	token := r.owner.token

	code, cache, body := paletteFilesGet(app, r.owner.name, r.name, token)
	if code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", code, body)
	}
	if cache != "private, no-store" {
		t.Errorf("Cache-Control %q", cache)
	}
	var got paletteFilesBody
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	if got.Ref != "main" || got.Truncated {
		t.Errorf("ref %q truncated %v", got.Ref, got.Truncated)
	}
	have := strings.Join(got.Files, ",")
	for _, want := range []string{"a.txt", "m.txt", "docs/guide.md"} {
		if !strings.Contains(have, want) {
			t.Errorf("files %v lack %s", got.Files, want)
		}
	}
}

func TestPaletteResults_JSONFeedsTheEditor(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := seedCodeSearchFixture(t, db)
	user := seedSignedInUser(t, db)
	seedRepoIssue(t, db, f.public.id, f.public.owner.id, 3)

	var got struct {
		People []struct {
			Name string `json:"name"`
		} `json:"people"`
		Issues []struct {
			Number int    `json:"number"`
			Ref    string `json:"ref"`
		} `json:"issues"`
	}
	code, cache, body := paletteGet(f, url.Values{"format": {"json"}, "mode": {"people"}, "q": {user.name[:len(user.name)-1]}}, "")
	if code != http.StatusOK || cache != "private, no-store" {
		t.Fatalf("people: %d %q", code, cache)
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	found := false
	for _, p := range got.People {
		found = found || p.Name == user.name
	}
	if !found || strings.Contains(body, "@") {
		t.Errorf("people = %s, want %s and no email", body, user.name)
	}

	got.People, got.Issues = nil, nil
	_, _, body = paletteGet(f, url.Values{"format": {"json"}, "mode": {"issues"}, "q": {""}, "owner": {f.public.owner.name}, "repo": {f.public.name}}, "")
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	want := f.public.owner.name + "/" + f.public.name + "#3"
	if len(got.Issues) != 1 || got.Issues[0].Number != 3 || got.Issues[0].Ref != want {
		t.Errorf("issues = %s, want %s", body, want)
	}
}

func TestPaletteResults_JSONSuggestsTeamsToOrgMembers(t *testing.T) {
	db := testutil.OpenTestDB(t)
	f := seedCodeSearchFixture(t, db)
	member := seedSignedInUser(t, db)
	outsider := seedSignedInUser(t, db)

	org := "org" + testutil.UniqueSuffix(t)
	var orgID int64
	if err := db.QueryRow(`INSERT INTO organizations (name) VALUES ($1) RETURNING id`, org).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	testutil.DeleteOrgOnCleanup(t, db, orgID)
	testutil.Exec(t, db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'member')`, orgID, member.id)
	testutil.Exec(t, db, `UPDATE repositories SET org_id = $1, owner_id = NULL, owner_name = $2 WHERE id = $3`, orgID, org, f.public.id)
	testutil.Exec(t, db, `INSERT INTO teams (org_id, name, slug) VALUES ($1, 'Core Team', 'core-team'), ($1, 'Docs', 'docs')`, orgID)

	teams := func(token, mode, q string) []string {
		t.Helper()
		code, _, body := paletteGet(f, url.Values{"format": {"json"}, "mode": {mode}, "q": {q}, "owner": {org}, "repo": {f.public.name}}, token)
		if code != http.StatusOK {
			t.Fatalf("%s %q: %d %s", mode, q, code, body)
		}
		var got struct {
			Teams []struct {
				Name string `json:"name"`
			} `json:"teams"`
		}
		if err := json.Unmarshal([]byte(body), &got); err != nil {
			t.Fatalf("decode %q: %v", body, err)
		}
		var names []string
		for _, tm := range got.Teams {
			names = append(names, tm.Name)
		}
		return names
	}

	for _, tc := range []struct {
		name, token, mode, q string
		want                 []string
	}{
		{"slug", member.token, "people", "core", []string{org + "/core-team"}},
		{"display name", member.token, "people", "Doc", []string{org + "/docs"}},
		{"org prefix", member.token, "people", org[:4], []string{org + "/core-team", org + "/docs"}},
		{"org and team", member.token, "people", org + "/do", []string{org + "/docs"}},
		{"other org", member.token, "people", "zz/core", nil},
		{"issues mode", member.token, "issues", "core", nil},
		{"outsider", outsider.token, "people", "core", nil},
		{"anonymous", "", "people", "core", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := teams(tc.token, tc.mode, tc.q); strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Errorf("teams = %v, want %v", got, tc.want)
			}
		})
	}
}
