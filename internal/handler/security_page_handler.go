package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// Answers the missing-repo 404 to anyone who cannot write, so the tab does not reveal itself.
func (h *Handler) securityRepo(w http.ResponseWriter, r *http.Request) (*model.Repository, service.RefView, int64, bool) {
	repo, err := h.Services.Repo.Get(r.Context(), chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	viewer := viewerOf(r)
	if err != nil || viewer == nil || !h.Services.Repo.CanWrite(r.Context(), repo, *viewer) {
		h.NotFound(w, r)
		return nil, service.RefView{}, 0, false
	}
	refs, ok := h.refView(w, r, repo)
	return repo, refs, *viewer, ok
}

func (h *Handler) securityAlert(w http.ResponseWriter, r *http.Request, repo *model.Repository, refs service.RefView) (*model.SecretScanAlert, bool) {
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		h.NotFound(w, r)
		return nil, false
	}
	alert, err := h.Services.SecretAlert.Get(r.Context(), refs, number)
	if errors.Is(err, service.ErrSecretAlertNotFound) {
		h.NotFound(w, r)
		return nil, false
	}
	if err != nil {
		slog.Error("security: load alert failed", "repo_id", repo.ID, "number", number, "error", err)
		h.ServerError(w, r)
		return nil, false
	}
	return alert, true
}

