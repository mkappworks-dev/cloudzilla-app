package view

import (
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// Path is an "#anchor" of a settings page or the end of a page's address. Also holds the other names the palette finds
// the section by. Inside marks a card of another section: the palette lists it, the menu doesn't.
type Section struct {
	Label, Path, Also string
	Danger, Inside    bool
}

// SectionGroup is what the viewer may open in one place. Every address is Base followed by the section's Path. Scope is
// the repository or organization it belongs to, so the palette can drop the group once it searches another one.
type SectionGroup struct {
	Place, Base, Scope string
	Sections           []Section
}

func SettingsMenu(sections []Section) []components.SettingsSidebarItem {
	var items []components.SettingsSidebarItem
	for _, s := range sections {
		if !s.Inside {
			items = append(items, components.SettingsSidebarItem{
				Label: s.Label, Href: s.Path, Key: strings.TrimPrefix(s.Path, "#"), Danger: s.Danger,
			})
		}
	}
	return items
}

type RepoSectionGates struct {
	Mirror, PushMirrors, SecretRules, CI, CanManage, IsOwner bool
}

type gatedSection struct {
	shown bool
	Section
}

func shownSections(all []gatedSection) []Section {
	var out []Section
	for _, s := range all {
		if s.shown {
			out = append(out, s.Section)
		}
	}
	return out
}

func RepoSettingsSections(g RepoSectionGates) []Section {
	return shownSections([]gatedSection{
		{true, Section{Label: "General", Path: "#general", Also: "description homepage website default branch"}},
		{g.CanManage, Section{Label: "Repository name", Path: "#rename", Also: "rename", Inside: true}},
		{g.CanManage, Section{Label: "Settings file", Path: "#settings-file", Also: "import export JSON copy", Inside: true}},
		{g.Mirror, Section{Label: "Mirror", Path: "#mirror", Also: "pull sync upstream stop mirroring"}},
		{true, Section{Label: "Access", Path: "#access", Also: "features issues discussions projects wiki code navigation"}},
		{true, Section{Label: "Pull requests", Path: "#pull-requests", Also: "merge squash rebase fast-forward delete branch"}},
		{true, Section{Label: "Collaborators", Path: "#collaborators", Also: "members people teams permissions invite share"}},
		{true, Section{Label: "Contributions", Path: "#contributions", Also: "contributors who can contribute limits approve block ban"}},
		{true, Section{Label: "Deploy keys", Path: "#deploy-keys", Also: "SSH"}},
		{true, Section{Label: "Labels", Path: "#labels", Also: "issue"}},
		{true, Section{Label: "Branch protection", Path: "#branches", Also: "protected branches rules required reviews status checks merge queue"}},
		{true, Section{Label: "Tag protection", Path: "#tags", Also: "protected tags rules"}},
		{true, Section{Label: "Push rules", Path: "#push-rules", Also: "commit message file size"}},
		{true, Section{Label: "Webhooks", Path: "#webhooks", Also: "hooks integrations events"}},
		{g.PushMirrors, Section{Label: "Push mirrors", Path: "#push-mirrors", Also: "backup sync replicate"}},
		{g.SecretRules, Section{Label: "Secret scanning", Path: "#secret-scanning", Also: "leaked secrets push protection credentials custom rules"}},
		{g.CI, Section{Label: "CI/CD", Path: "#ci", Also: "actions workflows pipelines"}},
		{g.CI, Section{Label: "CI/CD secrets", Path: "#secrets", Also: "environment variables tokens", Inside: true}},
		{g.CI, Section{Label: "Environments", Path: "#environments", Also: "deployments staging production", Inside: true}},
		{g.CI, Section{Label: "Caches", Path: "#caches", Also: "CI clear", Inside: true}},
		{g.CI, Section{Label: "Runners", Path: "#runners", Also: "build machines agents", Inside: true}},
		{g.IsOwner, Section{Label: "Template", Path: "#template", Also: "repository starter"}},
		{g.CanManage, Section{Label: "Visibility", Path: "#visibility", Also: "public private", Danger: true}},
		{g.IsOwner, Section{Label: "Archive", Path: "#archive", Also: "unarchive read-only", Danger: true}},
		{g.IsOwner, Section{Label: "Transfer ownership", Path: "#transfer", Also: "move new owner", Danger: true}},
		{g.IsOwner, Section{Label: "Delete repository", Path: "#delete", Also: "remove", Danger: true}},
	})
}

func OrgSettingsSections(ci bool) []Section {
	return shownSections([]gatedSection{
		{true, Section{Label: "General", Path: "#general", Also: "description avatar display name"}},
		{true, Section{Label: "Organization name", Path: "#rename", Also: "rename", Inside: true}},
		{true, Section{Label: "Repository defaults", Path: "#repo-defaults", Also: "base permissions default branch visibility"}},
		{true, Section{Label: "Webhooks", Path: "#webhooks", Also: "hooks integrations events"}},
		{ci, Section{Label: "CI/CD", Path: "#ci", Also: "actions secrets variables runners"}},
		{true, Section{Label: "Packages", Path: "#packages", Also: "registry containers storage"}},
		{true, Section{Label: "Audit log", Path: "#audit", Also: "history events activity"}},
		{true, Section{Label: "Transfer ownership", Path: "#transfer", Also: "new owner", Danger: true}},
		{true, Section{Label: "Delete organization", Path: "#delete", Also: "remove", Danger: true}},
	})
}

var AccountSettingsSections = []Section{
	{Label: "Profile", Path: "#profile", Also: "name bio avatar picture company location"},
	{Label: "Username", Path: "#username", Also: "rename handle"},
	{Label: "Email", Path: "#email", Also: "addresses verify private noreply"},
	{Label: "Appearance", Path: "#appearance", Also: "theme dark light mode code colors syntax highlighting"},
	{Label: "Keyboard shortcuts", Path: "#keyboard", Also: "hotkeys keys"},
	{Label: "Notifications", Path: "#notifications", Also: "email digest alerts"},
	{Label: "Saved replies", Path: "#saved-replies", Also: "canned responses templates"},
	{Label: "Security", Path: "#security", Also: "sign-in"},
	{Label: "Password", Path: "#password", Also: "change", Inside: true},
	{Label: "Two-factor authentication", Path: "#two-factor", Also: "2FA TOTP MFA two-step authenticator backup codes", Inside: true},
	{Label: "Passkeys", Path: "#passkeys", Also: "WebAuthn fingerprint security key Touch ID", Inside: true},
	{Label: "Connected accounts", Path: "#connected-accounts", Also: "Google OAuth social sign-in", Inside: true},
	{Label: "Sessions", Path: "#sessions", Also: "devices sign out log out"},
	{Label: "SSH keys", Path: "#ssh-keys", Also: "public"},
	{Label: "Signing keys", Path: "#signing-keys", Also: "GPG PGP signed commits verified"},
	{Label: "Access tokens", Path: "#tokens", Also: "personal PAT API key"},
	{Label: "OAuth apps", Path: "#oauth-apps", Also: "applications authorized integrations"},
	{Label: "Packages", Path: "#packages", Also: "registry containers storage"},
	{Label: "Export your data", Path: "#export", Also: "download backup GDPR", Inside: true},
	{Label: "Delete account", Path: "#delete", Also: "close remove", Danger: true},
}

var AdminSettingsSections = []Section{
	{Label: "Instance settings", Path: "#instance-settings", Also: "admin sign-up registration feature flags"},
	{Label: "Invitations", Path: "#invitations", Also: "invite users"},
	{Label: "Terms of service", Path: "#terms", Also: "legal policy"},
	{Label: "Recovery contact", Path: "#recovery-contact", Also: "support forgotten password"},
	{Label: "Commit signing", Path: "#commit-signing", Also: "GPG signed commits verified"},
	{Label: "Email verification", Path: "#email-verification", Also: "verify"},
}

var SSOSections = []Section{
	{Label: "LDAP", Path: "#ldap", Also: "Active Directory"},
	{Label: "SAML 2.0", Path: "#saml", Also: "Okta Entra identity provider"},
	{Label: "SCIM", Path: "#scim", Also: "provisioning"},
	{Label: "Group mapping", Path: "#groups", Also: "SSO groups roles"},
}

// AdminPages are the admin tabs after Settings, whose sections the palette lists instead.
func AdminPages(ci bool) []Section {
	return shownSections([]gatedSection{
		{true, Section{Label: "Users", Path: "/admin/users", Also: "accounts members suspend superadmin"}},
		{true, Section{Label: "Repositories", Path: "/admin/repositories", Also: "all"}},
		{true, Section{Label: "Organizations", Path: "/admin/organizations", Also: "all"}},
		{true, Section{Label: "Audit log", Path: "/admin/audit-log", Also: "history events"}},
		{true, Section{Label: "Single sign-on", Path: "/admin/sso", Also: "SSO sign-in identity provider"}},
		{true, Section{Label: "Access policies", Path: "/admin/access-policies", Also: "IP allowlist network firewall"}},
		{true, Section{Label: "Mirrors", Path: "/admin/mirrors", Also: "sync"}},
		{ci, Section{Label: "Runners", Path: "/admin/runners", Also: "CI build machines"}},
		{true, Section{Label: "Secret scanning", Path: "/admin/secret-scanning", Also: "leaked secrets push protection custom rules"}},
		{true, Section{Label: "Admin mode", Path: "/admin/mode", Also: "sudo elevate"}},
	})
}

// PaletteSections is part of every page's HTML, so it holds only what the viewer can open, and it queries nothing.
// Imported contributions stays out because listing it needs a query. A card that the settings page drops because its own
// load failed is still listed, and then opens the page's first section.
func (b BasePage) PaletteSections() []SectionGroup {
	var groups []SectionGroup
	add := func(place, base, scope string, sections []Section) {
		groups = append(groups, SectionGroup{Place: place, Base: base, Scope: scope, Sections: sections})
	}
	if r := b.RepoSubnav; r != nil {
		scope := r.OwnerName + "/" + r.RepoName
		base := "/" + scope
		if r.CanManage {
			add("Repository settings", base+"/settings", scope, RepoSettingsSections(RepoSectionGates{
				Mirror: r.IsMirror, PushMirrors: true, SecretRules: true, CI: b.CIEnabled, CanManage: true, IsOwner: b.ownsContext(),
			}))
		}
		if r.CanWrite {
			add("Security", base+"/security", scope, []Section{
				{Label: "Secret alerts", Path: "/secrets", Also: "leaked secrets credentials"},
				{Label: "Secret scanning rules", Path: "/rules", Also: "push protection"},
			})
		}
		insights := make([]Section, len(components.InsightsLinks))
		for i, l := range components.InsightsLinks {
			insights[i] = Section{Label: l.Label, Path: l.Path, Also: l.Also}
		}
		add("Insights", base, scope, insights)
	}
	if b.OwnerIsOrg && b.ownsContext() {
		add("Organization settings", "/orgs/"+b.OwnerContext+"/settings", b.OwnerContext, OrgSettingsSections(b.CIEnabled))
		add("Organization", "/"+b.OwnerContext, b.OwnerContext, []Section{
			{Label: "People", Path: "?tab=people", Also: "members invite roles owners"},
			{Label: "Teams", Path: "?tab=teams", Also: "groups"},
		})
	}
	if u := b.CurrentUser; u != nil {
		add("Account settings", "/settings", "", AccountSettingsSections)
		// Admin pages open with admin mode off too.
		if u.IsSuperadmin {
			add("Admin", "/admin/settings", "", AdminSettingsSections)
			add("Admin", "", "", AdminPages(b.CIEnabled))
			add("Admin", "/admin/sso", "", SSOSections)
		}
	}
	return groups
}

// ownsContext answers RepoService.IsOwner and OrgService.IsOwner from what the page already holds.
func (b BasePage) ownsContext() bool {
	switch {
	case b.CurrentUser == nil || b.OwnerContext == "":
		return false
	case b.AdminMode != nil:
		return true
	case b.OwnerIsOrg:
		return slices.ContainsFunc(b.UserOrgs, func(e OrgEntry) bool {
			return e.Org.Name == b.OwnerContext && e.Role == model.OrgRoleOwner
		})
	}
	return b.OwnerContext == b.CurrentUser.Username
}
