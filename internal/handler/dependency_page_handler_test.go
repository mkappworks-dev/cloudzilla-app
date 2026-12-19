package handler_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/golang-jwt/jwt/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/handler"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func dependencyPage(t *testing.T, h *handler.Handler, path, token string) string {
	t.Helper()
	r := chi.NewRouter()
	r.Get("/{owner}/{repo}/network/dependencies", h.PageDependencies)
	req := httptest.NewRequest(http.MethodGet, path+"/network/dependencies", nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	middleware.OptionalAuth(testJWTSecret, testCookieName, nil, nil)(r).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d\n%s", path, rr.Code, rr.Body.String())
	}
	return rr.Body.String()
}

// commitManifests writes files on main of the seeded repo's bare repository under reposRoot and returns the tip.
func commitManifests(t *testing.T, reposRoot string, repo seededRepo, files map[string]string) string {
	t.Helper()
	gitDir := filepath.Join(reposRoot, repo.owner.name, repo.name+".git")
	bare, err := gogit.PlainOpen(gitDir)
	if err != nil {
		if bare, err = gogit.PlainInit(gitDir, true); err != nil {
			t.Fatalf("init: %v", err)
		}
	}
	code := service.NewCodeService(config.GitConfig{ReposRoot: reposRoot})
	for path, content := range files {
		if _, err := code.CommitFile(t.Context(), repo.owner.name, repo.name, "main", path, []byte(content),
			service.GitAuthor{Name: "T", Email: "t@example.test"}, "add "+path); err != nil {
			t.Fatalf("commit %s: %v", path, err)
		}
	}
	ref, err := bare.Reference(plumbing.NewBranchReferenceName("main"), true)
	if err != nil {
		t.Fatalf("main: %v", err)
	}
	return ref.Hash().String()
}

func seedDependencyRow(t *testing.T, db *sql.DB, repoID int64, mgr, pkg, version string) {
	t.Helper()
	testutil.Exec(t, db, `INSERT INTO repo_dependencies (repo_id, package_mgr, package, version) VALUES ($1, $2, $3, $4)`,
		repoID, mgr, pkg, version)
}

func TestPageDependencies_ShowsTheRevisionItWasReadFrom(t *testing.T) {
	db := testutil.OpenTestDB(t)
	root := t.TempDir()
	repo := seedOwnedRepo(t, db, false)
	sha := commitManifests(t, root, repo, map[string]string{"go.mod": "module x\n\nrequire github.com/a/b v1.0.0\n"})
	// Rows with no scan predate the revision record: the page reads the repository again to learn it.
	seedDependencyRow(t, db, repo.id, "go", "github.com/a/b", "v0.9.0")

	body := dependencyPage(t, newPageHandlerAt(t, db, root), repo.path, "")

	assertContains(t, body, `href="`+repo.path+`/commit/`+sha+`"`)
	assertContains(t, body, ">"+sha[:7]+"</a> on <span class=\"font-mono\">main</span>")
	assertContains(t, body, "v1.0.0")
}

func TestPageDependencies_RevisionNotRecorded(t *testing.T) {
	db := testutil.OpenTestDB(t)
	repo := seedOwnedRepo(t, db, false)
	seedDependencyRow(t, db, repo.id, "npm", "left-pad", "1.3.0")

	body := dependencyPage(t, newPageHandler(t, db), repo.path, "")

	assertContains(t, body, "Revision not recorded")
	assertContains(t, body, "left-pad")
}

const advisoryManifests = "module x\n\nrequire (\n\tgithub.com/go-git/go-git/v5 v5.4.2\n\tgithub.com/go-chi/chi/v5 v5.1.0\n)\n"

func advisoryRepoFiles() map[string]string {
	return map[string]string{
		"go.mod":           advisoryManifests,
		"package.json":     `{"dependencies": {"lodash": "4.17.11", "tailwindcss": "^4.1.0"}}`,
		"requirements.txt": "jinja2==3.1.2\n",
	}
}