func (h *Handler) PageSecurityAlerts(w http.ResponseWriter, r *http.Request) {
	repo, refs, _, ok := h.securityRepo(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	state := model.SecretAlertOpen
	switch q := r.URL.Query().Get("state"); q {
	case model.SecretAlertClosed, model.SecretAlertBlocked:
		state = q
	}
	typeID := r.URL.Query().Get("type")
	types, known := h.secretTypeOptions(ctx, repo.ID, typeID)
	if !known {
		typeID = ""
	}
	page := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}

	alerts, total, err := h.Services.SecretAlert.List(ctx, refs, state, typeID, page)
	if err != nil {
		slog.Error("security: list alerts failed", "repo_id", repo.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	counts := map[string]int{state: total}
	for _, st := range []string{model.SecretAlertOpen, model.SecretAlertBlocked, model.SecretAlertClosed} {
		if st == state {
			continue
		}
		_, counts[st], err = h.Services.SecretAlert.List(ctx, refs, st, typeID, 1)
		if err != nil {
			slog.Error("security: count alerts failed", "repo_id", repo.ID, "error", err)
			h.ServerError(w, r)
			return
		}
	}

	base := "/" + repo.OwnerName + "/" + repo.Name + "/security/secrets"
	canManage := h.canManageRepo(r, repo)
	data := view.SecretAlertsData{
		BasePage: h.withRepoSubnav(ctx, basePage(r, h.Services), repo, "security", canManage),
		Owner:    repo.OwnerName, RepoName: repo.Name,
		State: state, Type: typeID, TypeOptions: types, Page: page, PushProtection: h.Cfg.SecretScanning.PushProtection,
		RulesURL:      h.secretRulesURL(r, repo),
		CanScan:       canManage,
		ScanURL:       "/" + repo.OwnerName + "/" + repo.Name + "/security/scan",
		OpenTabURL:    securityListURL(base, model.SecretAlertOpen, typeID, 1),
		BlockedTabURL: securityListURL(base, model.SecretAlertBlocked, typeID, 1),
		ClosedTabURL:  securityListURL(base, model.SecretAlertClosed, typeID, 1),
		OpenCount:     counts[model.SecretAlertOpen],
		BlockedCount:  counts[model.SecretAlertBlocked],
		ClosedCount:   counts[model.SecretAlertClosed],
	}

	scan, err := h.Services.SecretScan.HistoryScan(ctx, repo.ID)
	if err != nil {
		slog.Error("security: read history scan state failed", "repo_id", repo.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	data.HistoryFailed = scan.State == "failed"
	data.HistoryScanning = scan.State != "done" && !data.HistoryFailed
	data.HistoryIncomplete = scan.State == "done" && scan.Incomplete
	if scan.State == "done" && !scan.Incomplete && scan.LastRun != nil {
		data.HistoryCheckedAt = *scan.LastRun
	}

	names := newUsernameCache(h.Services.User)
	for _, a := range alerts {
		data.Rows = append(data.Rows, h.securityRow(ctx, repo, refs, a, names))
	}
	if page > 1 {
		data.PrevURL = securityListURL(base, state, typeID, page-1)
	}
	if page*25 < total {
		data.NextURL = securityListURL(base, state, typeID, page+1)
	}
	h.render(w, r, pages.SecurityAlerts(data))
}

func (h *Handler) secretTypeOptions(ctx context.Context, repoID int64, selected string) (options []view.SecretTypeOption, known bool) {
	add := func(id, label string) {
		options = append(options, view.SecretTypeOption{Value: id, Label: label, Selected: id == selected})
		known = known || id == selected
	}
	for _, t := range view.SecretTypes {
		add(t.ID, t.Label)
	}
	custom, err := h.Services.SecretRule.CustomTypes(ctx, repoID)
	if err != nil {
		slog.Error("security: load custom rule names failed", "repo_id", repoID, "error", err)
	}
	for _, r := range custom {
		add(secretscan.CustomType(r.ID), r.Name)
	}
	return options, known
}

func securityListURL(base, state, typeID string, page int) string {
	q := []string{"state=" + state}
	if typeID != "" {
		q = append(q, "type="+typeID)
	}
	if page > 1 {
		q = append(q, "page="+strconv.Itoa(page))
	}
	return base + "?" + strings.Join(q, "&")
}

// A writer cannot open the settings, so they get the read-only list.
func (h *Handler) secretRulesURL(r *http.Request, repo *model.Repository) string {
	base := "/" + repo.OwnerName + "/" + repo.Name
	if h.canManageRepo(r, repo) {
		return base + "/settings" + secretRulesAnchor
	}
	return base + "/security/rules"
}

const secretRulesAnchor = "#secret-scanning"

func (h *Handler) canManageRepo(r *http.Request, repo *model.Repository) bool {
	viewer := viewerOf(r)
	return viewer != nil && h.Services.Repo.CanManage(r.Context(), repo, *viewer)
}

func (h *Handler) securityRow(ctx context.Context, repo *model.Repository, refs service.RefView, a model.SecretScanAlert, names *usernameCache) view.SecretAlertRow {
	row := view.SecretAlertRow{
		Number:      a.Number,
		URL:         "/" + repo.OwnerName + "/" + repo.Name + "/security/secrets/" + strconv.Itoa(a.Number),
		TypeLabel:   view.SecretTypeLabel(a.TypeName()),
		Hint:        view.SecretHintDisplay(a.SecretType, a.SecretHint),
		Closed:      a.State == model.SecretAlertClosed,
		Blocked:     a.Blocked,
		AutoRevoked: a.AutoRevoked,
		Incomplete:  a.Incomplete,
		DetectedAt:  a.CreatedAt,
	}
	if row.Closed {
		row.ResolutionLabel = view.SecretResolutionLabel(a.Resolution)
		if a.Resolution == model.SecretResolutionRuleChanged {
			row.ResolutionLabel = "Closed by a rule change"
		}
		if a.ResolvedAt != nil {
			row.ClosedAt = *a.ResolvedAt
		}
		if a.ResolvedBy != nil {
			row.ClosedBy = names.get(ctx, *a.ResolvedBy)
		}
	}
	locs, err := h.Services.SecretAlert.Locations(ctx, refs, a.ID)
	if err != nil {
		slog.Warn("security: load locations failed", "alert_id", a.ID, "error", err)
	}
	if loc := primaryLocation(locs); loc != nil {
		row.Location = locationText(loc)
		if loc.FilePath != "" && hasCommit(loc.CommitSHA) {
			row.CommitShort = view.ShortSHA(loc.CommitSHA)
			row.CommitURL = "/" + repo.OwnerName + "/" + repo.Name + "/commit/" + loc.CommitSHA
		}
	}
	if evs, err := h.Services.SecretAlert.Events(ctx, refs, a.ID); err == nil {
		if ev := firstSighting(evs); ev != nil && ev.ActorID != nil {
			row.Pusher = names.get(ctx, *ev.ActorID)
		}
	}
	return row
}

// A refused web edit has the all-zero SHA, which names no commit.
func hasCommit(sha string) bool { return sha != "" && sha != plumbing.ZeroHash.String() }

// locationText names no file for a commit that went with a deleted pull request.
func locationText(l *model.SecretScanLocation) string {
	if l.FilePath == "" {
		return "in a deleted pull request"
	}
	return l.FilePath + ":" + strconv.Itoa(l.LineNumber)
}

func primaryLocation(locs []model.SecretScanLocation) *model.SecretScanLocation {
	var best *model.SecretScanLocation
	rank := func(l *model.SecretScanLocation) int {
		switch {
		case l == nil:
			return 0
		case l.FilePath == "":
			return 1
		case !l.ReachedRef:
			return 2
		}
		return 3
	}
	for i := range locs {
		if rank(&locs[i]) > rank(best) {
			best = &locs[i]
		}
	}
	return best
}

func firstSighting(evs []model.SecretScanEvent) *model.SecretScanEvent {
	for i := range evs {
		if evs[i].Kind == model.SecretEventFound || evs[i].Kind == model.SecretEventBlocked {
			return &evs[i]
		}
	}
	return nil
}

func (h *Handler) PageSecurityAlert(w http.ResponseWriter, r *http.Request) {
	repo, refs, _, ok := h.securityRepo(w, r)
	if !ok {
		return
	}
	alert, ok := h.securityAlert(w, r, repo, refs)
	if !ok {
		return
	}
	ctx := r.Context()
	base := "/" + repo.OwnerName + "/" + repo.Name
	names := newUsernameCache(h.Services.User)

	locs, err := h.Services.SecretAlert.Locations(ctx, refs, alert.ID)
	if err != nil {
		slog.Error("security: load locations failed", "alert_id", alert.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	events, err := h.Services.SecretAlert.Events(ctx, refs, alert.ID)
	if err != nil {
		slog.Error("security: load events failed", "alert_id", alert.ID, "error", err)
		h.ServerError(w, r)
		return
	}

	data := view.SecretAlertData{
		BasePage:      h.withRepoSubnav(ctx, basePage(r, h.Services), repo, "security", h.canManageRepo(r, repo)),
		Owner:         repo.OwnerName,
		RepoName:      repo.Name,
		ListURL:       base + "/security/secrets",
		ActionURL:     base + "/security/secrets/" + strconv.Itoa(alert.Number),
		Number:        alert.Number,
		TypeID:        alert.TypeName(),
		TypeLabel:     view.SecretTypeLabel(alert.TypeName()),
		Hint:          view.SecretHintDisplay(alert.SecretType, alert.SecretHint),
		Closed:        alert.State == model.SecretAlertClosed,
		Blocked:       alert.Blocked,
		AutoRevoked:   alert.AutoRevoked,
		Incomplete:    alert.Incomplete,
		CanAllow:      alert.SecretType != model.SecretTypeCloudzillaToken,
		CanReopen:     alert.Resolution != model.SecretResolutionRuleChanged,
		RulesURL:      h.secretRulesURL(r, repo),
		DetectedAt:    alert.CreatedAt,
		DefaultBranch: repo.DefaultBranch,
	}
	if data.Closed {
		data.ResolutionLabel = view.SecretResolutionLabel(alert.Resolution)
	}

	if first := firstSighting(events); first != nil {
		data.Ref = first.Ref
		if first.ActorID != nil {
			data.Pusher = names.get(ctx, *first.ActorID)
		}
	}
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Kind == model.SecretEventBlocked {
			data.BlockedAt = events[i].CreatedAt
			if events[i].ActorID != nil {
				data.BlockedBy = names.get(ctx, *events[i].ActorID)
			}
			break
		}
	}
	for _, ev := range events {
		data.Events = append(data.Events, h.securityEvent(ctx, repo, ev, names))
	}
	data.Events = view.FoldBlockedEvents(data.Events)

	for _, l := range locs {
		lv := view.SecretLocationView{Text: locationText(&l)}
		if l.FilePath == "" {
			data.Locations = append(data.Locations, lv)
			continue
		}
		if hasCommit(l.CommitSHA) {
			lv.CommitShort = view.ShortSHA(l.CommitSHA)
			lv.CommitURL = base + "/commit/" + l.CommitSHA
		}
		data.Locations = append(data.Locations, lv)
		if data.OnDefaultBranch || !hasCommit(l.CommitSHA) {
			continue
		}
		if on, err := h.Services.Code.CommitOnBranch(ctx, refs, l.CommitSHA, repo.DefaultBranch); err == nil && on {
			data.OnDefaultBranch = true
			data.DefaultCommit = view.ShortSHA(l.CommitSHA)
			data.DefaultCommitURL = base + "/commit/" + l.CommitSHA
		}
	}

	if loc := primaryLocation(locs); loc != nil && loc.FilePath == "" {
		data.Snippet = view.SecretSnippetView{Path: "In a deleted pull request", Gone: true}
	} else if loc != nil && !hasCommit(loc.CommitSHA) {
		data.Snippet = view.SecretSnippetView{Path: loc.FilePath, NoCommit: true}
	} else if loc != nil {
		data.CommitShort = view.ShortSHA(loc.CommitSHA)
		data.CommitURL = base + "/commit/" + loc.CommitSHA
		data.Snippet = h.securitySnippet(ctx, refs, repo, alert, *loc)
	} else {
		data.Snippet.Gone = true
	}
	data.HowToFix = view.SecretHowToFix(alert.SecretType, !data.Snippet.NoCommit)
	h.render(w, r, pages.SecurityAlert(data))
}

func (h *Handler) securitySnippet(ctx context.Context, refs service.RefView, repo *model.Repository, alert *model.SecretScanAlert, loc model.SecretScanLocation) view.SecretSnippetView {
	out := view.SecretSnippetView{
		Path:        loc.FilePath,
		CommitShort: view.ShortSHA(loc.CommitSHA),
		FileURL:     "/" + repo.OwnerName + "/" + repo.Name + "/blob/" + loc.CommitSHA + "/" + loc.FilePath + "#L" + strconv.Itoa(loc.LineNumber),
	}
	rules, err := h.Services.SecretRule.ForSnippets(ctx, repo.ID)
	if err != nil {
		slog.Error("security: load rules failed", "repo_id", repo.ID, "error", err)
		rules = secretscan.Default()
	}
	snip, err := h.Services.Code.SecretSnippet(ctx, refs, rules, alert, loc)
	if err != nil {
		if !errors.Is(err, service.ErrCommitGone) {
			slog.Warn("security: read snippet failed", "alert_id", alert.ID, "error", err)
		}
		out.Gone = true
		return out
	}
	for _, l := range snip.Lines {
		out.Lines = append(out.Lines, view.SecretSnippetViewLine{Number: l.Number, Secret: l.Secret, Before: l.Before, Mask: l.Mask, After: l.After})
	}
	return out
}

func (h *Handler) securityEvent(ctx context.Context, repo *model.Repository, ev model.SecretScanEvent, names *usernameCache) view.SecretEventView {
	out := view.SecretEventView{Kind: ev.Kind, Ref: ev.Ref, Detail: ev.Detail, When: ev.CreatedAt}
	if hasCommit(ev.CommitSHA) {
		out.CommitShort = view.ShortSHA(ev.CommitSHA)
		out.CommitURL = "/" + repo.OwnerName + "/" + repo.Name + "/commit/" + ev.CommitSHA
	}
	if ev.ActorID != nil {
		out.Actor = names.get(ctx, *ev.ActorID)
		out.ActorURL = "/" + out.Actor
	}
	if ev.Kind == model.SecretEventClosed || ev.Kind == model.SecretEventAllowed {
		out.Detail = strings.ToLower(view.SecretResolutionLabel(ev.Detail))
	}
	return out
}

type usernameCache struct {
	users *service.UserService
	seen  map[int64]string
}

func newUsernameCache(users *service.UserService) *usernameCache {
	return &usernameCache{users: users, seen: map[int64]string{}}
}

func (c *usernameCache) get(ctx context.Context, id int64) string {
	if name, ok := c.seen[id]; ok {
		return name
	}
	name := "a deleted user"
	if u, err := c.users.GetByID(ctx, id); err == nil {
		name = u.Username
	}
	c.seen[id] = name
	return name
}
