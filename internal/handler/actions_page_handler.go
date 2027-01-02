package handler

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/codeurl"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/timefmt"
)

const (
	actionsPageSize = 20
)

var runFilterStatuses = []model.CIStatus{
	model.CIStatusWaiting, model.CIStatusQueued, model.CIStatusRunning,
	model.CIStatusSuccess, model.CIStatusFailure, model.CIStatusCancelled,
}

var runFilterEvents = []string{model.RunEventPush, model.RunEventPull, model.RunEventQueue, model.RunEventSchedule, "manual"}

func shortSHA(sha string) string { return sha[:min(7, len(sha))] }

func actionsBase(repo *model.Repository) string {
	return "/" + repo.OwnerName + "/" + repo.Name + "/actions"
}

// runRefName is the base branch for a merge queue's Run, whose own ref nobody knows.
func runRefName(run *model.WorkflowRun, refs service.RunRefs) string {
	if run.Event == model.RunEventQueue && run.PullRequestID != nil {
		return refs.PullBases[*run.PullRequestID]
	}
	return shortRef(run.Ref)
}

func shortRef(ref string) string {
	return strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/tags/")
}

func runDuration(run *model.WorkflowRun) string {
	if run.StartedAt == nil {
		return "—"
	}
	return spanText(*run.StartedAt, run.FinishedAt)
}

func spanText(start time.Time, end *time.Time) string {
	to := time.Now()
	if end != nil {
		to = *end
	}
	return formatDuration(to.Sub(start))
}

func formatDuration(d time.Duration) string {
	s := int(d.Round(time.Second).Seconds())
	switch {
	case s < 0:
		s = 0
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm %02ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh %02dm", s/3600, s%3600/60)
}

func runTrigger(run *model.WorkflowRun, refs service.RunRefs) (text string, pull int, by string) {
	who := "a user"
	if run.TriggerUserID != nil {
		if n, ok := refs.Users[*run.TriggerUserID]; ok {
			who = n
		}
	}
	switch {
	case run.PullRequestID != nil && refs.PullNumbers[*run.PullRequestID] > 0:
		return "", refs.PullNumbers[*run.PullRequestID], who
	case run.Event == model.RunEventDispatch:
		return "Manual run by " + who, 0, ""
	case run.Event == model.RunEventSchedule:
		return "Scheduled", 0, ""
	}
	return "Push by " + who, 0, ""
}

func (h *Handler) onlineRunners(ctx context.Context, repoID int64) (online []model.CIRunner, registered bool) {
	var all []model.CIRunner
	if inst, err := h.Services.CIRunner.ListInstanceRunners(ctx); err == nil {
		all = append(all, inst...)
	}
	if own, err := h.Services.CIRunner.ListRepoRunners(ctx, repoID); err == nil {
		all = append(all, own...)
	}
	if repo, err := h.Services.Repo.GetByID(ctx, repoID); err == nil && repo.OrgID != 0 {
		if org, err := h.Services.CIRunner.ListOrgRunners(ctx, repo.OrgID); err == nil {
			all = append(all, org...)
		}
	}
	now := time.Now()
	for _, r := range all {
		if r.RevokedAt != nil {
			continue
		}
		registered = true
		if runnerStatus(r, now) == "online" {
			online = append(online, r)
		}
	}
	return online, registered
}

func noRunner(job model.WorkflowJob, online []model.CIRunner) (label string, tooOld bool) {
	for _, r := range online {
		if len(job.RunsOn) > 0 && isSubset(job.RunsOn, r.Labels) {
			if r.Protocol >= job.RunnerProtocol {
				return "", false
			}
			tooOld = true
		}
	}
	if tooOld {
		return "", true
	}
	var missing []string
	for _, l := range job.RunsOn {
		if !slices.ContainsFunc(online, func(r model.CIRunner) bool { return slices.Contains(r.Labels, l) }) {
			missing = append(missing, l)
		}
	}
	if len(missing) == 0 {
		missing = job.RunsOn
	}
	return strings.Join(missing, ", "), false
}

func isSubset(want, have []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}

// runDisplay tells the reasons a Run waits apart, for RunStatusIcon and RunStatusLabel.
func runDisplay(run *model.WorkflowRun, jobs []model.WorkflowJob) string {
	switch {
	case run.AwaitsApproval():
		return "approval"
	case run.AwaitsDeployment():
		if slices.ContainsFunc(jobs, func(j model.WorkflowJob) bool { return j.AwaitsReview() }) {
			return "review"
		}
		return "timer"
	}
	return string(run.Status)
}

func jobDisplay(run *model.WorkflowRun, job *model.WorkflowJob) string {
	switch {
	case job.Status != model.CIStatusWaiting:
	case run.AwaitsApproval():
		return "approval"
	case job.AwaitsReview():
		return "review"
	case job.AtGate():
		return "timer"
	}
	return string(job.Status)
}

func (h *Handler) PageActions(w http.ResponseWriter, r *http.Request) {
	h.pageActions(w, r, false, nil)
}

// With ci.enabled off the Actions routes do not exist, so this keeps showing the commit statuses external CI posts.
func (h *Handler) PageChecks(w http.ResponseWriter, r *http.Request) {
	if h.Cfg.CI.Enabled {
		target := "/" + chi.URLParam(r, "owner") + "/" + chi.URLParam(r, "repo") + "/actions"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusMovedPermanently)
		return
	}
	h.pageActions(w, r, true, nil)
}

