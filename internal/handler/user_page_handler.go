package handler

import (
	"context"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

const profileTabPageSize = 20

func (h *Handler) PageUser(w http.ResponseWriter, r *http.Request) {
	username := chi.URLParam(r, "owner")

	user, err := h.Services.User.GetByUsername(r.Context(), username)
	if err != nil {
		org, orgErr := h.Services.Org.Get(r.Context(), username)
		if orgErr != nil {
			if moved, aliasErr := h.Services.User.ResolveAlias(r.Context(), username); aliasErr == nil {
				to := url.URL{Path: "/" + moved.Username, RawQuery: r.URL.RawQuery}
				http.Redirect(w, r, to.String(), http.StatusMovedPermanently)
				return
			}
			if moved, aliasErr := h.Services.Org.ResolveAlias(r.Context(), username); aliasErr == nil {
				http.Redirect(w, r, "/"+url.PathEscape(moved.Name), http.StatusMovedPermanently)
				return
			}
			h.NotFound(w, r)
			return
		}
		h.pageOrgProfile(w, r, org)
		return
	}

	var viewerID *int64
	var viewerUserID int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		viewerID = &claims.UserID
		viewerUserID = claims.UserID
	}
	repos, err := h.Services.Repo.ListByOwnerVisibleTo(r.Context(), username, viewerID)
	if err != nil {
		slog.Warn("user profile: failed to load repositories", "username", username, "error", err)
		repos = []model.Repository{}
	}
	if repos == nil {
		repos = []model.Repository{}
	}

	activity, err := h.Services.Event.UserActivity(r.Context(), username, 1, 15)
	if err != nil {
		slog.Warn("user activity: failed to load events", "username", username, "error", err)
		activity = []model.Event{}
	}
	if activity == nil {
		activity = []model.Event{}
	}
	var profileReadme template.HTML
	var profileReadmeRaw string
	var hasProfileRepo bool
	var profileRepoDefaultBranch string
	for _, repo := range repos {
		if repo.Name == user.Username && !repo.Private {
			hasProfileRepo = true
			profileRepoDefaultBranch = repo.DefaultBranch
			profileReadme = h.Services.Code.GetProfileReadme(r.Context(), h.embeddedRefs(r.Context(), &repo, viewerID), repo.DefaultBranch)
			if raw, err := h.Services.Code.GetProfileReadmeRaw(r.Context(), h.embeddedRefs(r.Context(), &repo, viewerID), repo.DefaultBranch); err == nil {
				profileReadmeRaw = raw
			} else {
				slog.Warn("user profile: failed to load raw README", "username", username, "error", err)
			}
			break
		}
	}

	isOwn := viewerID != nil && *viewerID == user.ID

	tab := profileTab(r.URL.Query())

	page := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}

	var pinned []components.PinnedRepoData
	pinnedIDs := map[int64]bool{}
	if tab == "overview" {
		pinnedRepos, err := h.Services.User.PinnedRepos(r.Context(), user.ID, viewerID)
		if err != nil {
			slog.Warn("user profile: failed to load pinned repositories", "username", username, "error", err)
			pinnedRepos = nil
		}
		ids := make([]int64, len(pinnedRepos))
		for i, rp := range pinnedRepos {
			ids[i] = rp.ID
		}
		stars, err := h.Services.Star.CountByRepoIDs(r.Context(), ids)
		if err != nil {
			slog.Warn("user profile: failed to load pinned star counts", "username", username, "error", err)
			stars = map[int64]int{}
		}
		for _, rp := range pinnedRepos {
			pinnedIDs[rp.ID] = true
			card := repoCard(rp, h.Services.Language.PrimaryLanguage(r.Context(), &rp), stars[rp.ID])
			card.ShowOwner = rp.OwnerName != user.Username
			pinned = append(pinned, card)
		}
	}

	heatmap, err := h.Services.CommitStats.LookbackForUser(r.Context(), user.ID, 365)
	if err != nil {
		slog.Warn("user profile: failed to load commit heatmap", "username", username, "error", err)
		heatmap = nil
	}
	if heatmap == nil {
		heatmap = map[time.Time]int{}
	}

	langPcts, err := h.Services.Language.AggregateForUser(r.Context(), user.Username, viewerID, 5)
	if err != nil {
		slog.Warn("user profile: failed to load language stats", "username", username, "error", err)
		langPcts = nil
	}

	orgs, err := h.Services.Org.ListMembershipsForUser(r.Context(), user.ID)
	if err != nil {
		slog.Warn("user profile: failed to load organization memberships", "username", username, "error", err)
		orgs = nil
	}
	if orgs == nil {
		orgs = []service.OrgMembership{}
	}

	header := h.profileHeader(r.Context(), user, viewerID)
	follows, err := h.Services.Follow.Counts(r.Context(), user.ID)
	if err != nil {
		slog.Warn("user profile: failed to count follows", "username", username, "error", err)
	}

	data := view.UserData{
		BasePage:                 basePage(r, h.Services),
		User:                     *user,
		Repos:                    repos,
		RecentActivity:           activity,
		ProfileReadme:            profileReadme,
		ProfileReadmeRaw:         profileReadmeRaw,
		ReadmeError:              r.URL.Query().Get("readme_error"),
		IsOwnProfile:             isOwn,
		Tab:                      tab,
		PinnedRepos:              pinned,
		PinnedRepoIDs:            pinnedIDs,
		Heatmap:                  heatmap,
		TopLangs:                 langBarItems(langPcts),
		Orgs:                     orgs,
		HasProfileRepo:           hasProfileRepo,
		ProfileRepoDefaultBranch: profileRepoDefaultBranch,
		ReposTotal:               len(repos),
		StarsTotal:               header.StarsTotal,
		GistsTotal:               header.GistsTotal,
		Follows:                  follows,
		Follow:                   header.Follow,
	}
	data.OwnerContext = user.Username

	switch tab {
	case "repositories":
		data = h.buildRepoTabData(r, data, repos, user.ID, viewerUserID, page)
	case "stars":
		data = h.buildStarsTabData(r, data, username, page)
	case "gists":
		data = h.buildGistsTabData(r, data, user.ID, isOwn, page, header.GistsTotal)
	case "followers":
		data = h.buildFollowersTabData(r, data, viewerID, page)
	case "following":
		data = h.buildFollowingTabData(r, data, viewerID, page)
	case "packages":
		if data.Packages, err = h.ownerPackagesData(r, user.Username); err != nil {
			slog.Error("user profile: failed to load packages", "username", username, "error", err)
			h.ServerError(w, r)
			return
		}
	}
	if tab != "packages" {
		data.Packages.Total = header.PackagesTotal
	}

	keys := map[string]string{user.Username: user.AvatarKey}
	for _, row := range data.FollowTabRows {
		keys[row.Username] = row.AvatarKey
	}
	for _, m := range orgs {
		keys[m.Org.Name] = m.Org.AvatarKey
	}
	h.render(w, withKnownAvatars(r, keys), pages.User(data))
}

