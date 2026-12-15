package handler_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/go-chi/chi/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/handler"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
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