// refused is a posted Run workflow form that did not start a Run: the page shows it again, open.
func (h *Handler) pageActions(w http.ResponseWriter, r *http.Request, legacy bool, refused *dispatchForm) {
	owner, repoName := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	seen, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	ctx := r.Context()
	viewer := viewerOf(r)
	canWrite := viewer != nil && h.Services.Repo.CanWrite(ctx, repo, *viewer)
	canManage := viewer != nil && h.Services.Repo.CanManage(ctx, repo, *viewer)
	q := r.URL.Query()

	filter := view.ActionsFilter{Source: view.SourceWorkflows, Workflow: q.Get("workflow"), Branch: q.Get("branch")}
	if q.Get("source") == view.SourceStatuses || legacy {
		filter.Source = view.SourceStatuses
	}
	if s := model.CIStatus(q.Get("status")); slices.Contains(runFilterStatuses, s) {
		filter.Status = string(s)
	}
	if e := q.Get("event"); slices.Contains(runFilterEvents, e) {
		filter.Event = e
	}
	page := 1
	if p, err := strconv.Atoi(q.Get("page")); err == nil && p > 0 {
		page = p
	}

	data := view.ActionsData{
		BasePage: h.withRepoSubnav(ctx, basePage(r, h.Services), repo, "actions", canManage),
		Owner:    owner, RepoName: repoName, Filter: filter, Page: page, CanWrite: canWrite, CanManage: canManage, Legacy: legacy,
		Flash:        actionsErrorText(r),
		StatusAPIURL: h.Cfg.Server.BaseURL + "/api/v1/repos/" + owner + "/" + repoName + "/statuses/<sha>",
	}
	listBase := actionsBase(repo)
	if legacy {
		listBase = "/" + owner + "/" + repoName + "/checks"
	}
	data.StatusesURL = actionsBase(repo) + "?source=" + view.SourceStatuses
	if on, err := h.Services.WorkflowRun.RepoCIEnabled(ctx, repo.ID); err == nil {
		data.RepoCIOff = !on
	}

	pageURL := func(n int) string {
		v := url.Values{}
		for k, val := range map[string]string{"source": q.Get("source"), "workflow": filter.Workflow, "branch": filter.Branch,
			"status": filter.Status, "event": filter.Event} {
			if val != "" && (k != "source" || val != view.SourceWorkflows) {
				v.Set(k, val)
			}
		}
		if n > 1 {
			v.Set("page", strconv.Itoa(n))
		}
		if len(v) == 0 {
			return listBase
		}
		return listBase + "?" + v.Encode()
	}

	if filter.Source == view.SourceStatuses {
		commits, more, err := h.Services.CommitStatus.ListRecentCommits(ctx, seen, page, actionsPageSize)
		if err != nil {
			slog.Error("PageActions: ListRecentCommits failed", "owner", owner, "repo", repoName, "error", err)
			h.ServerError(w, r)
			return
		}
		data.Commits = commits
		if page > 1 {
			data.PrevURL = pageURL(page - 1)
		}
		if more {
			data.NextURL = pageURL(page + 1)
		}
		h.render(w, r, pages.Actions(data))
		return
	}

	runs, more, err := h.Services.WorkflowRun.ListRunsPage(ctx, seen, model.RunFilter{
		WorkflowPath: filter.Workflow, Branch: filter.Branch, Status: model.CIStatus(filter.Status), Event: filter.Event,
	}, page, actionsPageSize)
	if err != nil {
		slog.Error("PageActions: list runs failed", "owner", owner, "repo", repoName, "error", err)
		h.ServerError(w, r)
		return
	}
	if page > 1 {
		data.PrevURL = pageURL(page - 1)
	}
	if more {
		data.NextURL = pageURL(page + 1)
	}
	if facets, err := h.Services.WorkflowRun.RunFacets(ctx, seen); err == nil {
		data.Facets = facets
		data.HasRuns = len(facets.Workflows) > 0
	}
	h.fillRunRows(ctx, seen, repo, runs, &data)
	if has, err := h.Services.WorkflowRun.HasEnvironments(ctx, repo.ID); err != nil {
		slog.Warn("PageActions: environments", "repo_id", repo.ID, "error", err)
	} else if has {
		data.EnvironmentsURL = environmentsURL(repo)
	}
	if canManage {
		_, registered := h.onlineRunners(ctx, repo.ID)
		data.NoRunner = !registered
	}
	if canWrite && !data.RepoCIOff {
		d := &view.DispatchData{Default: repo.DefaultBranch, Ref: repo.DefaultBranch, Action: actionsBase(repo) + "/dispatch",
			FieldsURL: actionsBase(repo) + "/dispatch/fields"}
		d.Workflows = h.Services.WorkflowRun.DispatchableWorkflows(ctx, repo)
		if refused != nil {
			d.Workflow, d.Ref, d.Fields, d.Open = refused.file, refused.ref, refused.fields, true
		} else if len(d.Workflows) > 0 {
			d.Workflow = path.Base(d.Workflows[0].Path)
			d.Fields = view.DispatchFields{For: dispatchFieldsFor(d.Workflow, d.Ref), Fields: dispatchFields(d.Workflows[0].Inputs, nil, nil)}
		}
		d.Branches, d.Tags = h.Services.WorkflowRun.DispatchRefs(ctx, seen)
		data.Dispatch = d
	}
	if !data.HasRuns {
		data.HasWorkflowFiles = h.Services.WorkflowRun.HasWorkflowFiles(ctx, repo)
	}
	if canWrite {
		data.NewWorkflowURL = codeurl.Path(owner, repoName, "new", repo.DefaultBranch, ".cloudzilla/workflows") + "?filename=ci.yml"
	}
	data.Failure = h.parseFailure(ctx, repo, runs)
	if refused != nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
	}
	h.render(w, r, pages.Actions(data))
}

