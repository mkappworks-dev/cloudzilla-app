package pages_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestSearchTabs_CodeIsAPeer(t *testing.T) {
	general := render(t, pages.Search(view.SearchData{Query: "needle", Type: "all"}))
	code := render(t, pages.CodeSearch(view.CodeSearchData{Query: "needle", Page: 1}))

	for name, out := range map[string]string{"search": general, "code search": code} {
		for _, want := range []string{">Repositories", ">Users", `href="/search/code?q=needle"`, `href="/search?q=needle&amp;type=repos"`} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: tab bar missing %q", name, want)
			}
		}
	}
	if strings.Contains(general, `aria-current="page">Code`) {
		t.Error("Code must not be current on the general search page")
	}
	if !strings.Contains(code, "Code") || !strings.Contains(code, `aria-current="page"`) {
		t.Error("Code must be the current tab on the code search page")
	}
	if !strings.Contains(code, `aria-label="0 items">0<`) || strings.Contains(code, "open to count") {
		t.Error("an open Code tab with no results must show 0")
	}
	failed := render(t, pages.CodeSearch(view.CodeSearchData{Query: "needle", Page: 1, Failed: true}))
	if strings.Contains(failed, `aria-label="0 items"`) || strings.Contains(failed, "No code results found") {
		t.Error("a failed code search must not claim there are no results")
	}
}

func TestRepoSettings_DefaultBranchIsAPickerOfExistingBranches(t *testing.T) {
	page := func(branches []string) string {
		return render(t, pages.RepoSettings(view.RepoSettingsData{
			Repo:      model.Repository{Name: "r", DefaultBranch: "main"},
			Owner:     "alice",
			RepoName:  "r",
			Branches:  branches,
			CanManage: true,
			Confirm:   components.ConfirmFactors{Password: true},
		}))
	}

	withBranches := page([]string{"dev", "main"})
	if !regexp.MustCompile(`<select[^>]*id="repo-default-branch"`).MatchString(withBranches) {
		t.Fatal("default branch is not a select")
	}
	if !strings.Contains(withBranches, `<option value="main" selected>`) || !strings.Contains(withBranches, `<option value="dev">`) {
		t.Error("options should list the branches and select the current default")
	}

	empty := page(nil)
	if !strings.Contains(empty, `<input id="repo-default-branch" type="text"`) {
		t.Error("an empty repository keeps the text input: the first push creates the branch")
	}
}

func TestExplore_FormKeepsFiltersAcrossTabsAndPages(t *testing.T) {
	out := render(t, pages.Explore(view.ExploreData{
		Tab: "newest", Query: "kube", Language: "Go", Languages: []string{"Go", "Rust"},
		Page: 2, Total: 60, PageSize: 25,
		Repos: []model.RepositoryWithStats{{Repository: model.Repository{OwnerName: "a", Name: "b"}}},
	}))
	for _, want := range []string{
		`value="kube"`,
		`<option value="Go" selected>`,
		`/explore?language=Go&amp;q=kube&amp;tab=forked`,
		`/explore?language=Go&amp;page=3&amp;q=kube&amp;tab=newest`,
		`/explore?language=Go&amp;q=kube&amp;tab=newest"`,
		"Clear filters",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("explore page missing %q", want)
		}
	}
}

func TestForgotPassword_WithoutEmailLinksAdministrators(t *testing.T) {
	out := render(t, pages.ForgotPassword(view.ForgotPasswordData{Help: view.AuthContact{Admins: []string{"root", "ada"}}}))
	for _, want := range []string{"Ask an administrator", `href="/root"`, `href="/ada"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
	none := render(t, pages.ForgotPassword(view.ForgotPasswordData{}))
	if !strings.Contains(none, "cz-admin password-reset-link") {
		t.Error("with no administrator to name, the page should point at the command line")
	}
}

func TestForgotPassword_ContactGetsAnActionButton(t *testing.T) {
	out := render(t, pages.ForgotPassword(view.ForgotPasswordData{Help: view.AuthContact{Contact: "it@example.com", Href: "mailto:it@example.com"}}))
	if !strings.Contains(out, `href="mailto:it@example.com"`) || !strings.Contains(out, "Email the administrator") {
		t.Errorf("contact button missing:\n%s", out)
	}
	none := render(t, pages.ForgotPassword(view.ForgotPasswordData{Help: view.AuthContact{Admins: []string{"root"}}}))
	if strings.Contains(none, "mailto:") || strings.Contains(none, "Email the administrator") {
		t.Error("button shown without a contact")
	}
}

func TestAdminSettings_RecoveryGapWarning(t *testing.T) {
	if out := render(t, pages.AdminSettings(view.AdminSettingsData{RecoveryGap: true})); !strings.Contains(out, `href="#recovery-contact"`) {
		t.Error("warning missing")
	}
	if out := render(t, pages.AdminSettings(view.AdminSettingsData{})); strings.Contains(out, "Set a recovery contact") {
		t.Error("warning shown without a gap")
	}
}