func profileTab(q url.Values) string {
	switch tab := q.Get("tab"); tab {
	case "repositories", "stars", "gists", "packages", "followers", "following":
		return tab
	}
	return "overview"
}

// profileHeader leaves Active and ReposTotal to the page.
func (h *Handler) profileHeader(ctx context.Context, user *model.User, viewerID *int64) view.ProfileHeader {
	header := view.ProfileHeader{
		User:         *user,
		IsOwnProfile: viewerID != nil && *viewerID == user.ID,
		Follow:       view.FollowButtonData{Username: user.Username, LoggedIn: viewerID != nil},
	}
	header.PackagesTotal = h.ownerPackageCount(ctx, user.Username, viewerID)
	var err error
	if header.StarsTotal, err = h.Services.Star.CountByUser(ctx, user.ID); err != nil {
		slog.Warn("user profile: failed to count starred repos", "username", user.Username, "error", err)
	}
	if header.IsOwnProfile {
		header.GistsTotal, err = h.Services.Gist.CountByUser(ctx, user.ID)
	} else {
		header.GistsTotal, err = h.Services.Gist.CountPublicByOwner(ctx, user.ID)
	}
	if err != nil {
		slog.Warn("user profile: failed to count gists", "username", user.Username, "error", err)
	}
	if viewerID != nil && !header.IsOwnProfile {
		if header.Follow.Following, err = h.Services.Follow.IsFollowing(ctx, *viewerID, user.ID); err != nil {
			slog.Warn("user profile: failed to load follow state", "username", user.Username, "error", err)
		}
	}
	return header
}

