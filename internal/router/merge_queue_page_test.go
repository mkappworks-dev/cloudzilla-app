package router_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestMergeQueuePages(t *testing.T) {
	m := newMaintained(t, false)
	p := m.privateRepo
	ctx := t.Context()
	if err := p.svc.WorkflowRun.SetRepoEnabled(ctx, p.repo.ID, true); err != nil {
		t.Fatal(err)
	}
	page := func(path string, who *http.Cookie) string {
		t.Helper()
		rr := p.get(p.path+path, who)
		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", path, rr.Code)
		}
		return rr.Body.String()
	}
	has := func(what, body string, want ...string) {
		t.Helper()
		for _, s := range want {
			if !strings.Contains(body, s) {
				t.Errorf("%s: no %q", what, s)
			}
		}
	}
	hasNot := func(what, body string, not ...string) {
		t.Helper()
		for _, s := range not {
			if strings.Contains(body, s) {
				t.Errorf("%s: shows %q", what, s)
			}
		}
	}

	numbers := map[string]int{}
	for _, b := range []string{"first", "second", "ready"} {
		p.branch(b, "main", p.strangerID)
		numbers[b] = p.openPull(b, "main", p.stranger)
	}
	hidden := p.openPull(hiddenBranch, "main", p.invited)
	status := func(sha, state string) {
		testutil.Exec(t, p.db, `INSERT INTO commit_statuses (repo_id, sha, context, state, description, target_url, creator_id) VALUES ($1, $2, 'ci/test', $3, '', '', $4)
			ON CONFLICT (repo_id, sha, context) DO UPDATE SET state = EXCLUDED.state`, p.repo.ID, sha, state, p.strangerID)
	}
	for _, sha := range []string{p.tip("first"), p.tip("second"), p.tip("ready"), p.hidden, m.first} {
		status(sha, "success")
	}

	has("without a queue", page("/queue", nil), "No merge queue")
	hasNot("the list without a queue", page("/pulls", p.stranger), `/queue"`)
	testutil.Exec(t, p.db, `INSERT INTO branch_protections (repo_id, pattern, require_status_checks, merge_queue, merge_queue_builds, allow_admin_bypass) VALUES ($1, 'main', '{ci/test}', TRUE, 2, TRUE)`, p.repo.ID)
	has("an empty queue", page("/queue", nil), "The queue is empty", "No Workflow on")
	author := service.GitAuthor{Name: "Tester", Email: "tester@example.com"}
	if _, err := p.svc.Code.CommitFile(ctx, service.FullView(p.repo), "main", service.WorkflowDir+"/ci.yml", []byte("on: merge_group\njobs:\n  test:\n    runs-on: nowhere\n    steps:\n      - run: echo\n"), author, "Add CI"); err != nil {
		t.Fatal(err)
	}
	hasNot("with a Workflow", page("/queue", nil), "No Workflow on")

	readyPath := "/pulls/" + strconv.Itoa(numbers["ready"])
	has("an empty queue on a pull request", page(readyPath, p.stranger), "Ready for the merge queue", " is empty")
	forkPath := "/pulls/" + strconv.Itoa(m.number)
	has("a fork's pull request", page(forkPath, p.stranger), "This runs code from a fork", m.first[:7], `head_sha: &#34;`+m.first)

	for _, e := range []struct {
		number int
		who    *http.Cookie
	}{{numbers["first"], p.stranger}, {numbers["second"], p.stranger}, {m.number, p.stranger}, {hidden, p.invited}} {
		p.want(p.send(http.MethodPost, p.api("/pulls/%d/queue", e.number), map[string]any{"merge_strategy": "squash", "publish_private": true, "head_sha": p.pull(e.number).HeadSHA}, e.who), http.StatusCreated, "add")
		testutil.WaitForBackground(t)
	}
	var tested string
	if err := p.db.QueryRow(`SELECT e.tested_sha FROM merge_queue_entries e JOIN merge_queue_entry_pulls m ON m.entry_id = e.id WHERE m.pull_id = $1`, p.pull(numbers["second"]).ID).Scan(&tested); err != nil {
		t.Fatal(err)
	}
	status(tested, "failure")

	writer := page("/queue", p.stranger)
	has("a writer", writer, "4 in the queue for", "2 tested at once", "Check failed", "which may be the cause", "Not tested yet.", "Fork", "A private pull request", `aria-label="Remove #`+strconv.Itoa(numbers["first"])+`"`)
	hasNot("a writer", writer, hiddenMarker, `aria-label="Remove #`+strconv.Itoa(hidden)+`"`, "Queue settings")
	hasNot("anonymous", page("/queue", nil), hiddenMarker, `aria-label="Remove #`)
	invited := page("/queue", p.invited)
	has("someone invited", invited, "Tested once", "from a fork has merged or left", `aria-label="Remove #`+strconv.Itoa(hidden)+`"`)
	hasNot("someone invited", invited, "A private pull request")
	has("the owner", page("/queue", p.owner), "Queue settings")

	has("the one that waits for the first", page("/pulls/"+strconv.Itoa(numbers["second"]), p.stranger), "2nd in the merge queue, a check failed", "Remove from queue")
	has("the one not tested", page(forkPath, p.stranger), "3rd in the merge queue", "and this one is next")
	has("one behind them", page(readyPath, p.stranger), "4 ahead")
	const skip = `x-on:click="begin(true)"`
	hasNot("a writer who can't skip", page(readyPath, p.stranger), skip)
	has("the owner", page(readyPath, p.owner), skip)
	has("the list", page("/pulls", p.stranger), "Queued · 2nd", p.path+"/queue")

	if rr := p.get(p.path+"/queue?branch="+url.QueryEscape(hiddenBranch), p.stranger); rr.Code != http.StatusNotFound {
		t.Errorf("a private branch = %d", rr.Code)
	}
	if rr := p.get(p.path+"/queue?branch=nowhere", p.stranger); rr.Code != http.StatusNotFound {
		t.Errorf("no such branch = %d", rr.Code)
	}

	ready := p.pull(numbers["ready"])
	record := func(kind, detail string) {
		if err := p.svc.PullEvent.Record(ctx, ready.ID, p.strangerID, "someone", kind, detail); err != nil {
			t.Fatal(err)
		}
	}
	record(model.PullEventQueued, "main")
	record(model.PullEventUnqueued, "ci/test failed")
	has("after it left", page(readyPath, p.stranger), `data-merge-note="left-queue"`, "ci/test failed")
	record(model.PullEventQueued, "main")
	record(model.PullEventUnqueued, "")
	hasNot("after someone removed it", page(readyPath, p.stranger), `data-merge-note="left-queue"`)
}

