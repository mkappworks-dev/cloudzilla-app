package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

// The ?err= code, not free text, travels in the URL so a crafted link cannot put words on the page.
var actionsErrors = map[string]string{
	"not_waiting":      "That run is not waiting for approval.",
	"finished":         "That run has already finished.",
	"not_finished":     "That run is still going. Cancel it first, or wait for it to end.",
	"nothing":          "No job in that run failed, so there is nothing to re-run.",
	"source":           "That run names an action or a workflow it may no longer use: its repository was deleted or made private, or an administrator no longer allows it.",
	"unparseable":      "The workflow file of that run can't be parsed, so it can't run again.",
	"no_branch":        "The head of that run's pull request isn't a branch, so the run can't run again.",
	"no_workflow":      "That workflow has no workflow_dispatch trigger at this ref, or the file is not there.",
	"bad_ref":          "That branch or tag does not exist.",
	"not_a_ref":        "Only a branch or a tag can be run by hand, not a commit or a pull request's head.",
	"ci_off":           "CI is off for this repository.",
	"failed":           "That did not work. Try again.",
	"bad_dispatch":     "Choose a workflow and a branch or tag.",
	"review_forbidden": "You can't decide about that environment.",
	"review_banned":    "You can't contribute to this repository.",
	"review_own":       "You started this run, so somebody else has to approve it.",
	"review_stale":     "The run was started again while this page was open. Look at the new attempt before you decide.",
	"review_done":      "Nothing waits for that decision any more.",
	"review_comment":   "A comment is at most 1,000 characters.",
	"bad_rerun_mix":    "Choose which jobs to re-run.",
}

func actionsErrorText(r *http.Request) string { return actionsErrors[r.URL.Query().Get("err")] }

func (h *Handler) writableRepo(w http.ResponseWriter, r *http.Request) (*model.Repository, int64, bool) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return nil, 0, false
	}
	repo, ok := h.readableRepo(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), claims.UserID)
	if !ok {
		return nil, 0, false
	}
	if !h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return nil, 0, false
	}
	return repo, claims.UserID, true
}