func (h *Handler) buildRepoTabData(r *http.Request, data view.UserData, allRepos []model.Repository, profileOwnerID, viewerUserID int64, page int) view.UserData {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	repoType := r.URL.Query().Get("type")
	langFilter := r.URL.Query().Get("language")
	statusFilter := r.URL.Query().Get("status")

	seen := map[string]struct{}{}
	var languages []string
	for _, repo := range allRepos {
		if repo.PrimaryLanguage != nil && *repo.PrimaryLanguage != "" {
			lang := *repo.PrimaryLanguage
			if _, ok := seen[lang]; !ok {
				seen[lang] = struct{}{}
				languages = append(languages, lang)
			}
		}
	}
	sort.Strings(languages)

	roleMap := make(map[int64]string)
	if viewerUserID != 0 {
		perms, err := h.Services.Repo.ListPermissionsByUser(r.Context(), viewerUserID)
		if err != nil {
			slog.Warn("user profile repos tab: failed to load viewer permissions", "viewer_id", viewerUserID, "error", err)
		}
		for _, p := range perms {
			roleMap[p.RepoID] = string(p.Role)
		}
	}

	filtered := make([]model.Repository, 0, len(allRepos))
	for _, repo := range allRepos {
		if q != "" {
			lq := strings.ToLower(q)
			if !strings.Contains(strings.ToLower(repo.Name), lq) && !strings.Contains(strings.ToLower(repo.Description), lq) {
				continue
			}
		}
		switch repoType {
		case "sources":
			if repo.IsFork || repo.IsTemplate {
				continue
			}
		case "forks":
			if !repo.IsFork {
				continue
			}
		case "templates":
			if !repo.IsTemplate {
				continue
			}
		}
		switch statusFilter {
		case "public":
			if repo.Private {
				continue
			}
		case "private":
			if !repo.Private {
				continue
			}
		}
		if langFilter != "" {
			if repo.PrimaryLanguage == nil || *repo.PrimaryLanguage != langFilter {
				continue
			}
		}
		filtered = append(filtered, repo)
	}

	for _, repo := range filtered {
		if repo.OwnerID == viewerUserID {
			roleMap[repo.ID] = "owner"
		}
	}

	total := len(filtered)
	totalPages := (total + profileTabPageSize - 1) / profileTabPageSize
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages {
		page = totalPages
	}
	start := (page - 1) * profileTabPageSize
	end := start + profileTabPageSize
	if start > total {
		start = total
	}
	if end > total {
		end = total
	}
	paged := filtered[start:end]

	repoIDs := make([]int64, len(paged))
	for i, repo := range paged {
		repoIDs[i] = repo.ID
	}

	starCounts, err := h.Services.Star.CountByRepoIDs(r.Context(), repoIDs)
	if err != nil {
		slog.Warn("user profile repos tab: failed to load star counts", "error", err)
		starCounts = map[int64]int{}
	}

	topicMap, err := h.Services.Topic.ListByRepoIDs(r.Context(), repoIDs)
	if err != nil {
		slog.Warn("user profile repos tab: failed to load topics", "error", err)
		topicMap = map[int64][]model.Topic{}
	}

	data.RepoTabRepos = paged
	data.RepoTabRoles = roleMap
	data.RepoTabLanguages = languages
	data.RepoTabStars = starCounts
	data.RepoTabTopics = topicMap
	data.RepoTabActiveQuery = q
	data.RepoTabActiveType = repoType
	data.RepoTabActiveLanguage = langFilter
	data.RepoTabActiveStatus = statusFilter
	data.RepoTabPage = page
	data.RepoTabTotalPages = totalPages
	return data
}

