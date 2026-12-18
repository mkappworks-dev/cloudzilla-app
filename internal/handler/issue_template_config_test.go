package handler_test

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// seedRepoFiles is a public repo whose main branch holds files.
func seedRepoFiles(t *testing.T, reposRoot string, r seededRepo, files map[string]string) {
	t.Helper()
	if _, err := gogit.PlainInit(filepath.Join(reposRoot, r.owner.name, r.name+".git"), true); err != nil {
		t.Fatal(err)
	}
	code := service.NewCodeService(config.GitConfig{ReposRoot: reposRoot})
	for path, body := range files {
		if _, err := code.CommitFile(context.Background(), r.owner.name, r.name, "main", path, []byte(body), raceAuthor, "Add "+path); err != nil {
			t.Fatalf("commit %s: %v", path, err)
		}
	}
}

const blankOffConfig = "blank_issues_enabled: false\ncontact_links:\n" +
	"  - name: Community chat\n    url: https://chat.example.test/\n    about: Ask the maintainers.\n" +
	"  - name: Sneaky\n    url: javascript:alert(1)\n"

func TestNewIssuePage_TemplateConfig(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedOwnedRepo(t, db, false)
	seedRepoFiles(t, reposRoot, r, map[string]string{
		".github/ISSUE_TEMPLATE/bug.md":     "---\nname: Bug report\n---\nSteps\n",
		".github/ISSUE_TEMPLATE/config.yml": blankOffConfig,
	})

	chooser := requestAPI(api, http.MethodGet, r.path+"/issues/new", r.owner.token)
	if chooser.Code != http.StatusOK {
		t.Fatalf("chooser: %d", chooser.Code)
	}
	body := chooser.Body.String()
	assertContains(t, body, "Bug report")
	assertContains(t, body, "Other ways to get help")
	assertContains(t, body, `href="https://chat.example.test/" target="_blank" rel="noopener noreferrer"`)
	assertContains(t, body, "(opens in a new tab)")
	if strings.Contains(body, "Blank issue") || strings.Contains(body, "?blank=1") {
		t.Error("the chooser offers a blank issue though config.yml turns them off")
	}
	if strings.Contains(body, "javascript:") || strings.Contains(body, "Sneaky") {
		t.Error("a javascript: contact link was drawn")
	}

	blank := requestAPI(api, http.MethodGet, r.path+"/issues/new?blank=1", r.owner.token).Body.String()
	if strings.Contains(blank, `id="issue-new-form"`) || !strings.Contains(blank, "Other ways to get help") {
		t.Error("?blank=1 shows the form instead of the chooser")
	}
	if form := requestAPI(api, http.MethodGet, r.path+"/issues/new?template=bug", r.owner.token).Body.String(); !strings.Contains(form, `id="issue-new-form"`) || strings.Contains(form, "?blank=1") {
		t.Error("the template form is missing, or still offers a blank issue")
	}

	created := requestAPIBody(api, http.MethodPost, "/api/repos"+r.path+"/issues", r.owner.token, `{"title":"blank via API","body":""}`)
	if created.Code != http.StatusCreated {
		t.Errorf("the API refused a blank issue: %d %s", created.Code, created.Body.String())
	}
}

func TestNewIssuePage_ConfigWithoutTemplatesStillShowsTheForm(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	api := newAPIRouterAt(t, db, reposRoot)
	r := seedOwnedRepo(t, db, false)
	seedRepoFiles(t, reposRoot, r, map[string]string{".github/ISSUE_TEMPLATE/config.yml": blankOffConfig})

	for _, path := range []string{"/issues/new", "/issues/new?blank=1"} {
		if body := requestAPI(api, http.MethodGet, r.path+path, r.owner.token).Body.String(); !strings.Contains(body, `id="issue-new-form"`) {
			t.Errorf("%s: no form though there are no templates", path)
		}
	}
}