func actionsRedirect(w http.ResponseWriter, r *http.Request, to, code string) {
	if code != "" {
		to += "?err=" + code
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func controlCode(err error) string {
	switch {
	case errors.Is(err, service.ErrRunNotWaiting):
		return "not_waiting"
	case errors.Is(err, service.ErrRunFinished):
		return "finished"
	case errors.Is(err, service.ErrRunNotFinished):
		return "not_finished"
	case errors.Is(err, service.ErrNothingToRerun):
		return "nothing"
	case errors.Is(err, service.ErrRunNotRerunnable):
		return "unparseable"
	case errors.Is(err, service.ErrRunHeadNoBranch):
		return "no_branch"
	case errors.Is(err, service.ErrWorkflowNotFound), errors.Is(err, service.ErrWorkflowNoDispatch):
		return "no_workflow"
	case errors.Is(err, service.ErrDispatchRef):
		return "not_a_ref"
	case errors.Is(err, service.ErrCIDisabled):
		return "ci_off"
	}
	var source *service.SourceError
	if errors.As(err, &source) {
		return "source"
	}
	return "failed"
}

func (h *Handler) runControl(w http.ResponseWriter, r *http.Request, fn func(repo *model.Repository, number int, userID int64) error) {
	repo, userID, ok := h.writableRepo(w, r)
	if !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	if _, err := h.Services.WorkflowRun.GetRun(r.Context(), refs, number); err != nil {
		http.NotFound(w, r)
		return
	}
	to := actionsBase(repo) + "/runs/" + chi.URLParam(r, "number")
	if err := fn(repo, number, userID); err != nil {
		code := controlCode(err)
		if code == "failed" {
			slog.Error("actions control failed", "repo_id", repo.ID, "run", number, "error", err)
		}
		actionsRedirect(w, r, to, code)
		return
	}
	actionsRedirect(w, r, to, "")
}

func (h *Handler) CancelRun(w http.ResponseWriter, r *http.Request) {
	h.runControl(w, r, func(repo *model.Repository, n int, u int64) error {
		return h.Services.WorkflowRun.Cancel(r.Context(), repo, n, u)
	})
}

func (h *Handler) ApproveRun(w http.ResponseWriter, r *http.Request) {
	h.runControl(w, r, func(repo *model.Repository, n int, u int64) error {
		return h.Services.WorkflowRun.Approve(r.Context(), repo, n, u)
	})
}

func (h *Handler) RerunRun(w http.ResponseWriter, r *http.Request) {
	h.runControl(w, r, func(repo *model.Repository, n int, u int64) error {
		return h.Services.WorkflowRun.Rerun(r.Context(), repo, n, u, r.FormValue("failed") == "1")
	})
}

func (h *Handler) DispatchWorkflow(w http.ResponseWriter, r *http.Request) {
	repo, userID, ok := h.writableRepo(w, r)
	if !ok {
		return
	}
	file, ref := r.FormValue("workflow"), r.FormValue("ref")
	base := actionsBase(repo)
	if file == "" || ref == "" {
		actionsRedirect(w, r, base, "bad_dispatch")
		return
	}
	form := &dispatchForm{file: file, ref: ref, fields: view.DispatchFields{For: dispatchFieldsFor(file, ref)}}
	given := map[string]string{}
	for key, values := range r.PostForm {
		if name, ok := strings.CutPrefix(key, "inputs."); ok {
			given[name] = values[len(values)-1]
		}
	}
	workflowPath := service.WorkflowDir + "/" + file
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	declared, inputsErr := h.Services.WorkflowRun.DispatchInputs(r.Context(), refs, workflowPath, ref)
	if r.PostForm.Get("inputs_for") != form.fields.For {
		if len(declared) > 0 {
			form.fields.Notice = "Check the inputs of " + file + " at " + ref + ", then run it."
			form.fields.Fields = dispatchFields(declared, given, nil)
			h.pageActions(w, r, false, form)
			return
		}
		given = nil
	}
	if inputsErr != nil {
		given = nil
	}
	run, err := h.Services.WorkflowRun.Dispatch(r.Context(), repo, userID, workflowPath, ref, given)
	var invalid *service.DispatchInputsError
	if errors.As(err, &invalid) {
		form.fields.Fields = dispatchFields(declared, given, invalid.Inputs)
		form.fields.Notice = undeclaredInputs(declared, invalid.Inputs)
		h.pageActions(w, r, false, form)
		return
	}
	if err != nil {
		code := controlCode(err)
		if code == "failed" && !errors.Is(err, service.ErrWorkflowForbidden) {
			code = "bad_ref"
		}
		actionsRedirect(w, r, base, code)
		return
	}
	actionsRedirect(w, r, base+"/runs/"+strconv.Itoa(run.Number), "")
}

type dispatchForm struct {
	file, ref string
	fields    view.DispatchFields
}

func dispatchFieldsFor(file, ref string) string { return file + "@" + ref }

// A nil given is a fresh form, which shows the defaults.
func dispatchFields(declared []workflow.Input, given map[string]string, errs []workflow.InputError) []view.DispatchField {
	out := make([]view.DispatchField, 0, len(declared))
	for _, in := range declared {
		f := view.DispatchField{Name: in.Name, Description: in.Description, Type: in.Type, Required: in.Required, Options: in.Options}
		if v, ok := given[in.Name]; ok {
			f.Value = v
		} else {
			f.Value = in.DefaultText()
		}
		for _, e := range errs {
			if e.Name == in.Name {
				f.Error = e.Message
			}
		}
		out = append(out, f)
	}
	return out
}

func undeclaredInputs(declared []workflow.Input, errs []workflow.InputError) string {
	var out []string
	for _, e := range errs {
		if !slices.ContainsFunc(declared, func(in workflow.Input) bool { return in.Name == e.Name }) {
			out = append(out, e.Message)
		}
	}
	return strings.Join(out, "; ")
}

func (h *Handler) DispatchWorkflowFields(w http.ResponseWriter, r *http.Request) {
	repo, _, ok := h.writableRepo(w, r)
	if !ok {
		return
	}
	file, ref := r.URL.Query().Get("workflow"), r.URL.Query().Get("ref")
	d := view.DispatchFields{For: dispatchFieldsFor(file, ref)}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	declared, err := h.Services.WorkflowRun.DispatchInputs(r.Context(), refs, service.WorkflowDir+"/"+file, ref)
	switch {
	case err == nil:
		d.Fields = dispatchFields(declared, nil, nil)
	case errors.Is(err, service.ErrWorkflowNotFound), errors.Is(err, service.ErrWorkflowNoDispatch):
		d.Notice = actionsErrors["no_workflow"]
	case errors.Is(err, service.ErrDispatchRef):
		d.Notice = actionsErrors["not_a_ref"]
	default:
		d.Notice = actionsErrors["bad_ref"]
	}
	h.render(w, r, fragments.DispatchFields(d))
}

var deploymentDecisions = map[string]model.DeploymentDecision{
	"approve": model.DeploymentApproved, "reject": model.DeploymentRejected, "bypass": model.DeploymentBypassed,
}

// ReviewDeployment takes a session only: with a personal access token, one that is stored as a secret would let a
// Workflow approve itself.
func (h *Handler) ReviewDeployment(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || claims.Scoped {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	repo, ok := h.readableRepo(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), claims.UserID)
	if !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	if _, err := h.Services.WorkflowRun.GetRun(r.Context(), refs, number); err != nil {
		http.NotFound(w, r)
		return
	}
	decision, ok := deploymentDecisions[r.FormValue("decision")]
	attempt, err := strconv.Atoi(r.FormValue("attempt"))
	if !ok || err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	code := ""
	if err := h.Services.WorkflowRun.ReviewDeployment(r.Context(), repo, number, claims.UserID, service.DeploymentDecisionInput{
		Environment: r.FormValue("environment"), Attempt: attempt, Decision: decision, Comment: r.FormValue("comment")}); err != nil {
		if code = reviewCode(err); code == "failed" {
			slog.Error("deployment review failed", "repo_id", repo.ID, "run", number, "error", err)
		}
	}
	actionsRedirect(w, r, actionsBase(repo)+"/runs/"+strconv.Itoa(number), code)
}

func reviewCode(err error) string {
	switch {
	case errors.Is(err, service.ErrReviewForbidden):
		return "review_forbidden"
	case errors.Is(err, service.ErrBanned):
		return "review_banned"
	case errors.Is(err, service.ErrReviewOwnRun):
		return "review_own"
	case errors.Is(err, service.ErrReviewStale):
		return "review_stale"
	case errors.Is(err, service.ErrReviewNotWaiting):
		return "review_done"
	case errors.Is(err, service.ErrReviewComment):
		return "review_comment"
	}
	return controlCode(err)
}