func (h *Handler) buildStarsTabData(r *http.Request, data view.UserData, username string, page int) view.UserData {
	all, err := h.Services.Star.ListByUser(r.Context(), username)
	if err != nil {
		slog.Warn("user profile stars tab: failed to load starred repos", "username", username, "error", err)
		all = nil
	}
	total := len(all)
	totalPages := (total + profileTabPageSize - 1) / profileTabPageSize
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages {
		page = totalPages
	}
	start := (page - 1) * profileTabPageSize
	end := start + profileTabPageSize
	if start > total {
		start = total
	}
	if end > total {
		end = total
	}
	data.StarredRepos = all[start:end]
	data.StarsTabPage = page
	data.StarsTabTotalPages = totalPages
	return data
}

func (h *Handler) buildFollowersTabData(r *http.Request, data view.UserData, viewerID *int64, page int) view.UserData {
	return h.buildFollowTabData(r, data, viewerID, page, h.Services.Follow.ListFollowers)
}

func (h *Handler) buildFollowingTabData(r *http.Request, data view.UserData, viewerID *int64, page int) view.UserData {
	return h.buildFollowTabData(r, data, viewerID, page, h.Services.Follow.ListFollowing)
}

func (h *Handler) buildFollowTabData(r *http.Request, data view.UserData, viewerID *int64, page int,
	list func(context.Context, int64, int, int) (model.FollowPage, error)) view.UserData {
	listed, err := list(r.Context(), data.User.ID, page, profileTabPageSize)
	entries := listed.Entries
	if err != nil {
		slog.Warn("user profile follow tab: failed to list users", "username", data.User.Username, "tab", data.Tab, "error", err)
	}
	followed := map[int64]bool{}
	if viewerID != nil && len(entries) > 0 {
		ids := make([]int64, len(entries))
		for i, e := range entries {
			ids[i] = e.UserID
		}
		if followed, err = h.Services.Follow.FollowedAmong(r.Context(), *viewerID, ids); err != nil {
			slog.Warn("user profile follow tab: failed to load follow state", "username", data.User.Username, "error", err)
		}
	}
	rows := make([]view.FollowRow, len(entries))
	for i, e := range entries {
		rows[i] = view.FollowRow{
			FollowEntry: e,
			Button:      view.FollowButtonData{Username: e.Username, Following: followed[e.UserID], LoggedIn: viewerID != nil},
			IsSelf:      viewerID != nil && *viewerID == e.UserID,
		}
	}
	data.FollowTabRows = rows
	data.FollowTabPage = max(listed.Page, 1)
	data.FollowTabTotalPages = max(listed.TotalPages, 1)
	return data
}