// A Stack goes in as one entry, so a member's place would tell that a private pull request is in it.
func TestMergeQueuePlaces_EntryWithAHiddenMember(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("open", "main", p.strangerID)
	open := p.pull(p.openPull("open", "main", p.stranger))
	hidden := p.pull(p.openPull(hiddenBranch, "main", p.invited))
	testutil.Exec(t, p.db, `INSERT INTO branch_protections (repo_id, pattern, require_status_checks, merge_queue) VALUES ($1, 'main', '{ci}', TRUE)`, p.repo.ID)
	testutil.Exec(t, p.db, `WITH q AS (INSERT INTO merge_queues (repo_id, branch) VALUES ($1, 'main') RETURNING id),
		e AS (INSERT INTO merge_queue_entries (queue_id, added_by, strategy) SELECT id, $2, 'squash' FROM q RETURNING id)
		INSERT INTO merge_queue_entry_pulls (pull_id, entry_id, position, head_sha) SELECT x.pull, e.id, x.at, '' FROM e, (VALUES ($3::bigint, 0), ($4::bigint, 1)) x(pull, at)`,
		p.repo.ID, p.invitedID, open.ID, hidden.ID)

	for viewer, want := range map[*int64]int{nil: 0, &p.strangerID: 0, &p.invitedID: 1} {
		places, err := p.svc.MergeQueue.Places(t.Context(), []int64{open.ID}, viewer)
		if err != nil || places[open.ID] != (model.MergeQueuePlace{Branch: "main", Place: want}) {
			t.Errorf("place = %+v, %v, want %d", places, err, want)
		}
	}
	path := p.path + "/pulls/" + strconv.Itoa(open.Number)
	if body := p.get(path, p.stranger).Body.String(); !strings.Contains(body, "In the merge queue") || strings.Contains(body, "1st in the merge queue") {
		t.Error("a writer outside the list reads the place, or not that it is queued")
	}
	if body := p.get(path, p.invited).Body.String(); !strings.Contains(body, "1st in the merge queue") {
		t.Error("someone on the list doesn't read the place")
	}
}