// advisoryPageHandler serves a fresh schema, so the instance-wide advisory feed it loads is seen by no other test.
func advisoryPageHandler(t *testing.T, db *sql.DB, root string, adv config.AdvisoriesConfig) *handler.Handler {
	t.Helper()
	cfg := &config.Config{
		Auth:       config.AuthConfig{JWTSecret: testJWTSecret, JWTExpiry: 24 * time.Hour, CookieName: testCookieName},
		Git:        config.GitConfig{ReposRoot: root},
		Advisories: adv,
	}
	return handler.New(service.New(store.New(db), cfg), cfg)
}

// parseManifests stores the repository's dependencies up front: fresh schemas reuse repository ids, which the page's
// process-wide lazy-parse throttle is keyed by.
func parseManifests(t *testing.T, db *sql.DB, root string, repo seededRepo) {
	t.Helper()
	svc := service.NewDependencyService(store.NewDependencyStore(db), service.NewCodeService(config.GitConfig{ReposRoot: root}))
	r := &model.Repository{ID: repo.id, OwnerName: repo.owner.name, Name: repo.name, DefaultBranch: "main"}
	if err := svc.ParseAndStore(context.Background(), r); err != nil {
		t.Fatalf("parse: %v", err)
	}
}

func syncFixtures(t *testing.T, db *sql.DB, names ...string) {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join("..", "service", "testdata", "osv", n))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, n), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.NewAdvisoryService(store.NewAdvisoryStore(db)).Sync(context.Background(), dir); err != nil {
		t.Fatalf("sync: %v", err)
	}
}