func (h *Handler) buildGistsTabData(r *http.Request, data view.UserData, ownerID int64, isOwner bool, page, total int) view.UserData {
	totalPages := (total + profileTabPageSize - 1) / profileTabPageSize
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages {
		page = totalPages
	}

	var gists []model.Gist
	var err error
	if isOwner {
		gists, err = h.Services.Gist.ListByOwner(r.Context(), ownerID, page, profileTabPageSize)
	} else {
		gists, err = h.Services.Gist.ListPublicByOwner(r.Context(), ownerID, page, profileTabPageSize)
	}
	if err != nil {
		slog.Warn("user profile gists tab: failed to load gists", "owner_id", ownerID, "error", err)
		gists = nil
	}

	ids := make([]string, 0, len(gists))
	for _, g := range gists {
		ids = append(ids, g.ID)
	}
	filenamesByGist, err := h.Services.Gist.LoadFilenames(r.Context(), ids)
	if err != nil {
		slog.Warn("user profile gists tab: failed to load filenames", "error", err)
		filenamesByGist = map[string][]string{}
	}

	items := make([]view.GistTabItem, 0, len(gists))
	for _, g := range gists {
		files := filenamesByGist[g.ID]
		items = append(items, view.GistTabItem{
			Gist:          g,
			FileCount:     len(files),
			LanguageLabel: gistLanguage(files),
			FirstFile:     firstFile(files),
		})
	}

	data.GistsTabItems = items
	data.GistsTabPage = page
	data.GistsTabTotalPages = totalPages
	return data
}

func (h *Handler) pageOrgProfile(w http.ResponseWriter, r *http.Request, org *model.Organization) {
	var viewerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		viewerID = &claims.UserID
	}
	repos, err := h.Services.Org.ListReposVisibleTo(r.Context(), org.ID, viewerID)
	if err != nil {
		slog.Warn("org profile: failed to load repositories", "org", org.Name, "error", err)
		repos = nil
	}
	members, err := h.Services.Org.ListMembers(r.Context(), org.ID)
	if err != nil {
		slog.Warn("org profile: failed to load members", "org", org.Name, "error", err)
		members = nil
	}
	if repos == nil {
		repos = []model.Repository{}
	}
	if members == nil {
		members = []model.OrgMember{}
	}

	canManage := false
	var viewerRole *model.OrgRole
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		canManage = h.Services.Org.IsOwner(r.Context(), org.ID, claims.UserID)
		viewerRole = roleAmong(members, claims.UserID)
	}

	isMember := viewerRole != nil || canManage
	if !isMember {
		members = nil
	}
	memberCount := len(members)
	tab := r.URL.Query().Get("tab")
	showAllRepos := tab == "repositories"
	showAllPeople := tab == "people" && isMember
	showPackages := tab == "packages"
	showTeams := tab == "teams" && isMember

	var confirm components.ConfirmFactors
	if showAllPeople && canManage {
		claims, _ := middleware.ClaimsFromContext(r.Context())
		confirm = h.confirmFactors(r, claims.UserID)
	}

	var people []model.OrgMember
	var peopleQuery string
	var peopleRole model.OrgRole
	if showAllPeople {
		peopleQuery = strings.TrimSpace(r.URL.Query().Get("q"))
		if peopleRole = model.OrgRole(r.URL.Query().Get("role")); !peopleRole.Valid() {
			peopleRole = ""
		}
		people = members
		if peopleQuery != "" || peopleRole != "" {
			if people, err = h.Services.Org.SearchMembers(r.Context(), org.ID, peopleQuery, peopleRole); err != nil {
				slog.Error("org profile: failed to search members", "org", org.Name, "error", err)
				h.ServerError(w, r)
				return
			}
		}
	}

	var pinned, recent []components.PinnedRepoData
	featuredLimit, recentLimit := 4, 4
	listed := repos
	var repoQuery, repoStatus string
	if showAllRepos {
		repoQuery = strings.TrimSpace(r.URL.Query().Get("q"))
		repoStatus = r.URL.Query().Get("status")
		listed = filterRepos(repos, repoQuery, repoStatus)
		featuredLimit, recentLimit = 0, len(listed)
	}
	highlights, err := h.Services.Org.RepoHighlights(r.Context(), listed, featuredLimit, recentLimit)
	if err != nil {
		slog.Warn("org profile: failed to rank repositories", "org", org.Name, "error", err)
	} else {
		pinned = repoCards(highlights.Featured)
		recent = repoCards(highlights.Recent)
	}

	var packagesTab view.OwnerPackagesData
	if showPackages {
		if packagesTab, err = h.ownerPackagesData(r, org.Name); err != nil {
			slog.Error("org profile: failed to load packages", "org", org.Name, "error", err)
			h.ServerError(w, r)
			return
		}
	}

	var teams []model.Team
	if isMember {
		if teams, err = h.Services.Team.List(r.Context(), org.ID, *viewerID); err != nil {
			slog.Error("org profile: failed to load teams", "org", org.Name, "error", err)
			h.ServerError(w, r)
			return
		}
	}

	var profileReadme template.HTML
	for _, repo := range repos {
		if !showAllRepos && !showAllPeople && !showPackages && !showTeams && repo.Name == org.Name && !repo.Private {
			profileReadme = h.Services.Code.GetProfileReadme(r.Context(), h.embeddedRefs(r.Context(), &repo, viewerID), repo.DefaultBranch)
			break
		}
	}

	packageCount := packagesTab.Total
	if !showPackages {
		packageCount = h.ownerPackageCount(r.Context(), org.Name, viewerID)
	}

	active := "overview"
	switch {
	case showAllRepos:
		active = "repositories"
	case showAllPeople:
		active = "people"
	case showPackages:
		active = "packages"
	case showTeams:
		active = "teams"
	}
	base := basePage(r, h.Services)
	base.OwnerContext, base.OwnerIsOrg = org.Name, true
	r = withKnownAvatars(h.withAvatars(r, memberNames(members)...), map[string]string{org.Name: org.AvatarKey})
	h.render(w, r, pages.Org(view.OrgData{
		BasePage: base,
		Tabs: view.OrgSubnavInfo{
			Active: active, OrgName: org.Name, IsMember: isMember, CanManage: canManage,
			Repos: len(repos), Packages: packageCount, People: memberCount, Teams: len(teams),
		},
		Org:           *org,
		Repos:         repos,
		Members:       members,
		MemberCount:   memberCount,
		CanManage:     canManage,
		ProfileReadme: profileReadme,
		PinnedRepos:   pinned,
		RecentRepos:   recent,
		ShowAllRepos:  showAllRepos,
		RepoQuery:     repoQuery,
		RepoStatus:    repoStatus,
		ShowAllPeople: showAllPeople,
		People:        people,
		PeopleQuery:   peopleQuery,
		PeopleRole:    peopleRole,
		ShowPackages:  showPackages,
		ShowTeams:     showTeams,
		Teams:         teams,
		Packages:      packagesTab,
		TopLangs:      langBarItems(h.Services.Language.AggregateForOrg(r.Context(), repos, 5)),
		ViewerRole:    viewerRole,
		Confirm:       confirm,
	}))
}

