package view

// PalettePage is one row of the ⌘K palette's Pages group. Mode is the prefix Tab enters ("#" or "/");
// Everywhere widens the scope first. Action "theme" clicks the theme toggle instead of navigating.
type PalettePage struct {
	Label, Href, Hint, Icon, Mode, Action string
	Everywhere                            bool
}

// PaletteVisit is the page being viewed, for the palette's recents. Kind is "issue" or "pull".
type PaletteVisit struct {
	Kind, Title, URL string
	Number           int
}

// PalettePages is navigation only. The repository tabs follow RepoSubnav's gates (fragments/repo_subnav.templ);
// fragments' test keeps the two in step.
func (b BasePage) PalettePages() []PalettePage {
	var pages []PalettePage
	if r := b.RepoSubnav; r != nil {
		pages = append(pages, repoPalettePages(r)...)
	}
	pages = append(pages,
		PalettePage{Label: "Home", Href: "/", Icon: "home"},
		PalettePage{Label: "Explore", Href: "/explore", Icon: "star"},
	)
	if u := b.CurrentUser; u != nil {
		pages = append(pages,
			PalettePage{Label: "Notifications", Href: "/notifications", Icon: "bell"},
			PalettePage{Label: "Your profile", Href: "/" + u.Username, Icon: "user"},
			PalettePage{Label: "Your repositories", Href: "/repos", Icon: "code"},
			PalettePage{Label: "Your pull requests", Href: "/pulls", Icon: "pull_requests", Mode: "#", Everywhere: true},
			PalettePage{Label: "Your issues", Href: "/issues", Icon: "issues", Mode: "#", Everywhere: true},
			PalettePage{Label: "Settings", Href: "/settings", Icon: "settings"},
		)
	}
	return append(pages, PalettePage{Label: "Toggle theme", Href: "#theme", Hint: "⌘⇧L", Icon: "settings", Action: "theme"})
}

func repoPalettePages(r *RepoSubnavInfo) []PalettePage {
	base := "/" + r.OwnerName + "/" + r.RepoName
	hint := r.OwnerName + "/" + r.RepoName
	var pages []PalettePage
	add := func(ok bool, label, path, icon, mode string) {
		if ok {
			pages = append(pages, PalettePage{Label: label, Href: base + path, Hint: hint, Icon: icon, Mode: mode})
		}
	}
	add(true, "Code", "", "code", "/")
	add(true, "Pull requests", "/pulls", "pull_requests", "#")
	add(r.AllowIssues, "Issues", "/issues", "issues", "#")
	add(true, "Milestones", "/milestones", "milestones", "")
	add(r.ShowActions, "Actions", "/actions", "actions", "")
	add(r.AllowDiscussions, "Discussions", "/discussions", "discussions", "")
	add(r.AllowProjects, "Projects", "/projects", "projects", "")
	add(r.AllowWiki, "Wiki", "/wiki", "wiki", "")
	add(true, "Releases", "/releases", "releases", "")
	add(true, "Packages", "/packages", "packages", "")
	add(true, "Insights", "/pulse", "insights", "")
	add(r.CanWrite, "Security", "/security/secrets", "security", "")
	add(r.CanManage, "Settings", "/settings", "settings", "")
	return pages
}

// PaletteScope is the page's own scope: owner and repo, owner alone, or none. Your own pages have none.
func (b BasePage) PaletteScope() (owner, repo string) {
	if r := b.RepoSubnav; r != nil {
		return r.OwnerName, r.RepoName
	}
	if b.OwnerContext != "" && (b.CurrentUser == nil || b.OwnerContext != b.CurrentUser.Username) {
		return b.OwnerContext, ""
	}
	return "", ""
}

// PaletteRecent is the visit to record from this page: an issue or pull request when the handler set one, else
// the repository.
func (b BasePage) PaletteRecent() *PaletteVisit {
	if b.Visit != nil {
		return b.Visit
	}
	if r := b.RepoSubnav; r != nil {
		return &PaletteVisit{Kind: "repo", Title: r.OwnerName + "/" + r.RepoName, URL: "/" + r.OwnerName + "/" + r.RepoName}
	}
	return nil
}

// WithVisit marks the page as an issue or pull request for the palette's recents.
func (b BasePage) WithVisit(kind, title, path string, number int) BasePage {
	b.Visit = &PaletteVisit{Kind: kind, Title: title, URL: path, Number: number}
	return b
}
