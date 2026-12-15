package handler

import (
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// In-process cache of last lazy-parse times per repo to keep an empty
// dependency set from triggering a full manifest tree-walk on every page view.
var (
	depLazyParseTTL = time.Hour
	depLazyParsedMu sync.Mutex
	depLazyParsedAt = map[int64]time.Time{}
)

func shouldLazyParseDeps(repoID int64) bool {
	depLazyParsedMu.Lock()
	defer depLazyParsedMu.Unlock()
	if last, ok := depLazyParsedAt[repoID]; ok && time.Since(last) < depLazyParseTTL {
		return false
	}
	depLazyParsedAt[repoID] = time.Now()
	return true
}

func (h *Handler) PageDependencies(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	userID := viewerOf(r)

	deps, err := h.Services.Dependency.ListByRepo(r.Context(), repo.ID)
	if err != nil {
		slog.Error("dependency: failed to list dependencies", "repo_id", repo.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	scan, err := h.Services.Dependency.Scan(r.Context(), repo.ID)
	if err != nil {
		slog.Error("dependency: failed to load scan", "repo_id", repo.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	// Rows without a scan predate the revision record, so they are read again once to learn it.
	if (len(deps) == 0 || scan == nil) && shouldLazyParseDeps(repo.ID) {
		if parseErr := h.Services.Dependency.ParseAndStore(r.Context(), repo); parseErr != nil {
			slog.Warn("dependency: lazy parse failed", "repo_id", repo.ID, "error", parseErr)
		} else {
			refreshed, listErr := h.Services.Dependency.ListByRepo(r.Context(), repo.ID)
			if listErr != nil {
				slog.Warn("dependency: lazy re-list failed", "repo_id", repo.ID, "error", listErr)
			} else {
				deps = refreshed
			}
			if refreshedScan, scanErr := h.Services.Dependency.Scan(r.Context(), repo.ID); scanErr != nil {
				slog.Warn("dependency: lazy scan reload failed", "repo_id", repo.ID, "error", scanErr)
			} else {
				scan = refreshedScan
			}
		}
	}

	canManage := userID != nil && h.Services.Repo.CanManage(r.Context(), repo, *userID)

	feeds, err := h.Services.Advisory.FeedStatus(r.Context())
	if err != nil {
		slog.Error("dependency: failed to load advisory feeds", "error", err)
		h.ServerError(w, r)
		return
	}
	var verdicts []service.AdvisoryVerdict
	if len(feeds) > 0 && len(deps) > 0 {
		if verdicts, err = h.Services.Advisory.ForDependencies(r.Context(), deps); err != nil {
			slog.Error("dependency: failed to match advisories", "repo_id", repo.ID, "error", err)
			h.ServerError(w, r)
			return
		}
	}

	groups := groupDependencies(deps, verdicts, h.Services.Dependency.ManifestPaths(r.Context(), repo), repo, h.Cfg.Advisories)
	summary := advisorySummary(deps, verdicts, feeds, h.Cfg.Advisories)
	summary.PageURL = "/" + owner + "/" + repoName + "/network/dependencies"
	claims, signedIn := middleware.ClaimsFromContext(r.Context())
	summary.CanSync = signedIn && claims.IsSuperadmin
	if summary.FeedLoaded && len(deps) > 0 && r.URL.Query().Get("show") == "vulnerable" {
		summary.VulnerableOnly = true
		groups = vulnerableGroups(groups)
	}
	unsupported := ""
	if len(deps) == 0 {
		unsupported = h.Services.Dependency.UnsupportedManifest(r.Context(), repo)
	}

	h.render(w, r, pages.Dependencies(view.DependenciesData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "insights", canManage),
		Repo:     *repo,
		Owner:    owner,
		RepoName: repoName,
		Groups:   groups,

		UnsupportedManifest: unsupported,
		Revision:            dependencyRevision(scan, repo),
		Advisories:          summary,
	}))
}

func dependencyRevision(scan *model.DependencyScan, repo *model.Repository) view.DependencyRevision {
	if scan == nil {
		return view.DependencyRevision{}
	}
	short := scan.CommitSHA
	if len(short) > 7 {
		short = short[:7]
	}
	return view.DependencyRevision{
		SHA:       scan.CommitSHA,
		ShortSHA:  short,
		Branch:    scan.Branch,
		CommitURL: "/" + repo.OwnerName + "/" + repo.Name + "/commit/" + scan.CommitSHA,
		ScannedAt: scan.ScannedAt,
	}
}

// groupDependencies groups rows by manager; verdicts, aligned with deps, is nil while no advisory feed is loaded.
func groupDependencies(deps []model.RepoDependency, verdicts []service.AdvisoryVerdict, manifests map[string]string, repo *model.Repository, cfg config.AdvisoriesConfig) []components.DependencyGroupData {
	byMgr := map[string][]components.DependencyRow{}
	for i, d := range deps {
		registryURL, _ := service.RegistryURL(d.PackageMgr, d.Package, cfg)
		row := components.DependencyRow{Package: d.Package, Version: d.Version, IsDev: d.IsDev, RegistryURL: registryURL}
		if verdicts != nil {
			row.Advisory = dependencyAdvisory(d.PackageMgr, verdicts[i], cfg)
		}
		byMgr[d.PackageMgr] = append(byMgr[d.PackageMgr], row)
	}
	out := make([]components.DependencyGroupData, 0, len(byMgr))
	for mgr, rows := range byMgr {
		g := components.DependencyGroupData{
			PackageMgr:     mgr,
			Label:          manifestLabel(mgr),
			TracksDev:      mgr != "go",
			ShowAdvisories: verdicts != nil,
			Rows:           rows,
		}
		if path := manifests[mgr]; path != "" {
			g.Manifest = path
			g.ManifestURL = "/" + repo.OwnerName + "/" + repo.Name + "/blob/" + repo.DefaultBranch + "/" + path
		}
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PackageMgr < out[j].PackageMgr })
	return out
}

func dependencyAdvisory(mgr string, v service.AdvisoryVerdict, cfg config.AdvisoriesConfig) components.DependencyAdvisory {
	if !v.Checked {
		a := components.DependencyAdvisory{NotChecked: "Not checked"}
		switch v.Reason {
		case service.AdvisoryReasonNoVersion:
			a.NotCheckedTitle = "The manifest doesn't pin a version"
		case service.AdvisoryReasonRange:
			a.NotCheckedTitle, a.Range = "The version is a range", true
		case service.AdvisoryReasonNoFeed:
			eco := service.OSVEcosystem(mgr)
			if eco == "" {
				eco = mgr
			}
			a.NotChecked = "Not checked: no " + eco + " feed"
			a.NotCheckedTitle = "No " + eco + " advisory feed is loaded"
		case service.AdvisoryReasonUnparseable:
			a.NotCheckedTitle = "The version can't be read as one release of this ecosystem"
		default:
			a.NotCheckedTitle = "Versions of this package manager can't be compared"
		}
		return a
	}
	a := components.DependencyAdvisory{Checked: true, Severity: v.WorstSeverity(), Fix: v.Fix}
	for _, m := range v.Matches {
		item := components.DependencyAdvisoryItem{
			ID: m.OSVID, Summary: m.Summary, Severity: m.Severity, Affected: m.Affected, Fixed: m.Fixed,
		}
		if cfg.ExternalLinks {
			item.URL = "https://osv.dev/vulnerability/" + url.PathEscape(m.OSVID)
		}
		a.Items = append(a.Items, item)
	}
	return a
}

var severityOrder = []string{model.SeverityCritical, model.SeverityHigh, model.SeverityModerate, model.SeverityLow, model.SeverityUnknown}

// advisorySummary counts over every dependency, before any filter; advisories are counted once each by OSV id.
func advisorySummary(deps []model.RepoDependency, verdicts []service.AdvisoryVerdict, feeds []model.AdvisoryFeed, cfg config.AdvisoriesConfig) view.DependencyAdvisorySummary {
	s := view.DependencyAdvisorySummary{FeedLoaded: len(feeds) > 0, StaleAfter: cfg.StaleAfter}
	severityOf := map[string]string{}
	for _, v := range verdicts {
		if !v.Checked {
			s.NotChecked++
			continue
		}
		if len(v.Matches) > 0 {
			s.Vulnerable++
		}
		for _, m := range v.Matches {
			severityOf[m.OSVID] = m.Severity
		}
	}
	s.Advisories = len(severityOf)
	perSeverity := map[string]int{}
	for _, sev := range severityOf {
		perSeverity[sev]++
	}
	for _, sev := range severityOrder {
		if n := perSeverity[sev]; n > 0 {
			s.Severities = append(s.Severities, strconv.Itoa(n)+" "+sev)
		}
	}

	used := map[string]bool{}
	for _, d := range deps {
		used[d.PackageMgr] = true
	}
	var oldest time.Time
	for _, f := range feeds {
		if used[f.PackageMgr] && (oldest.IsZero() || f.SyncedAt.Before(oldest)) {
			oldest = f.SyncedAt
		}
	}
	if cfg.StaleAfter > 0 && !oldest.IsZero() && time.Since(oldest) > cfg.StaleAfter {
		s.StaleSince = oldest
	}
	return s
}

// vulnerableGroups keeps only rows with a matched advisory, and drops groups left empty.
func vulnerableGroups(groups []components.DependencyGroupData) []components.DependencyGroupData {
	out := groups[:0]
	for _, g := range groups {
		rows := g.Rows[:0]
		for _, r := range g.Rows {
			if len(r.Advisory.Items) > 0 {
				rows = append(rows, r)
			}
		}
		if len(rows) > 0 {
			g.Rows = rows
			out = append(out, g)
		}
	}
	return out
}

func manifestLabel(mgr string) string {
	switch mgr {
	case "go":
		return "go.mod"
	case "npm":
		return "package.json"
	case "pip":
		return "Python"
	case "cargo":
		return "Cargo.toml"
	case "rubygems":
		return "Gemfile"
	default:
		return mgr
	}
}