func roleAmong(members []model.OrgMember, userID int64) *model.OrgRole {
	for _, m := range members {
		if m.UserID == userID {
			return &m.Role
		}
	}
	return nil
}

func filterRepos(repos []model.Repository, q, status string) []model.Repository {
	lq := strings.ToLower(q)
	out := make([]model.Repository, 0, len(repos))
	for _, repo := range repos {
		if status == "public" && repo.Private || status == "private" && !repo.Private {
			continue
		}
		if strings.Contains(strings.ToLower(repo.Name), lq) || strings.Contains(strings.ToLower(repo.Description), lq) {
			out = append(out, repo)
		}
	}
	return out
}

func repoCard(repo model.Repository, lang string, stars int) components.PinnedRepoData {
	return components.PinnedRepoData{
		OwnerName:     repo.OwnerName,
		Name:          repo.Name,
		Description:   repo.Description,
		Language:      lang,
		LanguageColor: components.LangColor(lang),
		Stars:         stars,
		Private:       repo.Private,
		UpdatedAt:     repo.UpdatedAt,
	}
}

// Org cards read only the cached column: the repositories tab renders every
// repo, and a tree walk per uncached repo would stall the page.
func repoCards(repos []model.RepositoryWithStats) []components.PinnedRepoData {
	out := make([]components.PinnedRepoData, 0, len(repos))
	for _, r := range repos {
		lang := ""
		if r.PrimaryLanguage != nil {
			lang = *r.PrimaryLanguage
		}
		out = append(out, repoCard(r.Repository, lang, r.StarCount))
	}
	return out
}