func (h *Handler) parseFailure(ctx context.Context, repo *model.Repository, runs []model.WorkflowRun) *view.ParseFailureBanner {
	seen := map[string]bool{}
	for _, run := range runs {
		if seen[run.WorkflowPath] {
			continue
		}
		seen[run.WorkflowPath] = true
		if run.Error != "" && run.Status == model.CIStatusFailure {
			return &view.ParseFailureBanner{File: path.Base(run.WorkflowPath), URL: actionsBase(repo) + "/runs/" + strconv.Itoa(run.Number),
				SHA: run.SHA, Ref: runRefName(&run, h.Services.WorkflowRun.LoadRunRefs(ctx, []model.WorkflowRun{run})), SourceError: h.Services.WorkflowRun.OnlySourcesFailed(&run)}
		}
	}
	return nil
}

func (h *Handler) fillRunRows(ctx context.Context, seen service.RefView, repo *model.Repository, runs []model.WorkflowRun, data *view.ActionsData) {
	refs := h.Services.WorkflowRun.LoadRunRefs(ctx, runs)
	shas := make([]string, 0, len(runs))
	for _, r := range runs {
		shas = append(shas, r.SHA)
	}
	subjects := h.Services.Code.CommitSubjects(ctx, seen, shas)
	online, _ := h.onlineRunners(ctx, repo.ID)
	for i := range runs {
		run := &runs[i]
		var held []model.WorkflowJob
		if run.AwaitsDeployment() {
			var err error
			if held, err = h.Services.WorkflowRun.ListJobs(ctx, run.ID); err != nil {
				slog.Warn("actions: list jobs of a waiting run", "run", run.ID, "error", err)
			}
		}
		row := view.RunRow{
			Number: run.Number, URL: actionsBase(repo) + "/runs/" + strconv.Itoa(run.Number), Title: subjects[run.SHA],
			WorkflowName: run.WorkflowName, Status: runDisplay(run, held), Ref: runRefName(run, refs), SHA: shortSHA(run.SHA),
			SHAURL: codeurl.Path(repo.OwnerName, repo.Name, "commit", run.SHA, ""), Duration: runDuration(run),
			CanApprove: data.CanWrite && run.AwaitsApproval(),
		}
		if row.Title == "" {
			row.Title = run.WorkflowName
		}
		row.Trigger, row.PullNumber, row.PullBy = runTrigger(run, refs)
		row.Queue = run.Event == model.RunEventQueue
		if row.PullNumber > 0 {
			row.PullURL = "/" + repo.OwnerName + "/" + repo.Name + "/pulls/" + strconv.Itoa(row.PullNumber)
		}
		switch {
		case run.Error != "":
			row.Badge = "Invalid workflow"
			if h.Services.WorkflowRun.OnlySourcesFailed(run) {
				row.Badge = "Actions not loaded"
			}
			row.Duration = "—"
		case run.Status == model.CIStatusWaiting:
			row.Badge, row.BadgeWarning = components.RunStatusLabel(row.Status), true
		}
		switch run.Status {
		case model.CIStatusWaiting:
			row.When = "Waiting for approval"
			for _, j := range held {
				if j.AtGate() && (row.Status != "review" || j.AwaitsReview()) {
					row.When = j.Message
					break
				}
			}
		case model.CIStatusRunning:
			row.When = "Running"
		case model.CIStatusQueued:
			row.When = "Queued " + timefmt.Relative(run.CreatedAt)
			if jobs, err := h.Services.WorkflowRun.ListJobs(ctx, run.ID); err == nil {
				for _, j := range jobs {
					if j.Status == model.CIStatusQueued {
						m, tooOld := noRunner(j, online)
						if m != "" {
							row.Note = "No runner with label " + m
							break
						}
						if tooOld {
							row.Note = "Needs a newer cz-runner"
							break
						}
					}
				}
			}
		default:
			row.Started = run.CreatedAt
			if run.StartedAt != nil {
				row.Started = *run.StartedAt
			}
		}
		data.Rows = append(data.Rows, row)
	}
}

func runEnd(run *model.WorkflowRun) time.Time {
	if run.FinishedAt != nil {
		return *run.FinishedAt
	}
	return run.CreatedAt
}

var parseErrLine = regexp.MustCompile(`^(.*?):(\d+):\d+: (.*)$`)