func superadminJWT(t *testing.T, id int64, name string) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": float64(id), "username": name, "is_superadmin": true, "exp": float64(time.Now().Add(time.Hour).Unix()),
	})
	s, err := tok.SignedString([]byte(testJWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

var linksOn = config.AdvisoriesConfig{ExternalLinks: true, StaleAfter: 720 * time.Hour}

func TestPageDependencies_AdvisoryFlagsAndFilter(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	root := t.TempDir()
	repo := seedOwnedRepo(t, db, false)
	commitManifests(t, root, repo, advisoryRepoFiles())
	parseManifests(t, db, root, repo)
	syncFixtures(t, db, "go.json", "npm.json")
	h := advisoryPageHandler(t, db, root, linksOn)

	body := dependencyPage(t, h, repo.path, "")
	for _, want := range []string{
		">2 vulnerable dependencies</span>",
		">2 advisories · 2 critical</span>",
		`>Advisories</th>`,
		">1 · critical</span>",
		"Fix: v5.11.0",
		"Fix: 4.17.12",
		`href="https://osv.dev/vulnerability/GHSA-449p-3h89-pw88"`,
		"Affected: <span class=\"font-mono\">&lt; v5.11.0</span>",
		">No known advisories</span>",
		`title="The version is a range">Not checked</span>`,
		`title="No PyPI advisory feed is loaded">Not checked: no PyPI feed</span>`,
		`href="https://pkg.go.dev/github.com/go-git/go-git/v5"`,
		`href="` + repo.path + `/network/dependencies?show=vulnerable"`,
	} {
		assertContains(t, body, want)
	}
	if strings.Contains(body, "notice-no-feed") || strings.Contains(body, "notice-stale") {
		t.Error("a fresh feed shows no notice")
	}

	vuln := dependencyPageQuery(t, h, repo.path, "show=vulnerable", "")
	for _, want := range []string{"github.com/go-git/go-git/v5", "lodash", ">All dependencies</a>", ">2 vulnerable dependencies</span>"} {
		assertContains(t, vuln, want)
	}
	for _, gone := range []string{"github.com/go-chi/chi/v5", "tailwindcss", "jinja2", `id="dep-pip"`} {
		if strings.Contains(vuln, gone) {
			t.Errorf("?show=vulnerable keeps %s", gone)
		}
	}
}

func TestPageDependencies_VulnerableFilterEmpty(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	root := t.TempDir()
	repo := seedOwnedRepo(t, db, false)
	commitManifests(t, root, repo, map[string]string{"package.json": `{"dependencies": {"lodash": "4.17.21", "left-pad": "^1.3.0"}}`})
	parseManifests(t, db, root, repo)
	syncFixtures(t, db, "npm.json")

	body := dependencyPageQuery(t, advisoryPageHandler(t, db, root, linksOn), repo.path, "show=vulnerable", "")
	assertContains(t, body, "No vulnerable dependencies in the checked versions. 1 dependency was not checked.")
	assertContains(t, body, ">0 vulnerable dependencies</span>")
}

func TestPageDependencies_ExternalLinksOff(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	root := t.TempDir()
	repo := seedOwnedRepo(t, db, false)
	commitManifests(t, root, repo, advisoryRepoFiles())
	parseManifests(t, db, root, repo)
	syncFixtures(t, db, "go.json", "npm.json")

	body := dependencyPage(t, advisoryPageHandler(t, db, root, config.AdvisoriesConfig{StaleAfter: 720 * time.Hour}), repo.path, "")
	assertContains(t, body, `<span class="font-mono">GHSA-449p-3h89-pw88</span>`)
	for _, gone := range []string{"osv.dev", "pkg.go.dev", "npmjs.com", `rel="noopener noreferrer"`} {
		if strings.Contains(body, gone) {
			t.Errorf("external_links off still renders %s", gone)
		}
	}
}

func TestPageDependencies_FeedNotices(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	root := t.TempDir()
	repo := seedOwnedRepo(t, db, false)
	commitManifests(t, root, repo, advisoryRepoFiles())
	parseManifests(t, db, root, repo)
	h := advisoryPageHandler(t, db, root, linksOn)

	reader := dependencyPage(t, h, repo.path, "")
	assertContains(t, reader, "Advisory data is not set up on this server, so dependencies are not checked for vulnerabilities.")
	for _, gone := range []string{">Advisories</th>", `id="deps-summary"`, "cz-admin advisories sync"} {
		if strings.Contains(reader, gone) {
			t.Errorf("no feed: page still shows %s", gone)
		}
	}
	admin := dependencyPage(t, h, repo.path, superadminJWT(t, repo.owner.id, repo.owner.name))
	assertContains(t, admin, "Site admins only: run <code class=\"font-mono text-foreground\">cz-admin advisories sync --from &lt;path&gt;</code> on the server to load a feed.")

	syncFixtures(t, db, "go.json")
	testutil.Exec(t, db, `UPDATE advisory_feeds SET synced_at = NOW() - INTERVAL '60 days'`)
	stale := dependencyPage(t, h, repo.path, "")
	assertContains(t, stale, `id="notice-stale"`)
	assertContains(t, stale, "more than 30 days ago. New advisories may be missing.")
	assertContains(t, stale, "Not checked: no npm feed")
}

func TestPageDependencies_NoDependenciesUnchanged(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	root := t.TempDir()
	repo := seedOwnedRepo(t, db, false)
	commitManifests(t, root, repo, map[string]string{"README.md": "hi\n"})
	parseManifests(t, db, root, repo)
	syncFixtures(t, db, "go.json")

	body := dependencyPage(t, advisoryPageHandler(t, db, root, linksOn), repo.path, "")
	assertContains(t, body, "No dependencies found")
	for _, gone := range []string{"deps-summary", "deps-revision", "notice-", "Vulnerable only"} {
		if strings.Contains(body, gone) {
			t.Errorf("a repository with no dependencies shows %s", gone)
		}
	}
}

func dependencyPageQuery(t *testing.T, h *handler.Handler, path, query, token string) string {
	t.Helper()
	r := chi.NewRouter()
	r.Get("/{owner}/{repo}/network/dependencies", h.PageDependencies)
	req := httptest.NewRequest(http.MethodGet, path+"/network/dependencies?"+query, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rr := httptest.NewRecorder()
	middleware.OptionalAuth(testJWTSecret, testCookieName, nil, nil)(r).ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET %s?%s: status %d", path, query, rr.Code)
	}
	return rr.Body.String()
}