func langBarItems(pcts []service.LangPercent) []components.LangBarItem {
	out := make([]components.LangBarItem, 0, len(pcts))
	for _, p := range pcts {
		out = append(out, components.LangBarItem{
			Name:    p.Name,
			Percent: p.Percent,
			Color:   components.LangColor(p.Name),
		})
	}
	return out
}

const orgListRepoLimit = 3

func (h *Handler) PageOrganizations(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	memberships, err := h.Services.Org.ListMembershipsForUser(r.Context(), claims.UserID)
	if err != nil {
		slog.Warn("organizations: failed to load memberships", "user_id", claims.UserID, "error", err)
		memberships = nil
	}

	teams, err := h.Services.Team.ListForUser(r.Context(), claims.UserID)
	if err != nil {
		slog.Warn("organizations: failed to load teams", "user_id", claims.UserID, "error", err)
	}
	teamsByOrg := map[int64][]model.Team{}
	for _, t := range teams {
		teamsByOrg[t.OrgID] = append(teamsByOrg[t.OrgID], t)
	}

	entries := make([]view.OrgListEntry, 0, len(memberships))
	var shownIDs []int64
	for _, m := range memberships {
		count, err := h.Services.Org.CountMembers(r.Context(), m.Org.ID)
		if err != nil {
			slog.Warn("organizations: failed to count members", "org_id", m.Org.ID, "error", err)
			count = 0
		}
		repos, err := h.Services.Org.ListReposVisibleTo(r.Context(), m.Org.ID, &claims.UserID)
		if err != nil {
			slog.Error("organizations: failed to load repositories", "org_id", m.Org.ID, "error", err)
			h.ServerError(w, r)
			return
		}
		sort.SliceStable(repos, func(i, j int) bool { return repos[i].UpdatedAt.After(repos[j].UpdatedAt) })
		recent := repos[:min(len(repos), orgListRepoLimit)]
		for _, repo := range recent {
			shownIDs = append(shownIDs, repo.ID)
		}
		entries = append(entries, view.OrgListEntry{
			Org:         m.Org,
			Role:        m.Role,
			MemberCount: count,
			RepoCount:   len(repos),
			Repos:       recent,
			Teams:       teamsByOrg[m.Org.ID],
		})
	}
	openPRs, err := h.Services.Pull.CountOpenByRepoIDs(r.Context(), shownIDs, &claims.UserID)
	if err != nil {
		slog.Warn("organizations: failed to count open pull requests", "error", err)
	}
	for i := range entries {
		entries[i].OpenPRs = openPRs
	}

	base := withAccountSubnav(basePage(r, h.Services), "organizations", h.accountCounts(r.Context(), claims.UserID))
	keys := map[string]string{claims.Username: base.AvatarKey}
	for _, m := range memberships {
		keys[m.Org.Name] = m.Org.AvatarKey
	}
	h.render(w, withKnownAvatars(r, keys), pages.Organizations(view.OrgListData{
		BasePage: base,
		Entries:  entries,
	}))
}