func (h *Handler) PageActionsRun(w http.ResponseWriter, r *http.Request) {
	repo, run, _, ok := h.readableRun(r)
	if !ok {
		h.NotFound(w, r)
		return
	}
	if r.URL.Query().Has("fetching") {
		if run.FetchingSince == nil {
			w.Header().Set("HX-Refresh", "true")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	ctx := r.Context()
	jobs, err := h.Services.WorkflowRun.ListJobs(ctx, run.ID)
	if err != nil {
		slog.Error("PageActionsRun: list jobs failed", "run", run.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	selected := h.earlierJob(ctx, run, jobs, r.URL.Query().Get("job"))
	earlier := selected != nil
	if !earlier {
		selected = selectJob(model.RunnableJobs(jobs), r.URL.Query().Get("job"))
	}
	runURL := actionsBase(repo) + "/runs/" + strconv.Itoa(run.Number)
	seen, poll := newRunSeen(run, jobs, selected, h.panelState(ctx, repo, run, selected)), r.URL.Query().Has("seen")
	if poll && r.URL.Query().Get("seen") == seen.String() {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	viewer := viewerOf(r)
	canWrite := viewer != nil && h.Services.Repo.CanWrite(ctx, repo, *viewer)
	canManage := viewer != nil && h.Services.Repo.CanManage(ctx, repo, *viewer)
	base := actionsBase(repo)
	refs := h.Services.WorkflowRun.LoadRunRefs(ctx, []model.WorkflowRun{*run})
	code, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	subjects := h.Services.Code.CommitSubjects(ctx, code, []string{run.SHA})

	d := view.ActionsRunData{
		BasePage: h.withRepoSubnav(ctx, basePage(r, h.Services), repo, "actions", canManage),
		Owner:    repo.OwnerName, RepoName: repo.Name, Number: run.Number, Title: subjects[run.SHA], WorkflowName: run.WorkflowName,
		WorkflowPath: run.WorkflowPath, Attempt: run.Attempt,
		Ref: runRefName(run, refs), SHA: shortSHA(run.SHA), SHAURL: codeurl.Path(repo.OwnerName, repo.Name, "commit", run.SHA, ""),
		CanWrite: canWrite, ListURL: base, ParseError: run.Error != "", Flash: actionsErrorText(r),
		WorkflowURL: codeurl.Path(repo.OwnerName, repo.Name, "blob", run.SHA, run.WorkflowPath),
		CancelURL:   runURL + "/cancel", RerunURL: runURL + "/rerun", ApproveURL: runURL + "/approve", ReviewURL: runURL + "/review",
	}
	if d.Title == "" {
		d.Title = run.WorkflowName
	}
	for _, name := range slices.Sorted(maps.Keys(run.Inputs)) {
		d.Inputs = append(d.Inputs, view.RunInput{Name: name, Value: workflow.FormatInput(run.Inputs[name])})
	}
	d.Trigger, d.PullNumber, d.PullBy = runTrigger(run, refs)
	d.Queue = run.Event == model.RunEventQueue
	if d.PullNumber > 0 {
		d.PullURL = "/" + repo.OwnerName + "/" + repo.Name + "/pulls/" + strconv.Itoa(d.PullNumber)
	}
	d.CanCancel = canWrite && !run.Status.Finished()
	d.CanApprove = canWrite && run.AwaitsApproval()
	d.AwaitsApproval = run.AwaitsApproval()
	d.CanRerun = canWrite && run.Status.Finished()
	d.Timing = runTiming(run)
	if run.Status == model.CIStatusCancelled {
		d.CancelledNote = cancelledNote(run, refs)
	}
	if d.ParseError {
		d.StatusLabel = "Invalid workflow"
		if d.SourceError = h.Services.WorkflowRun.OnlySourcesFailed(run); d.SourceError {
			d.StatusLabel = "Actions not loaded"
		}
		h.fillParseError(&d, run)
	}

	sources := h.runSources(ctx, repo, run, viewer)
	d.Sources, d.WorkflowChanged = sourceRows(repo, run, sources), sources.WorkflowChanged
	d.SourcesUnknown = sources.Incomplete
	switch {
	case run.FetchingSince != nil:
		d.FetchingURL = runURL + "?fetching=1"
	case !run.Status.Finished():
		d.PollURL = seen.url(runURL)
	}

	d.Status = runDisplay(run, jobs)
	if d.StatusLabel == "" {
		d.StatusLabel = components.RunStatusLabel(d.Status)
	}
	if err := h.fillDeployments(ctx, &d, repo, run, jobs, sources, viewer); err != nil {
		slog.Error("PageActionsRun: deployments", "run", run.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	d.RerunFailedLabel = rerunFailedLabel(jobs)
	d.RerunFailed = d.RerunFailedLabel != ""
	d.On = ""
	d.Stages = jobGraph(run, jobs, runURL, selected)
	if selected != nil {
		d.Selected, d.Runner = h.jobDetail(ctx, repo, run, selected, jobs, runURL)
		if earlier {
			d.Selected.Subtitle = "Attempt " + strconv.Itoa(selected.Attempt) + " · " + d.Selected.Subtitle
		} else if d.CanRerun && !d.ParseError {
			nameRerunButton(d.Selected, selected.Status, d.RerunFailedLabel)
		}
	}
	if arts, err := h.Services.WorkflowLog.ListArtifacts(ctx, run.ID); err == nil {
		jobNames := map[int64]string{}
		for _, j := range jobs {
			jobNames[j.ID] = j.Name
		}
		for _, a := range arts {
			d.Artifacts = append(d.Artifacts, view.ArtifactRow{
				Name: a.Name, Size: humanSize(a.Size), SHA: a.SHA256, SHAShort: a.SHA256[:min(8, len(a.SHA256))],
				Expires: timefmt.Date(a.ExpiresAt), URL: workflowArtifactURL(repo.OwnerName, repo.Name, run.Number, a.ID), Job: jobNames[a.JobID],
			})
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if poll {
		h.render(w, r, pages.ActionsRunUpdate(d, !seen.samePanel(r.URL.Query().Get("seen"))))
		return
	}
	h.render(w, r, pages.ActionsRun(d))
}

// panelLog stands for every Job past the start of its first Step: its tail keeps the panel up to date.
const panelLog = "log"

func (h *Handler) panelState(ctx context.Context, repo *model.Repository, run *model.WorkflowRun, job *model.WorkflowJob) string {
	switch {
	case job == nil:
		return ""
	case job.Status == model.CIStatusQueued:
		online, _ := h.onlineRunners(ctx, repo.ID)
		label, tooOld := noRunner(*job, online)
		return fmt.Sprintf("queued %q %t", label, tooOld)
	case job.Status == model.CIStatusWaiting || job.StartedAt == nil:
		return jobDisplay(run, job) + " " + job.Message
	case job.Status == model.CIStatusRunning:
		// The tail fills the Steps on the page but opens none, so the panel has to come again once one is running.
		steps, err := h.Services.WorkflowRun.ListSteps(ctx, job.ID)
		if err == nil && !slices.ContainsFunc(steps, func(st model.WorkflowStep) bool { return st.StartedAt != nil }) {
			return "starting"
		}
	}
	return panelLog
}

// runSeen is what a Run page shows of the Run, apart from times. A poll sends it back to learn whether that changed.
type runSeen struct {
	job        int64
	run, panel string
}

func newRunSeen(run *model.WorkflowRun, jobs []model.WorkflowJob, selected *model.WorkflowJob, panel string) runSeen {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %d %t %q", run.Status, run.Attempt, run.FetchingSince != nil, run.Error)
	for _, j := range jobs {
		fmt.Fprintf(&b, "\n%d %s %q %q", j.ID, j.Status, j.Message, j.EnvironmentURL)
	}
	s := runSeen{run: shortDigest(b.String())}
	if selected != nil {
		s.job = selected.ID
	}
	s.panel = shortDigest(fmt.Sprintf("%d %s", s.job, panel))
	return s
}

func shortDigest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

func (s runSeen) String() string { return s.run + "." + s.panel }

func (s runSeen) samePanel(sent string) bool {
	_, panel, _ := strings.Cut(sent, ".")
	return panel == s.panel
}

// It names the Job, so that a refresh stays on the one the reader looks at.
func (s runSeen) url(runURL string) string {
	u := runURL + "?seen=" + s.String()
	if s.job != 0 {
		u += "&job=" + strconv.FormatInt(s.job, 10)
	}
	return u
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

func runTiming(run *model.WorkflowRun) string {
	switch run.Status {
	case model.CIStatusWaiting:
		if run.AwaitsDeployment() {
			return "waiting to deploy, started " + timefmt.Relative(run.CreatedAt)
		}
		return "waiting for approval since " + timefmt.Relative(run.CreatedAt)
	case model.CIStatusQueued:
		return "queued " + timefmt.Relative(run.CreatedAt)
	case model.CIStatusRunning:
		return "running for " + runDuration(run)
	}
	if run.Error != "" {
		return timefmt.Relative(run.CreatedAt)
	}
	verb := "finished "
	if run.Status == model.CIStatusCancelled {
		verb = "cancelled "
	}
	when := verb + timefmt.Relative(runEnd(run))
	if run.StartedAt == nil {
		return when
	}
	return runDuration(run) + " · " + when
}

func cancelledNote(run *model.WorkflowRun, refs service.RunRefs) string {
	who := "the system"
	if run.CancelledBy != nil {
		if n, ok := refs.Users[*run.CancelledBy]; ok {
			who = n
		}
	}
	if run.StartedAt == nil {
		return "Cancelled by " + who + " before it started"
	}
	return "Cancelled by " + who + " after " + runDuration(run)
}

func (h *Handler) fillParseError(d *view.ActionsRunData, run *model.WorkflowRun) {
	byLine := map[int]string{}
	var first string
	for _, l := range strings.Split(run.Error, "\n") {
		m := parseErrLine.FindStringSubmatch(l)
		// A line of another file has no row here.
		if m == nil || m[1] != run.WorkflowPath {
			if first == "" {
				first = l
			}
			continue
		}
		n, _ := strconv.Atoi(m[2])
		if _, dup := byLine[n]; !dup {
			byLine[n] = m[3]
		}
		if first == "" {
			first = path.Base(m[1]) + " line " + m[2] + ": " + m[3]
		}
	}
	d.ErrorSummary = first
	for i, text := range strings.Split(strings.TrimRight(run.WorkflowContent, "\n"), "\n") {
		d.File = append(d.File, view.FileLine{No: i + 1, Text: text, Error: byLine[i+1]})
	}
	d.FileURL = d.WorkflowURL
}

// A deployment's history links to the Job of the attempt that deployed, which a re-run takes off the graph.
func (h *Handler) earlierJob(ctx context.Context, run *model.WorkflowRun, current []model.WorkflowJob, param string) *model.WorkflowJob {
	id, err := strconv.ParseInt(param, 10, 64)
	if err != nil || slices.ContainsFunc(current, func(j model.WorkflowJob) bool { return j.ID == id }) {
		return nil
	}
	job, err := h.Services.WorkflowRun.GetJob(ctx, id)
	if err != nil || job.RunID != run.ID {
		return nil
	}
	return job
}

func selectJob(jobs []model.WorkflowJob, param string) *model.WorkflowJob {
	if len(jobs) == 0 {
		return nil
	}
	if id, err := strconv.ParseInt(param, 10, 64); err == nil {
		for i := range jobs {
			if jobs[i].ID == id {
				return &jobs[i]
			}
		}
	}
	for _, want := range []model.CIStatus{model.CIStatusRunning, model.CIStatusFailure} {
		for i := range jobs {
			if jobs[i].Status == want {
				return &jobs[i]
			}
		}
	}
	return &jobs[0]
}

func jobGraph(run *model.WorkflowRun, jobs []model.WorkflowJob, runURL string, selected *model.WorkflowJob) [][]view.JobView {
	depth := map[string]int{}
	var resolve func(key string, seen map[string]bool) int
	byKey := map[string][]model.WorkflowJob{}
	for _, j := range jobs {
		byKey[j.JobKey] = append(byKey[j.JobKey], j)
	}
	resolve = func(key string, seen map[string]bool) int {
		if d, ok := depth[key]; ok {
			return d
		}
		if seen[key] {
			return 0
		}
		seen[key] = true
		d := 0
		for _, j := range byKey[key] {
			for _, n := range j.Needs {
				d = max(d, resolve(n, seen)+1)
			}
		}
		depth[key] = d
		return d
	}
	viewOf := func(j model.WorkflowJob, name string, st int) view.JobView {
		jv := view.JobView{ID: j.ID, Name: name, Status: jobDisplay(run, &j), Environment: j.Environment, Stage: st, Selected: selected != nil && j.ID == selected.ID,
			URL: runURL + "?job=" + strconv.FormatInt(j.ID, 10) + "#job"}
		if j.StartedAt != nil {
			jv.Duration = spanText(*j.StartedAt, j.FinishedAt)
		}
		return jv
	}
	var stages [][]view.JobView
	for _, j := range jobs {
		if j.Parent != "" {
			continue
		}
		st := resolve(j.JobKey, map[string]bool{})
		jv := viewOf(j, j.Name, st)
		if j.Call != nil {
			for _, c := range jobs {
				if name, below := strings.CutPrefix(c.Name, j.Name+workflow.CallSeparator); below && c.Parent != "" && c.Call == nil {
					jv.Called = append(jv.Called, viewOf(c, name, st))
				}
			}
		}
		for len(stages) <= st {
			stages = append(stages, nil)
		}
		stages[st] = append(stages[st], jv)
	}
	return stages
}

func (h *Handler) jobDetail(ctx context.Context, repo *model.Repository, run *model.WorkflowRun, job *model.WorkflowJob,
	all []model.WorkflowJob, runURL string) (*view.JobDetail, string) {
	jd := &view.JobDetail{ID: job.ID, Name: job.Name, StatusContext: job.StatusContext, Status: jobDisplay(run, job), StatusLabel: components.RunStatusLabel(jobDisplay(run, job)), Message: job.Message,
		DownloadURL: runURL + "/jobs/" + strconv.FormatInt(job.ID, 10) + "/log"}
	runner := "Not assigned"
	if job.RunnerID != nil {
		if rn, err := h.Services.CIRunner.GetRunner(ctx, *job.RunnerID); err == nil {
			runner = rn.Name
		}
	}
	onRunner := ""
	if runner != "Not assigned" {
		onRunner = " on " + runner
	}
	dur := ""
	if job.StartedAt != nil {
		dur = spanText(*job.StartedAt, job.FinishedAt)
	}
	switch job.Status {
	case model.CIStatusWaiting:
		switch {
		case run.AwaitsApproval():
			jd.Subtitle = "Waiting for approval of the run"
			jd.Placeholder, jd.PlaceholderDetail = "Nothing has run.", "A writer has to approve this fork pull request first."
		case job.AtGate():
			jd.Subtitle = job.Message
			jd.Placeholder, jd.PlaceholderDetail = "This job hasn't started.", "It deploys to "+job.Environment+", which has protection rules."
		default:
			jd.Subtitle = "Waiting for the jobs it needs"
			jd.Placeholder, jd.PlaceholderDetail = "This job hasn't started.", needsText(job, all)
		}
	case model.CIStatusQueued:
		online, _ := h.onlineRunners(ctx, repo.ID)
		jd.SettingsURL = "/" + repo.OwnerName + "/" + repo.Name + "/settings#runners"
		if m, tooOld := noRunner(*job, online); m != "" {
			jd.Subtitle, jd.NoRunner = "No runner with label "+m, m
		} else if tooOld {
			jd.Subtitle, jd.OldRunner = "Needs a newer cz-runner", strings.Join(job.RunsOn, ", ")
		} else {
			jd.Subtitle = "Waiting for a runner"
			jd.Placeholder, jd.PlaceholderDetail = "Waiting for a runner.", "The page updates when it starts."
		}
	case model.CIStatusSkipped:
		jd.Subtitle = "Skipped: a job it needs didn't succeed"
		jd.Placeholder, jd.PlaceholderDetail = "This job didn't run.", needsText(job, all)
	case model.CIStatusRunning:
		jd.Subtitle = "Running for " + dur + onRunner
		jd.Live = true
	case model.CIStatusCancelled:
		if job.StartedAt == nil {
			jd.Subtitle = "Cancelled before it started"
			jd.Placeholder, jd.PlaceholderDetail = "This job didn't run.", ""
			return jd, runner
		}
		fallthrough
	default:
		if job.StartedAt == nil {
			jd.Subtitle = components.RunStatusLabel(string(job.Status)) + " before it started"
			jd.Placeholder, jd.PlaceholderDetail = "This job didn't run.", job.Message
			return jd, runner
		}
		jd.Subtitle = components.RunStatusLabel(string(job.Status)) + " after " + dur + onRunner
		if job.Message != "" {
			jd.Subtitle += " · " + job.Message
		}
	}
	if job.Status == model.CIStatusQueued || job.Status == model.CIStatusWaiting || job.Status == model.CIStatusSkipped {
		return jd, runner
	}
	steps, err := h.Services.WorkflowRun.ListSteps(ctx, job.ID)
	if err != nil {
		slog.Warn("job detail: list steps failed", "job", job.ID, "error", err)
		return jd, runner
	}
	h.fillLog(ctx, jd, job, steps, runURL, 0, service.MaxLogLineLimit)
	if job.Status == model.CIStatusFailure {
		jd.FailureLine = h.failureLineNo(ctx, job.ID, steps)
	}
	return jd, runner
}

// The live tail starts only when the window reaches the log's end, or a poll would append lines that don't follow the last
// row.
func (h *Handler) fillLog(ctx context.Context, jd *view.JobDetail, job *model.WorkflowJob, steps []model.WorkflowStep, runURL string, start, limit int) {
	page, err := h.Services.WorkflowLog.ReadLog(ctx, job.ID, start, limit)
	if err != nil {
		slog.Warn("job detail: read log failed", "job", job.ID, "error", err)
		page = &model.WorkflowLogPage{}
	}
	jd.Steps = stepViews(job.Frames, steps, page.Lines, page.Times, start)
	if job.Status == model.CIStatusFailure && len(jd.Steps) > 0 && jd.Steps[0].Position == setupPosition &&
		!slices.ContainsFunc(steps, func(st model.WorkflowStep) bool { return st.StartedAt != nil }) {
		jd.Steps[0].Status, jd.Steps[0].Open = string(model.CIStatusFailure), true
	}
	if !jd.Live && start == 0 {
		switch {
		case len(jd.Steps) == 0:
			jd.Placeholder, jd.PlaceholderDetail = noStepsText, noLogHint
		case len(page.Lines) == 0:
			jd.NoLogNote = noLogText + " " + noLogHint
		}
	}
	jd.WindowStart, jd.WindowEnd, jd.TotalLines = start, page.NextOffset, page.TotalLines
	jd.WindowURL = runURL + "/jobs/" + strconv.FormatInt(job.ID, 10) + "/log-window"
	jd.SearchURL = runURL + "/jobs/" + strconv.FormatInt(job.ID, 10) + "/log-search"
	if page.Truncated {
		jd.TruncatedMsg = "The log hit its size limit and the rest of this job's output was dropped."
	}
	if jd.Live && page.NextOffset >= page.TotalLines {
		jd.TailURL = tailURL(runURL, job.ID, page.NextOffset)
	}
}

func rerunFailedLabel(jobs []model.WorkflowJob) string {
	failed := slices.ContainsFunc(jobs, func(j model.WorkflowJob) bool { return j.Status == model.CIStatusFailure })
	cancelled := slices.ContainsFunc(jobs, func(j model.WorkflowJob) bool { return j.Status == model.CIStatusCancelled })
	switch {
	case failed && cancelled:
		return "Re-run failed and cancelled jobs"
	case failed:
		return "Re-run failed jobs"
	case cancelled:
		return "Re-run cancelled jobs"
	}
	return ""
}

func nameRerunButton(jd *view.JobDetail, status model.CIStatus, failedLabel string) {
	button := "Re-run all jobs"
	if failedLabel != "" && (status == model.CIStatusFailure || status == model.CIStatusCancelled) {
		button = failedLabel
	}
	hint := "Use “" + button + "” to capture its log, or check that a runner is online."
	if jd.PlaceholderDetail == noLogHint {
		jd.PlaceholderDetail = hint
	}
	if jd.NoLogNote == noLogText+" "+noLogHint {
		jd.NoLogNote = noLogText + " " + hint
	}
}

const (
	noStepsText = "No steps or output were stored for this job."
	noLogText   = "No log was stored for this job."
	noLogHint   = "Re-run the job to capture its log, or check that a runner is online."
)

func actionNames(frames []runnerapi.FrameSpec, at int) string {
	var names []string
	for ; at > 0 && at <= len(frames); at = frames[at-1].Parent {
		names = append(names, cmp.Or(frames[at-1].Name, path.Base(frames[at-1].Path)))
	}
	slices.Reverse(names)
	return strings.Join(names, " › ")
}

// A called Job with no needs of its own waits for those of the Job that calls it.
func needsText(job *model.WorkflowJob, all []model.WorkflowJob) string {
	for len(job.Needs) == 0 && job.Parent != "" {
		i := slices.IndexFunc(all, func(j model.WorkflowJob) bool { return j.Name == job.Parent })
		if i < 0 {
			break
		}
		job = &all[i]
	}
	var needs []string
	for _, n := range job.Needs {
		needs = append(needs, job.ShortKey(n))
	}
	if len(needs) == 0 {
		return ""
	}
	return "It needs " + strings.Join(needs, ", ") + "."
}

func tailURL(runURL string, jobID int64, offset int) string {
	return fmt.Sprintf("%s/jobs/%d/tail?offset=%d", runURL, jobID, offset)
}

const setupPosition = -2

// Lines in no Step's range go under "Set up job" when no Step has written yet, and under a trailing "Job output"
// otherwise, such as the truncation notice.
func stepViews(frames []runnerapi.FrameSpec, steps []model.WorkflowStep, lines []string, times []time.Time, first int) []view.StepView {
	out := make([]view.StepView, 0, len(steps)+1)
	claimed := make([]bool, len(lines))
	for _, st := range steps {
		sv := view.StepView{Position: st.Position, Name: st.Name, Action: actionNames(frames, st.Frame), Status: string(st.Status), Open: st.Status == model.CIStatusFailure || st.Status == model.CIStatusRunning}
		if st.LastLine > st.FirstLine {
			sv.FirstLine, sv.LastLine = st.FirstLine+1, st.LastLine
		}
		if st.StartedAt != nil {
			sv.Duration = spanText(*st.StartedAt, st.FinishedAt)
			if st.FinishedAt == nil && st.Status != model.CIStatusRunning {
				sv.Duration = ""
			}
			sv.Started = st.StartedAt.Local().Format("15:04:05")
		}
		for i := max(st.FirstLine, first); i < st.LastLine && i-first < len(lines); i++ {
			sv.Lines = append(sv.Lines, timedLine(logLine(i, lines[i-first]), times, i-first))
			claimed[i-first] = true
		}
		sv.Outside = sv.LastLine > 0 && len(sv.Lines) == 0 && len(lines) > 0
		out = append(out, sv)
	}
	firstStepLine := math.MaxInt
	for _, st := range steps {
		if st.LastLine > st.FirstLine {
			firstStepLine = min(firstStepLine, st.FirstLine)
		}
	}
	setup := view.StepView{Position: setupPosition, Name: "Set up job", Status: string(model.CIStatusSuccess)}
	var rest view.StepView
	for i, l := range lines {
		switch {
		case claimed[i]:
		case first+i < firstStepLine:
			setup.Lines = append(setup.Lines, timedLine(logLine(first+i, l), times, i))
		default:
			rest.Lines = append(rest.Lines, timedLine(logLine(first+i, l), times, i))
		}
	}
	if len(setup.Lines) > 0 {
		out = slices.Insert(out, 0, setup)
	}
	if len(rest.Lines) > 0 {
		rest.Position, rest.Name, rest.Status, rest.Open = -1, "Job output", string(model.CIStatusSuccess), true
		out = append(out, rest)
	}
	return out
}

// It reads the Step in windows, so it finds a line past the first one the page renders; the cost is one pass over a Step of
// at most ci.max_log_bytes, paid only for a failed Job.
func (h *Handler) failureLineNo(ctx context.Context, jobID int64, steps []model.WorkflowStep) int {
	for _, st := range steps {
		if st.Status != model.CIStatusFailure || st.LastLine <= st.FirstLine {
			continue
		}
		for off := st.FirstLine; off < st.LastLine; {
			page, err := h.Services.WorkflowLog.ReadLog(ctx, jobID, off, min(service.MaxLogLineLimit, st.LastLine-off))
			if err != nil || len(page.Lines) == 0 {
				break
			}
			for i, text := range page.Lines {
				if logLine(off+i, text).Error {
					return off + i + 1
				}
			}
			off += len(page.Lines)
		}
		return st.LastLine
	}
	return 0
}

func timedLine(ll view.LogLine, times []time.Time, i int) view.LogLine {
	if i < len(times) {
		ll.Time = times[i].Local().Format("15:04:05")
	}
	return ll
}

func logLine(index int, text string) view.LogLine {
	ll := view.LogLine{No: index + 1, Spans: view.ParseANSI(text)}
	var shown strings.Builder
	for _, sp := range ll.Spans {
		shown.WriteString(sp.Text)
		if strings.Contains(sp.Class, "text-destructive") {
			ll.Error = true
		}
	}
	ll.Error = ll.Error || failureLine.MatchString(shown.String())
	return ll
}

var failureLine = regexp.MustCompile(`^\s*(--- )?(FAIL|ERROR)\b|\bexit (status|code)[: ]+[1-9]\d*\b`)

func (h *Handler) PageActionsJobTail(w http.ResponseWriter, r *http.Request) {
	repo, run, job, _, ok := h.readableJob(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	offset, err := queryInt(r, "offset", 0)
	if err != nil || offset < 0 {
		http.Error(w, "bad offset", http.StatusBadRequest)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	fresh, err := h.Services.WorkflowRun.GetJob(ctx, job.ID)
	if err != nil {
		h.ServerError(w, r)
		return
	}
	if fresh.Status != model.CIStatusRunning && fresh.Status != model.CIStatusQueued {
		w.Header().Set("HX-Refresh", "true")
		return
	}
	steps, err := h.Services.WorkflowRun.ListSteps(ctx, job.ID)
	page, err2 := h.Services.WorkflowLog.ReadLog(ctx, job.ID, offset, service.MaxLogLineLimit)
	if err != nil || err2 != nil {
		slog.Warn("tail: read failed", "job", job.ID, "steps_error", err, "log_error", err2)
		h.ServerError(w, r)
		return
	}
	runURL := actionsBase(repo) + "/runs/" + strconv.Itoa(run.Number)
	all := stepViews(fresh.Frames, steps, page.Lines, page.Times, offset)
	data := view.TailData{Job: job.ID, NextURL: tailURL(runURL, job.ID, page.NextOffset)}
	for _, sv := range all {
		// Lines outside every Step have no container to append to; the reload at the Job's end shows them.
		if sv.Position >= 0 {
			data.Steps = append(data.Steps, sv)
		}
	}
	h.render(w, r, pages.ActionsTail(data))
}

const logWindowAround = view.LogWindowStep / 2

// ?start= and ?end= are line offsets (end exclusive); a span over MaxLogLineLimit is trimmed on the side
// ?dir=before|after did not ask for. ?around=<line> centres a window on a 1-based line.
func (h *Handler) PageActionsJobLogWindow(w http.ResponseWriter, r *http.Request) {
	repo, run, job, _, ok := h.readableJob(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	var start, end int
	if v := q.Get("around"); v != "" {
		line, err := strconv.Atoi(v)
		if err != nil || line < 1 {
			http.Error(w, "bad around", http.StatusBadRequest)
			return
		}
		start = max(line-1-logWindowAround, 0)
		end = start + view.LogWindowStep
	} else {
		var err1, err2 error
		start, err1 = strconv.Atoi(q.Get("start"))
		end, err2 = strconv.Atoi(q.Get("end"))
		if err1 != nil || err2 != nil || start < 0 || end <= start {
			http.Error(w, "bad window", http.StatusBadRequest)
			return
		}
		switch dir := q.Get("dir"); {
		case end-start <= service.MaxLogLineLimit:
		case dir == "after":
			start = end - service.MaxLogLineLimit
		case dir == "before":
			end = start + service.MaxLogLineLimit
		default:
			http.Error(w, "window too large", http.StatusBadRequest)
			return
		}
		if dir := q.Get("dir"); dir != "" && dir != "before" && dir != "after" {
			http.Error(w, "bad dir", http.StatusBadRequest)
			return
		}
	}
	ctx := r.Context()
	fresh, err := h.Services.WorkflowRun.GetJob(ctx, job.ID)
	if err != nil {
		h.ServerError(w, r)
		return
	}
	steps, err := h.Services.WorkflowRun.ListSteps(ctx, job.ID)
	if err != nil {
		slog.Warn("log window: list steps failed", "job", job.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	runURL := actionsBase(repo) + "/runs/" + strconv.Itoa(run.Number)
	jd := &view.JobDetail{ID: job.ID, Live: fresh.Status == model.CIStatusRunning,
		DownloadURL: runURL + "/jobs/" + strconv.FormatInt(job.ID, 10) + "/log"}
	h.fillLog(ctx, jd, fresh, steps, runURL, start, end-start)
	w.Header().Set("Cache-Control", "private, no-store")
	h.render(w, r, pages.ActionsLogWindow(jd))
}

func (h *Handler) PageActionsJobLogSearch(w http.ResponseWriter, r *http.Request) {
	_, _, job, _, ok := h.readableJob(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	h.searchJobLog(w, r, job)
}