func TestMergeQueue_TheBranchShowsOnlyToItsReaders(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("open", "main", p.strangerID)
	open := p.pull(p.openPull("open", "main", p.stranger))
	testutil.Exec(t, p.db, `WITH q AS (INSERT INTO merge_queues (repo_id, branch) VALUES ($1, $3) RETURNING id),
		e AS (INSERT INTO merge_queue_entries (queue_id, added_by, strategy) SELECT id, $2, 'squash' FROM q RETURNING id)
		INSERT INTO merge_queue_entry_pulls (pull_id, entry_id, position, head_sha) SELECT $4, id, 0, '' FROM e`,
		p.repo.ID, p.invitedID, hiddenBranch, open.ID)
	if err := p.svc.PullEvent.Record(t.Context(), open.ID, p.strangerID, "someone", model.PullEventQueued, hiddenBranch); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/pulls", "/pulls/" + strconv.Itoa(open.Number)} {
		for who, sees := range map[*http.Cookie]bool{nil: false, p.stranger: false, p.invited: true} {
			body := p.get(p.path+path, who).Body.String()
			if got := strings.Contains(body, "queue?branch="+url.QueryEscape(hiddenBranch)); got != sees {
				t.Errorf("%s links the queue of the private branch = %v, want %v", path, got, sees)
			}
			if !sees && strings.Contains(body, hiddenBranch) {
				t.Errorf("%s names the private branch", path)
			}
			if path != "/pulls" && !strings.Contains(body, "added this to the") {
				t.Errorf("%s leaves the event out", path)
			}
		}
	}

	testutil.Exec(t, p.db, `UPDATE private_branches SET deleted_at = NOW() WHERE repo_id = $1 AND name = $2`, p.repo.ID, hiddenBranch)
	for who, sees := range map[*http.Cookie]bool{nil: false, p.stranger: false, p.invited: true} {
		body := p.get(p.path+"/pulls/"+strconv.Itoa(open.Number), who).Body.String()
		if event := strings.Contains(body, "queue?branch="+url.QueryEscape(hiddenBranch)); event != sees {
			t.Errorf("after the branch is deleted, its name shows = %v, want %v", event, sees)
		}
	}
}

func TestMergeQueuePage_WithCIOff(t *testing.T) {
	h, svc, db := newRouterWithCI(t, config.SMTPConfig{}, config.CIConfig{})
	suffix := testutil.UniqueSuffix(t)
	id, name := testutil.SeedUser(t, db, suffix), "testuser_"+suffix
	repo, err := svc.Repo.Create(t.Context(), id, name, "demo", "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, browserRequest(http.MethodGet, "/"+repo.OwnerName+"/demo/queue", superadminJWT(t, id, name), nil))
	if rr.Code != http.StatusOK {
		t.Errorf("status = %d", rr.Code)
	}
}
