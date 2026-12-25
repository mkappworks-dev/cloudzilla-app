package handler_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestEditIssueTitleAndBody_OneSaveWritesBoth_ABadTitleWritesNeither(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	ownerName := "testuser_" + suffix
	repoName := "testrepo_" + suffix
	testutil.SeedRepo(t, db, ownerID, ownerName, suffix)

	h := newIssueHandler(db)
	h.Services.Avatar = service.NewAvatarService(store.NewUserStore(db), store.NewOrgStore(db), store.NewAvatarStore(db), nil)
	r := chi.NewRouter()
	r.Post("/api/v1/repos/{owner}/{repo}/issues", h.CreateIssue)
	r.Patch("/api/v1/repos/{owner}/{repo}/issues/{number}/edit", h.EditIssueTitleAndBody)
	router := middleware.Auth(testJWTSecret, testCookieName, nil, nil, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "unauthorized", http.StatusUnauthorized) })(r)
	token := makeIssueJWT(t, ownerID, ownerName)
	base := "/api/v1/repos/" + ownerName + "/" + repoName + "/issues"

	create := httptest.NewRequest(http.MethodPost, base, createIssueBody("Original title", "Original body", "public"))
	create.Header.Set("Content-Type", "application/json")
	create.Header.Set("Authorization", "Bearer "+token)
	if rr := httptest.NewRecorder(); func() bool { router.ServeHTTP(rr, create); return rr.Code != http.StatusCreated }() {
		t.Fatalf("create issue failed")
	}

	save := func(title, body string) *httptest.ResponseRecorder {
		form := url.Values{"title": {title}, "body": {body}}
		req := httptest.NewRequest(http.MethodPatch, base+"/1/edit", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("HX-Request", "true")
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}
	stored := func() (title, body string) {
		if err := db.QueryRow(`SELECT i.title, i.body FROM issues i JOIN repositories r ON r.id = i.repo_id WHERE r.name = $1 AND i.number = 1`, repoName).Scan(&title, &body); err != nil {
			t.Fatalf("read issue: %v", err)
		}
		return title, body
	}

	rr := save("New title", "New body")
	if rr.Code != http.StatusOK || rr.Header().Get("HX-Retarget") != "" {
		t.Fatalf("save: %d, retarget %q: %s", rr.Code, rr.Header().Get("HX-Retarget"), rr.Body.String())
	}
	if title, body := stored(); title != "New title" || body != "New body" {
		t.Errorf("stored %q / %q, want both saved", title, body)
	}
	out := rr.Body.String()
	if !strings.Contains(out, `id="issue-body-card"`) || !strings.Contains(out, `id="issue-title-section"`) || !strings.Contains(out, `hx-swap-oob="true"`) {
		t.Errorf("the response should carry the body card and the title section out of band: %s", out)
	}

	rr = save("   ", "Changed body")
	if rr.Header().Get("HX-Retarget") != "#issue-title-section" || !strings.Contains(rr.Body.String(), "Title is required.") ||
		!strings.Contains(rr.Body.String(), `aria-invalid="true"`) {
		t.Errorf("a blank title should re-render the title field with its error: %d %s", rr.Code, rr.Body.String())
	}
	if title, body := stored(); title != "New title" || body != "New body" {
		t.Errorf("a bad title must write neither, stored %q / %q", title, body)
	}
}
