package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestRename_SaysWhatHappensToOldURLsAndRemotes(t *testing.T) {
	org := renderToString(t, pages.OrgSettings(view.OrgSettingsData{Org: model.Organization{Name: "acme"}}))
	repo := renderToString(t, pages.RepoSettings(view.RepoSettingsData{Repo: model.Repository{Name: "r"}, Owner: "alice", RepoName: "r", CanManage: true}))
	for name, out := range map[string]string{"org": org, "repo": repo} {
		requireAll(t, name+" settings", out, "Old links and git remotes keep redirecting", "git remote set-url")
	}
}

func TestRename_ShowsTheCurrentPathBesideTheNewOne(t *testing.T) {
	org := renderToString(t, pages.OrgSettings(view.OrgSettingsData{Org: model.Organization{Name: "acme"}}))
	repo := renderToString(t, pages.RepoSettings(view.RepoSettingsData{Repo: model.Repository{Name: "r"}, Owner: "alice", RepoName: "r", CanManage: true}))
	for path, out := range map[string]string{"/acme": org, "/alice/r": repo} {
		requireAll(t, path+" settings", out, ">"+path+"</dd>", `x-text="prefix + name"`,
			`From &#39; + prefix + current + &#39;\nTo &#39; + prefix + name`)
	}
}

func TestSSO_ShowsTheInstanceACSURLAndRequiredMarks(t *testing.T) {
	out := renderToString(t, pages.SSOSettings(view.SSOSettingsData{SAMLCallbackURL: "https://git.example.test/auth/saml/callback"}))
	requireAll(t, "sso settings", out,
		`id="saml-instance-acs-url"`, ">https://git.example.test/auth/saml/callback<", `aria-label="Copy the ACS URL"`,
		`placeholder="https://git.example.test/auth/saml/callback"`, "Needed before this provider can be turned on")
	if got := strings.Count(out, `<span class="text-destructive" aria-hidden="true">*</span></label>`); got != 6 {
		t.Errorf("%d required marks on the provider fields, want 6", got)
	}
	if strings.Contains(out, "yourdomain") {
		t.Error("the ACS URL is still an example for someone else's domain")
	}
}

func TestImport_DefaultsToPrivateAndNamesTheMirrorInterval(t *testing.T) {
	out := renderToString(t, pages.RepoImport(view.RepoImportData{
		Form:            view.ImportForm{Private: true},
		MirrorIntervals: []view.IntervalOption{{Value: "1h0m0s", Label: "1 hour", Selected: true}, {Value: "24h0m0s", Label: "1 day"}},
	}))
	requireAll(t, "import page", out, `value="private" checked`, "(1 hour by default)", "starts private")
	if strings.Contains(out, `value="public" checked`) {
		t.Error("import defaults to Public")
	}
}

func TestAccountSettings_EmailFollowsProfileAndSubtitleMatchesTheNav(t *testing.T) {
	out := renderToString(t, pages.Settings(view.SettingsData{User: model.User{ID: 1, Username: "alice"}}))
	idx := func(href string) int { return strings.Index(out, `<a href="`+href+`" data-label=`) }
	for _, pair := range [][2]string{{"#profile", "#email"}, {"#email", "#appearance"}, {"#security", "#sessions"}, {"#sessions", "#ssh-keys"}} {
		if a, b := idx(pair[0]), idx(pair[1]); a < 0 || b < 0 || a > b {
			t.Errorf("settings nav puts %s after %s", pair[0], pair[1])
		}
	}
	if strings.Contains(out, "Profile, appearance, security, access tokens, OAuth apps, notifications, and saved replies.") {
		t.Error("the subtitle still lists six sections for a longer nav")
	}
	if strings.Index(out, `id="email"`) > strings.Index(out, `id="appearance"`) {
		t.Error("the Email section is still below Appearance")
	}
}