func (h *Handler) PageOrgSettings(w http.ResponseWriter, r *http.Request) {
	orgName := chi.URLParam(r, "org")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	org, err := h.Services.Org.Get(r.Context(), orgName)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	if !h.Services.Org.IsOwner(r.Context(), org.ID, claims.UserID) {
		h.forbiddenSettings(w, r, claims.IsSuperadmin)
		return
	}

	members, err := h.Services.Org.ListMembers(r.Context(), org.ID)
	if err != nil {
		slog.Warn("org settings: failed to load members", "org", org.Name, "error", err)
	}

	repos, err := h.Services.Org.ListRepos(r.Context(), org.ID)
	if err != nil {
		slog.Warn("org settings: failed to count repositories", "org", org.Name, "error", err)
		repos = nil
	}

	orgID := org.ID
	auditEntries, _, err := h.Services.AuditLog.List(r.Context(), model.AuditFilter{
		TargetType: model.AuditTargetOrg,
		TargetID:   &orgID,
	}, 1, 25)
	if err != nil {
		slog.Warn("org settings: failed to load audit log", "org", org.Name, "error", err)
		auditEntries = nil
	}

	webhooks, err := h.Services.Webhook.ListByOrg(r.Context(), org.ID)
	if err != nil {
		slog.Warn("org settings: failed to load webhooks", "org", org.Name, "error", err)
	}
	if webhooks == nil {
		webhooks = []model.Webhook{}
	}

	teams, err := h.Services.Team.List(r.Context(), org.ID, claims.UserID)
	if err != nil {
		slog.Warn("org settings: failed to load teams", "org", org.Name, "error", err)
	}

	base := basePage(r, h.Services)
	base.OwnerContext, base.OwnerIsOrg = org.Name, true
	r = withKnownAvatars(r, map[string]string{org.Name: org.AvatarKey})
	h.render(w, r, pages.OrgSettings(view.OrgSettingsData{
		BasePage: base,
		Tabs: view.OrgSubnavInfo{
			Active: "settings", OrgName: org.Name, IsMember: true, CanManage: true,
			Repos: len(repos), Packages: h.ownerPackageCount(r.Context(), org.Name, &claims.UserID), People: len(members), Teams: len(teams),
		},
		ViewerRole:   roleAmong(members, claims.UserID),
		Org:          *org,
		MemberCount:  len(members),
		RepoCount:    len(repos),
		QuotaSummary: h.quotaSummary(r.Context(), service.QuotaOwner{OrgID: org.ID}),
		PackageUsage: h.packageUsage(r.Context(), service.QuotaOwner{OrgID: org.ID}),
		AuditEntries: auditEntries,
		Webhooks:     webhooks,
		CI:           h.orgSettingsCI(r.Context(), org),
		Runners:      h.orgSettingsRunners(r.Context(), org),
		Confirm:      h.confirmFactors(r, claims.UserID),
	}))
}

// The tab hides a zero, so a failed count costs only the number.
func (h *Handler) ownerPackageCount(ctx context.Context, ownerName string, viewerID *int64) int {
	packages, err := h.Services.Package.ListByOwner(ctx, ownerName, viewerID)
	if err != nil {
		slog.Warn("owner tabs: failed to count packages", "owner", ownerName, "error", err)
	}
	return len(packages)
}

// The path owner also gets the packages sitting in Repositories they can't read, so they can delete or re-link them.
func (h *Handler) ownerPackagesData(r *http.Request, ownerName string) (view.OwnerPackagesData, error) {
	viewer := viewerOf(r)
	all, err := h.Services.Package.ListByOwner(r.Context(), ownerName, viewer)
	if err != nil {
		return view.OwnerPackagesData{}, err
	}
	data := view.OwnerPackagesData{
		Owner:       ownerName,
		Total:       len(all),
		Type:        r.URL.Query().Get("type"),
		Repo:        r.URL.Query().Get("repo"),
		RepoOptions: view.OwnerPackageRepos(all),
	}
	data.Packages = view.FilterOwnerPackages(all, data.Type, data.Repo)
	if viewer != nil && h.Services.Package.IsPathOwner(r.Context(), ownerName, *viewer) {
		data.CanManage = true
		repos, err := h.Services.Repo.ListByOwnerVisibleTo(r.Context(), ownerName, viewer)
		if err != nil {
			return data, err
		}
		for _, repo := range repos {
			data.Targets = append(data.Targets, repo.Name)
		}
	}
	return data, nil
}
