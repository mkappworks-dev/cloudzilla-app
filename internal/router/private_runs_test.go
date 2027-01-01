package router_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const (
	quietBranch  = "quiet-work"
	runsWorkflow = "on: {push: {branches: ['**']}, workflow_dispatch: , pull_request: }\npermissions: {contents: read, statuses: write, actions: write, pull-requests: read}\njobs:\n  look:\n    runs-on: LABEL\n    steps: [{run: make}]\n"
	shipWorkflow = "on: {push: {branches: ['**']}}\njobs:\n  ship:\n    runs-on: LABEL\n    environment: production\n    steps: [{run: make}]\n"
	unusedRun    = 9
)

// privateRuns adds CI to a privateRepo. pushQuiet makes quietBranch, which only invited and the owner see.
type privateRuns struct {
	*privateRepo
	invited, stranger *gitClone
	label, runner     string
}

func newPrivateRuns(t *testing.T, workflows map[string]string) *privateRuns {
	t.Helper()
	p, invited, stranger := newPushedRepo(t)
	r := &privateRuns{privateRepo: p, invited: invited, stranger: stranger, label: "l" + testutil.UniqueSuffix(t)}
	ctx := context.Background()
	if err := p.svc.WorkflowRun.SetRepoEnabled(ctx, p.repo.ID, true); err != nil {
		t.Fatal(err)
	}
	author := service.GitAuthor{Name: "Tester", Email: "tester@example.com"}
	for name, body := range workflows {
		if _, err := p.svc.Code.CommitFile(ctx, service.FullView(p.repo), "main", service.WorkflowDir+"/"+name, []byte(strings.ReplaceAll(body, "LABEL", r.label)), author, "Add "+name); err != nil {
			t.Fatal(err)
		}
	}
	invited.git("fetch", "-q")
	stranger.git("fetch", "-q")
	reg, err := p.svc.CIRunner.CreateRegistrationToken(ctx, p.repo, p.repo.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	r.runner = decodeAs[runnerapi.RegisterResponse](t, r.runnerCall("/api/runner/register", reg, runnerapi.RegisterRequest{Name: "fake", Labels: []string{r.label}}), http.StatusCreated).Token
	return r
}

func decodeAs[T any](t *testing.T, rr *httptest.ResponseRecorder, code int) (v T) {
	t.Helper()
	if rr.Code != code {
		t.Fatalf("status %d, want %d: %s", rr.Code, code, rr.Body)
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &v); err != nil {
		t.Fatalf("%v: %s", err, rr.Body)
	}
	return v
}

func (r *privateRuns) runnerCall(path, token string, body any) *httptest.ResponseRecorder {
	r.t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		r.t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	return serve(r.h, req)
}

func (r *privateRuns) claim() runnerapi.JobSpec {
	r.t.Helper()
	return decodeAs[runnerapi.JobSpec](r.t, r.runnerCall("/api/runner/claim", r.runner, runnerapi.ClaimRequest{Protocol: runnerapi.Protocol}), http.StatusOK)
}

func (r *privateRuns) finish(spec runnerapi.JobSpec) {
	r.t.Helper()
	if rr := r.runnerCall(fmt.Sprintf("/api/runner/jobs/%d/finish", spec.JobID), r.runner, runnerapi.FinishRequest{Result: "success"}); rr.Code != http.StatusNoContent {
		r.t.Fatalf("finish: %d %s", rr.Code, rr.Body)
	}
}

func (r *privateRuns) pushQuiet() string {
	r.t.Helper()
	sha := r.invited.commit("work", "origin/main", "quiet.txt")
	r.invited.git("push", "-q", "-o", "private", "origin", "work:refs/heads/"+quietBranch)
	return sha
}

// runOf waits for the newest Run of a ref, which a push starts in the background.
func (r *privateRuns) runOf(ref string) (number int, job int64) {
	r.t.Helper()
	for range 500 {
		err := r.db.QueryRow(`SELECT r.number, j.id FROM workflow_runs r JOIN workflow_jobs j ON j.run_id = r.id
			WHERE r.repo_id = $1 AND r.ref = $2 ORDER BY r.number DESC LIMIT 1`, r.repo.ID, ref).Scan(&number, &job)
		if err == nil {
			return number, job
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.t.Fatalf("no run of %s", ref)
	return 0, 0
}

type viewerCookie struct {
	who    string
	cookie *http.Cookie
}

func (r *privateRuns) outsiders() []viewerCookie {
	return []viewerCookie{{"signed out", &http.Cookie{Name: "theme", Value: "dark"}}, {"an uninvited writer", r.privateRepo.stranger}}
}

func TestPrivateRun_AnswersAsAnUnusedNumber(t *testing.T) {
	r := newPrivateRuns(t, map[string]string{"ci.yml": runsWorkflow})
	r.pushQuiet()
	number, job := r.runOf("refs/heads/" + quietBranch)
	page, api := r.path+"/actions/runs/N", r.api("/actions/runs/N")
	jobs := fmt.Sprintf("/jobs/%d", job)
	reads := []string{page, page + "?fetching=1", page + jobs + "/tail", page + jobs + "/log-window", page + jobs + "/log", page + jobs + "/log-search?q=a",
		page + "/artifacts/1", api, api + jobs + "/logs", api + jobs + "/logs/search?q=a", api + "/artifacts"}
	at := func(path string, n int) string { return strings.Replace(path, "/N", fmt.Sprintf("/%d", n), 1) }
	numbers := []string{fmt.Sprintf("/runs/%d", number), fmt.Sprintf("/runs/%d", unusedRun)}
	same := func(what string, hidden, unused *httptest.ResponseRecorder) {
		t.Helper()
		if got, want := answer(hidden, numbers[0], url.QueryEscape(numbers[0])), answer(unused, numbers[1], url.QueryEscape(numbers[1])); got != want {
			t.Errorf("%s: a hidden and an unused number differ:\n%s", what, firstDifference(got, want))
		}
	}
	for _, v := range r.outsiders() {
		for _, path := range reads {
			same(path+" as "+v.who, r.get(at(path, number), v.cookie), r.get(at(path, unusedRun), v.cookie))
		}
		for _, verb := range []string{"/cancel", "/rerun", "/approve", "/review"} {
			form := url.Values{"decision": {"approve"}, "attempt": {"1"}, "environment": {"production"}}
			same(verb+" as "+v.who, r.post(at(page+verb, number), form, v.cookie), r.post(at(page+verb, unusedRun), form, v.cookie))
		}
		for _, verb := range []string{"/cancel", "/rerun"} {
			same("api "+verb+" as "+v.who, r.send(http.MethodPost, at(api+verb, number), nil, v.cookie), r.send(http.MethodPost, at(api+verb, unusedRun), nil, v.cookie))
		}
		for _, path := range []string{r.path + "/actions", r.path + "/actions?branch=" + quietBranch, r.path + "/actions?source=statuses", r.api("/actions/runs")} {
			if body := strings.ReplaceAll(r.get(path, v.cookie).Body.String(), "branch="+quietBranch, ""); strings.Contains(body, "/actions"+numbers[0]) || strings.Contains(body, "quiet.txt") ||
				path == r.path+"/actions" && strings.Contains(body, quietBranch) {
				t.Errorf("%s as %s shows the hidden run", path, v.who)
			}
		}
	}
	for _, who := range []*http.Cookie{r.privateRepo.invited, r.owner} {
		if rr := r.get(at(page, number), who); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), quietBranch) {
			t.Errorf("the run page for somebody invited: %d", rr.Code)
		}
		if !strings.Contains(r.get(r.path+"/actions", who).Body.String(), numbers[0]) {
			t.Error("the list leaves the run out for somebody invited")
		}
	}
	if n := r.scan(`SELECT COUNT(*) FROM workflow_runs WHERE repo_id = $1 AND number = $2 AND status = 'queued' AND cancelled_by IS NULL`, r.repo.ID, number); n != 1 {
		t.Error("an outsider changed the run")
	}
}

func (r *privateRuns) runStatus(number int, who *http.Cookie) int {
	return r.get(r.api("/actions/runs/%d", number), who).Code
}

func TestPrivateRun_FollowsItsBranch(t *testing.T) {
	r := newPrivateRuns(t, map[string]string{"ci.yml": runsWorkflow})
	stranger := r.privateRepo.stranger
	r.invited.commit("open", "origin/main", "open.txt")
	r.invited.git("push", "-q", "origin", "open")
	number, _ := r.runOf("refs/heads/open")
	see := func(what string, want int) {
		t.Helper()
		if got := r.runStatus(number, stranger); got != want {
			t.Errorf("%s: %d, want %d", what, got, want)
		}
	}
	see("a visible branch's run", http.StatusOK)
	rr := r.send(http.MethodPost, r.api("/branches/make-private?name=open"), nil, r.privateRepo.invited)
	r.want(rr, http.StatusOK, "make private")
	see("once it is private", http.StatusNotFound)
	list := r.privateBranches()["open"]
	r.want(r.send(http.MethodPost, r.api("/invite-lists/%d/make-visible", list), nil, r.privateRepo.invited), http.StatusOK, "make visible")
	see("once it is visible again", http.StatusOK)

	r.pushQuiet()
	number, _ = r.runOf("refs/heads/" + quietBranch)
	pull := r.openPull(quietBranch, "main", r.privateRepo.invited)
	r.invited.git("push", "-q", "origin", ":"+quietBranch)
	see("after the branch is deleted", http.StatusNotFound)
	number, _ = r.runOf(fmt.Sprintf("refs/pull/%d/head", pull))
	see("the hidden pull request's run", http.StatusNotFound)
	r.want(r.send(http.MethodPatch, r.api("/pulls/%d", pull), map[string]any{"state": "closed"}, r.privateRepo.invited), http.StatusOK, "close")
	r.want(r.send(http.MethodPost, r.api("/pulls/%d/reveal", pull), nil, r.privateRepo.invited), http.StatusOK, "reveal")
	see("once the pull request is revealed", http.StatusOK)
}

func TestPrivateRun_TokensOfJobs(t *testing.T) {
	testutil.Parallel(t)
	r := newPrivateRuns(t, map[string]string{"ci.yml": runsWorkflow})
	srv := httptest.NewServer(r.h)
	t.Cleanup(srv.Close)
	base, err := url.Parse(srv.URL + r.path + ".git")
	if err != nil {
		t.Fatal(err)
	}
	// Git itself doesn't ask for a commit that no advertised ref points to, so that request is sent by hand.
	serves := func(token, sha string) bool {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, r.path+".git/git-upload-pack", strings.NewReader("0032want "+sha+"\n00000009done\n"))
		req.SetBasicAuth("x", token)
		return strings.Contains(serve(r.h, req).Body.String(), "PACK")
	}
	fetch := func(token, what string) bool {
		t.Helper()
		if !strings.HasPrefix(what, "refs/") {
			return serves(token, what)
		}
		u := *base
		u.User = url.UserPassword("x", token)
		dir := filepath.Join(t.TempDir(), "job")
		r.invited.git("init", "-q", dir)
		_, err := r.invited.run(dir, "fetch", "-q", u.String(), what)
		return err == nil
	}
	status := func(token, sha string) int {
		req := httptest.NewRequest(http.MethodPost, r.api("/statuses/%s", sha), strings.NewReader(`{"state":"success","context":"x"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		return serve(r.h, req).Code
	}
	read := func(token, path string) int {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		return serve(r.h, req).Code
	}

	quiet := r.pushQuiet()
	number, _ := r.runOf("refs/heads/" + quietBranch)
	own := r.claim()
	if own.SHA != quiet {
		t.Fatalf("claimed the job of %s", own.SHA)
	}
	open := r.stranger.commit("open", "origin/main", "open.txt")
	r.stranger.git("push", "-q", "origin", "open")
	r.runOf("refs/heads/open")
	other := r.claim()

	for kind, tokens := range map[string][2]string{"runner token": {own.Token, other.Token}, "workflow token": {own.WorkflowToken, other.WorkflowToken}} {
		mine, theirs := tokens[0], tokens[1]
		for _, what := range []string{quiet, "refs/heads/" + quietBranch, "refs/heads/main"} {
			if !fetch(mine, what) {
				t.Errorf("%s of the private run can't fetch %s", kind, what)
			}
		}
		for _, what := range []string{r.hidden, "refs/heads/" + hiddenBranch} {
			if fetch(mine, what) {
				t.Errorf("%s of the private run fetches %s of another list", kind, what)
			}
		}
		if !fetch(theirs, open) || !fetch(theirs, "refs/heads/main") {
			t.Errorf("%s of a visible run can't fetch what is visible", kind)
		}
		for _, what := range []string{quiet, "refs/heads/" + quietBranch, r.hidden, "refs/heads/" + hiddenBranch} {
			if fetch(theirs, what) {
				t.Errorf("%s of a visible run fetches %s", kind, what)
			}
		}
	}
	run := r.api("/actions/runs/%d", number)
	if a, b := read(own.WorkflowToken, run), read(other.WorkflowToken, run); a != http.StatusOK || b != http.StatusNotFound {
		t.Errorf("the private run read with its own token: %d, with another's: %d", a, b)
	}
	if a, b := status(own.WorkflowToken, quiet), status(other.WorkflowToken, quiet); a != http.StatusCreated || b != http.StatusNotFound {
		t.Errorf("a status on the private commit with its own token: %d, with another's: %d", a, b)
	}

	r.invited.git("push", "-q", "origin", ":"+quietBranch)
	if !fetch(own.Token, quiet) || !fetch(own.WorkflowToken, quiet) {
		t.Error("a job can't fetch its own commit once the branch is gone")
	}
	if fetch(other.Token, quiet) {
		t.Error("another job fetches the commit of a deleted private branch")
	}
}

func TestPrivateRun_StatusesShowNoLinkToIt(t *testing.T) {
	r := newPrivateRuns(t, map[string]string{"ci.yml": runsWorkflow})
	r.invited.git("push", "-q", "-o", "private", "origin", "origin/main:refs/heads/"+quietBranch)
	number, _ := r.runOf("refs/heads/" + quietBranch)
	main := r.tip("main")
	link := fmt.Sprintf("/actions/runs/%d", number)
	paths := []string{r.api("/statuses/%s", main), r.api("/commits/%s/status", main), r.path + "/commit/" + main, r.path + "/commits/main", r.path, r.path + "/actions?source=statuses"}
	for _, path := range paths {
		for _, v := range r.outsiders() {
			if rr := r.get(path, v.cookie); rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), link) || strings.Contains(rr.Body.String(), `"run_id"`) {
				t.Errorf("%s as %s: %d, or it links to the hidden run", path, v.who, rr.Code)
			}
		}
	}
	if !strings.Contains(r.get(paths[0], r.privateRepo.stranger).Body.String(), "ci/look") {
		t.Error("a visible commit lost its status")
	}
	if !strings.Contains(r.get(paths[0], r.privateRepo.invited).Body.String(), link) {
		t.Error("somebody invited gets no link to the run")
	}

	// Posting over a hidden commit's status would answer differently from a commit that isn't there.
	for _, sha := range []string{r.hidden, absentSHA} {
		rr := r.send(http.MethodPost, r.api("/statuses/%s", sha), map[string]any{"state": "success"}, r.privateRepo.stranger)
		r.want(rr, http.StatusNotFound, "a status on "+sha)
	}
	r.want(r.send(http.MethodPost, r.api("/statuses/%s", r.hidden), map[string]any{"state": "success"}, r.privateRepo.invited), http.StatusCreated, "invited")
	r.want(r.send(http.MethodPost, r.api("/statuses/%s", main), map[string]any{"state": "success"}, r.privateRepo.stranger), http.StatusCreated, "a visible commit")
	for who, n := range map[*http.Cookie]int{r.privateRepo.stranger: 0, r.privateRepo.invited: 1} {
		if got := strings.Count(r.get(r.path+"/actions?source=statuses", who).Body.String(), r.hidden[:7]); (got > 0) != (n > 0) {
			t.Errorf("the hidden commit is on the status list %d times, want %d", got, n)
		}
	}
}

func TestPrivateRun_RequiredChecksPassOnAPrivatePull(t *testing.T) {
	r := newPrivateRuns(t, map[string]string{"ci.yml": runsWorkflow})
	testutil.Exec(t, r.db, `INSERT INTO branch_protections (repo_id, pattern, require_status_checks) VALUES ($1, 'main', '{ci/look}')`, r.repo.ID)
	r.pushQuiet()
	r.runOf("refs/heads/" + quietBranch)
	pull := r.openPull(quietBranch, "main", r.privateRepo.invited)
	r.runOf(fmt.Sprintf("refs/pull/%d/head", pull))
	if rr := r.merge(pull, "merge", true, r.privateRepo.invited); rr.Code == http.StatusOK {
		t.Fatal("merged before its checks passed")
	}
	for range 2 {
		r.finish(r.claim())
	}
	r.want(r.merge(pull, "merge", true, r.privateRepo.invited), http.StatusOK, "merge once the checks passed")
}

func TestPrivateRun_ANotificationGoesWithThePull(t *testing.T) {
	r := newPrivateRuns(t, map[string]string{"ship.yml": shipWorkflow})
	r.pushQuiet()
	number, _ := r.runOf("refs/heads/" + quietBranch)
	pull := r.pull(r.openPull(quietBranch, "main", r.privateRepo.invited))
	if err := concurrency.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	inbox := store.NewNotificationStore(r.db)
	for _, user := range []int64{r.strangerID, r.invitedID} {
		testutil.Exec(t, r.db, `DELETE FROM notifications WHERE user_id = $1`, user)
		if err := inbox.Create(context.Background(), &model.Notification{UserID: user, ActorID: r.repo.OwnerID, ActorName: "x", Type: model.NotifRunFailed,
			RepoID: r.repo.ID, RepoName: r.repo.Name, OwnerName: r.repo.OwnerName, SubjectID: int64(number), SubjectTitle: "ship"}); err != nil {
			t.Fatal(err)
		}
	}
	for name, set := range map[string]string{
		"of a private branch":      `UPDATE workflow_runs SET pull_request_id = NULL WHERE repo_id = $1 AND number = $2 AND $3::bigint > 0`,
		"of a hidden pull request": `UPDATE workflow_runs SET list_id = NULL, pull_request_id = $3 WHERE repo_id = $1 AND number = $2`,
	} {
		testutil.Exec(t, r.db, `UPDATE workflow_runs SET list_id = $3 WHERE repo_id = $1 AND number = $2`, r.repo.ID, number, r.privateBranches()[quietBranch])
		testutil.Exec(t, r.db, set, r.repo.ID, number, pull.ID)
		for user, want := range map[int64]int{r.strangerID: 0, r.invitedID: 1} {
			if n, err := inbox.CountUnread(context.Background(), user); err != nil || n != want {
				t.Errorf("a Run %s: %d unread (%v), want %d", name, n, err, want)
			}
		}
	}
}

func TestPrivateRun_ReviewersHaveToBeInvited(t *testing.T) {
	r := newPrivateRuns(t, map[string]string{"ship.yml": shipWorkflow})
	ctx := context.Background()
	if _, err := r.svc.CIEnvironment.Create(ctx, r.repo, r.repo.OwnerID, "production"); err != nil {
		t.Fatal(err)
	}
	reviewers := []string{r.username(r.strangerID), r.username(r.invitedID)}
	if err := r.svc.CIEnvironment.Update(ctx, r.repo, r.repo.OwnerID, "production", model.CIEnvironmentRules{RequireReview: true}, reviewers); err != nil {
		t.Fatal(err)
	}
	r.pushQuiet()
	number, _ := r.runOf("refs/heads/" + quietBranch)
	page := fmt.Sprintf("%s/actions/runs/%d", r.path, number)
	if body := r.get(page, r.privateRepo.invited).Body.String(); !strings.Contains(body, "1 of 2 reviewers can") {
		t.Error("the run doesn't say that a reviewer isn't invited")
	}
	link := fmt.Sprintf("/actions/runs/%d?", number)
	for _, path := range []string{r.path + "/actions/environments", r.path + "/actions/environments/production"} {
		for _, v := range r.outsiders() {
			if strings.Contains(r.get(path, v.cookie).Body.String(), link) {
				t.Errorf("%s as %s shows the hidden deployment", path, v.who)
			}
		}
		if !strings.Contains(r.get(path, r.privateRepo.invited).Body.String(), link) {
			t.Errorf("%s leaves the deployment out for somebody invited", path)
		}
	}
	approve := url.Values{"decision": {"approve"}, "attempt": {"1"}, "environment": {"production"}}
	r.want(r.post(page+"/review", approve, r.privateRepo.stranger), http.StatusNotFound, "an uninvited reviewer")
	err := r.svc.WorkflowRun.ReviewDeployment(ctx, r.repo, number, r.strangerID, service.DeploymentDecisionInput{Environment: "production", Attempt: 1, Decision: model.DeploymentApproved})
	if err == nil {
		t.Error("the service let an uninvited reviewer decide")
	}
	asked := func(user int64) int {
		return r.scan(`SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND repo_id = $2 AND type = 'deployment_review'`, user, r.repo.ID)
	}
	r.eventually("the invited reviewer's notification", func() bool { return asked(r.invitedID) > 0 })
	testutil.WaitForBackground(t)
	if a, b := asked(r.strangerID), asked(r.invitedID); a != 0 || b != 1 {
		t.Errorf("asked the uninvited reviewer %d times and the invited one %d times", a, b)
	}
	r.want(r.post(page+"/review", approve, r.privateRepo.invited), http.StatusSeeOther, "an invited reviewer")
	if n := r.scan(`SELECT COUNT(*) FROM workflow_deployment_reviews v JOIN workflow_runs w ON w.id = v.run_id WHERE w.repo_id = $1`, r.repo.ID); n != 1 {
		t.Errorf("%d decisions, want 1", n)
	}
}

func TestPrivateRun_DispatchAndSources(t *testing.T) {
	r := newPrivateRuns(t, map[string]string{"ci.yml": runsWorkflow})
	quiet := r.pushQuiet()
	r.runOf("refs/heads/" + quietBranch)
	dispatch := func(ref string, who *http.Cookie) *httptest.ResponseRecorder {
		return r.send(http.MethodPost, r.api("/actions/dispatch"), map[string]any{"workflow": "ci.yml", "ref": ref}, who)
	}
	if got, want := answer(dispatch(quietBranch, r.privateRepo.stranger), quietBranch), answer(dispatch("absent-pla", r.privateRepo.stranger), "absent-pla"); got != want {
		t.Errorf("dispatching a hidden and an absent branch differ:\n%s", firstDifference(got, want))
	}
	rr := dispatch(quietBranch, r.privateRepo.invited)
	run := decodeAs[struct{ Number int }](t, rr, http.StatusCreated)
	if got := r.runStatus(run.Number, r.privateRepo.stranger); got != http.StatusNotFound {
		t.Errorf("a manual run of a private branch: %d for an outsider", got)
	}
	if strings.Contains(r.get(r.path+"/actions", r.privateRepo.stranger).Body.String(), quietBranch) {
		t.Error("the Run workflow form offers the hidden branch")
	}

	author := service.GitAuthor{Name: "Tester", Email: "tester@example.com"}
	for i, ref := range []string{quietBranch, quiet} {
		file := fmt.Sprintf("uses%d.yml", i)
		body := fmt.Sprintf("on: workflow_dispatch\njobs:\n  a:\n    runs-on: %s\n    steps: [{uses: \"%s/act@%s\"}]\n", r.label, strings.TrimPrefix(r.path, "/"), ref)
		if _, err := r.svc.Code.CommitFile(context.Background(), service.FullView(r.repo), "main", service.WorkflowDir+"/"+file, []byte(body), author, "Add "+file); err != nil {
			t.Fatal(err)
		}
		rr := r.send(http.MethodPost, r.api("/actions/dispatch"), map[string]any{"workflow": file, "ref": "main"}, r.privateRepo.stranger)
		got := decodeAs[struct{ Error string }](t, rr, http.StatusCreated)
		if !strings.Contains(got.Error, "has no branch or tag") && !strings.Contains(got.Error, "no branch or tag of") {
			t.Errorf("uses: @%s: %q", ref, got.Error)
		}
	}
}

func TestPrivateRun_NoWebhook(t *testing.T) {
	r := newPrivateRuns(t, map[string]string{"ci.yml": runsWorkflow})
	testutil.Exec(t, r.db, `INSERT INTO webhooks (repo_id, url, events) VALUES ($1, 'http://127.0.0.1:1/hook', 'workflow_run')`, r.repo.ID)
	r.pushQuiet()
	r.runOf("refs/heads/" + quietBranch)
	r.finish(r.claim())
	testutil.WaitForBackground(t)
	if h := r.heard(); h.hooks != 0 {
		t.Errorf("%d deliveries about a private run", h.hooks)
	}
	r.stranger.commit("open", "origin/main", "open.txt")
	r.stranger.git("push", "-q", "origin", "open")
	r.runOf("refs/heads/open")
	r.finish(r.claim())
	for range 500 {
		if r.heard().hooks == 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("no delivery about a visible run")
}
