package router_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const (
	hiddenPull, absentPull   = 2040404040, 2041414141
	hiddenRun, absentRun     = 2050505050, 2051515151
	hiddenAlert, absentAlert = 2060606060, 2061616161
	// Commits, titles, texts and files all carry a branch's name, so these are what a leak shows.
	leakBranch  = "zqhiddenzq-work"
	absentOther = "zqabsentzq-work"
	// Everybody reads this in the visible issue. Only a link would say that the number is a pull request.
	issueText = "see #2040404040"
)

// leakWorld is a repository in which everything that can point at a private branch does.
type leakWorld struct {
	*privateRuns
	sha                        string
	job, comment, thread, list int64
	invitedName                string
	issue, milestone, below    int
	project, card, column      int64
	reader                     *http.Cookie
	marks                      *regexp.Regexp
	signs                      []string
}

func newLeakWorld(t *testing.T) *leakWorld {
	t.Helper()
	r := newPrivateRuns(t, map[string]string{"ci.yml": runsWorkflow})
	w := &leakWorld{privateRuns: r}
	ctx := context.Background()
	p, owner, name := r.privateRepo, r.repo.OwnerName, r.repo.Name
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, _, w.reader = p.user("r", model.RoleReader)

	r.stranger.commit("below", "origin/main", "below.txt")
	r.stranger.git("push", "-q", "origin", "below")
	w.below = p.openPull("below", "main", p.stranger)

	w.sha = r.invited.leak(leakBranch, "origin/main", "-o", "private")
	r.invited.git("fetch", "-q")
	r.invited.commit(leakBranch, "origin/below", leakBranch+".txt")
	r.invited.git("cherry-pick", w.sha)
	w.sha = r.invited.git("rev-parse", "HEAD")
	r.invited.git("push", "-q", "-f", "origin", leakBranch)
	r.invited.git("notes", "add", "-m", hiddenMarker, w.sha)
	r.invited.git("push", "-q", "origin", "refs/notes/commits")
	number := p.openPull(leakBranch, "below", p.invited)
	pull := p.pull(number)
	_, w.job = r.runOf("refs/heads/" + leakBranch)
	w.list = p.privateBranches()[leakBranch]

	p.want(p.post(p.api("/pulls/%d/comments", number), url.Values{"body": {hiddenMarker}}, p.invited), http.StatusSeeOther, "comment")
	p.want(p.post(p.api("/pulls/%d/line_comments", number), url.Values{"path": {leakBranch + ".txt"}, "line": {"1"}, "body": {hiddenMarker}}, p.invited), http.StatusCreated, "line comment")
	must(p.db.QueryRow(`SELECT id FROM comments WHERE pull_id = $1`, pull.ID).Scan(&w.comment))
	must(p.db.QueryRow(`SELECT id FROM pull_review_threads WHERE pull_id = $1`, pull.ID).Scan(&w.thread))
	p.want(p.send(http.MethodPost, p.api("/statuses/%s", w.sha), map[string]any{"state": "success", "context": hiddenMarker}, p.invited), http.StatusCreated, "status")

	m, err := p.svc.Milestone.Create(ctx, owner, name, "v1", "", nil)
	must(err)
	w.milestone = m.Number
	must(p.svc.Milestone.SetPull(ctx, pull.ID, &m.ID))
	issue, err := p.svc.Issue.Create(ctx, owner, name, p.strangerID, "Visible", issueText, "public")
	must(err)
	w.issue = issue.Number
	must(p.svc.Issue.LinkPull(ctx, pull.ID, issue.ID))
	testutil.Exec(t, p.db, `INSERT INTO issue_events (issue_id, actor_id, actor_name, event_type, pull_id, source_repo_id) VALUES ($1, $2, 'x', 'closed', $3, $4)`,
		issue.ID, p.invitedID, pull.ID, p.repo.ID)
	testutil.Exec(t, p.db, `INSERT INTO pull_assignees (pull_id, user_id) VALUES ($1, $2)`, pull.ID, p.strangerID)
	testutil.Exec(t, p.db, `INSERT INTO pull_reviews (repo_id, pull_id, author_id, author_name, state) VALUES ($1, $2, $3, 'x', 'requested')`, p.repo.ID, pull.ID, p.strangerID)
	project, err := p.svc.Project.CreateProject(ctx, owner, name, p.invitedID, "Board", "")
	must(err)
	column, err := p.svc.Project.CreateColumn(ctx, project.ID, p.invitedID, "Todo")
	must(err)
	card, err := p.svc.Project.CreateCard(ctx, project.ID, column.ID, p.invitedID, model.CardDetails{PullID: &pull.ID, Description: hiddenMarker})
	must(err)
	w.project, w.column, w.card = project.ID, column.ID, card.ID
	must(store.NewNotificationStore(p.db).Create(ctx, &model.Notification{UserID: p.strangerID, ActorID: p.invitedID, Type: model.NotifPRComment, RepoID: p.repo.ID, RepoName: name, OwnerName: owner,
		SubjectID: hiddenPull, SubjectKind: model.ThreadKindPull, SubjectTitle: "PR of " + leakBranch, SubjectURL: fmt.Sprintf("%s/pulls/%d", p.path, hiddenPull), ActorName: "x"}))

	testutil.Exec(t, p.db, `INSERT INTO branch_protections (repo_id, pattern, require_status_checks, merge_queue) VALUES ($1, 'main', '{ci}', TRUE)`, p.repo.ID)
	testutil.Exec(t, p.db, `WITH q AS (INSERT INTO merge_queues (repo_id, branch) VALUES ($1, 'main') RETURNING id),
		e AS (INSERT INTO merge_queue_entries (queue_id, added_by, strategy, message, state, base_sha, commit_sha, tested_sha, built_at)
		      SELECT id, $2, 'squash', $5, 'testing', $4, $4, $4, NOW() FROM q RETURNING id)
		INSERT INTO merge_queue_entry_pulls (pull_id, entry_id, position, head_sha) SELECT $3, id, 0, $4 FROM e`, p.repo.ID, p.invitedID, pull.ID, w.sha, hiddenMarker)

	testutil.Exec(t, p.db, `UPDATE pull_requests SET body = '' WHERE repo_id = $1 AND number = $2`, p.repo.ID, w.below)
	// Numbers that nothing else on a page has.
	testutil.Exec(t, p.db, `UPDATE pull_requests SET number = $2 WHERE id = $1`, pull.ID, hiddenPull)
	testutil.Exec(t, p.db, `UPDATE workflow_runs SET number = $2 WHERE id = (SELECT run_id FROM workflow_jobs WHERE id = $1)`, w.job, hiddenRun)
	testutil.Exec(t, p.db, `UPDATE secret_scan_alerts SET number = $2 WHERE repo_id = $1`, p.repo.ID, hiddenAlert)
	w.invitedName = p.username(p.invitedID)
	// A random SHA can hold the digits of a number, so a number counts only outside hexadecimal.
	w.signs = []string{hiddenMarker, w.sha[:7], hiddenBranch, p.hidden[:7], "leak.env", strconv.Itoa(hiddenPull), strconv.Itoa(hiddenRun), strconv.Itoa(hiddenAlert)}
	w.marks = regexp.MustCompile(fmt.Sprintf(`%s|(^|[^0-9a-f])(%d|%d|%d)([^0-9a-f]|$)`,
		strings.Join([]string{hiddenMarker, w.sha[:7], hiddenBranch, p.hidden[:7], `leak\.env`}, "|"), hiddenPull, hiddenRun, hiddenAlert))
	return w
}

// target says which things a request names.
type target struct {
	branch, sha, marker           string
	pull, run, alert              int
	list, comment, thread, jobRow int64
}

func (w *leakWorld) hiddenTarget() target {
	return target{leakBranch, w.sha, hiddenMarker, hiddenPull, hiddenRun, hiddenAlert, w.list, w.comment, w.thread, w.job}
}

func absentTarget() target {
	const none = 1 << 40
	return target{absentOther, absentSHA, "zqabsentzq", absentPull, absentRun, absentAlert, none, none, none, none}
}

// visibleTarget names what everybody sees. Its rows are still the hidden ones, reached through a visible parent.
func (w *leakWorld) visibleTarget() target {
	at := w.hiddenTarget()
	at.branch, at.sha, at.marker = "main", w.visible, "Visible"
	at.pull, at.run, at.alert = w.below, 1, 1
	return at
}

// normal is an answer without what the request itself said.
func (t target) normal(rr *httptest.ResponseRecorder, path string) string {
	path, _, _ = strings.Cut(path, "?")
	out := answer(rr, issueText, path, url.QueryEscape(path), t.branch, t.sha, t.sha[:7], t.marker)
	for _, n := range []int{t.pull, t.run, t.alert} {
		if digits := strconv.Itoa(n); strings.Contains(out, digits) {
			out = regexp.MustCompile(`(^|[^0-9])`+digits+`($|[^0-9])`).ReplaceAllString(out, "${1}NUMBER${2}")
		}
	}
	return out
}

// fill puts t into a route's parameters. named is whether the path then names something hidden. It fails for a parameter
// nobody told it about, so that a new route is looked at.
func (w *leakWorld) fill(pattern string, t target, bySHA bool) (path string, named bool) {
	w.t.Helper()
	ref := t.branch
	if bySHA {
		ref = t.sha
	}
	type param struct{ after, name string }
	hidden := map[param]string{
		{"pulls", "{number}"}: strconv.Itoa(t.pull), {"linked-pulls", "{pullNumber}"}: strconv.Itoa(t.pull),
		{"runs", "{number}"}: strconv.Itoa(t.run), {"jobs", "{jobID}"}: strconv.FormatInt(t.jobRow, 10), {"secrets", "{number}"}: strconv.Itoa(t.alert),
		{"invite-lists", "{id}"}: strconv.FormatInt(t.list, 10), {"comments", "{id}"}: strconv.FormatInt(t.comment, 10), {"comments", "{commentID}"}: strconv.FormatInt(t.comment, 10),
		{"review_threads", "{id}"}: strconv.FormatInt(t.thread, 10), {"branches", "*"}: ref, {"compare", "*"}: "main..." + ref,
	}
	plain := map[param]string{
		{"", "{owner}"}: w.repo.OwnerName, {"repos", "{owner}"}: w.repo.OwnerName, {"fragments", "{owner}"}: w.repo.OwnerName, {"{owner}", "{repo}"}: w.repo.Name,
		{"issues", "{number}"}: strconv.Itoa(w.issue), {"linked-issues", "{issueNumber}"}: strconv.Itoa(w.issue), {"milestones", "{number}"}: strconv.Itoa(w.milestone),
		{"projects", "{id}"}: strconv.FormatInt(w.project, 10), {"cards", "{cardID}"}: strconv.FormatInt(w.card, 10), {"columns", "{colID}"}: strconv.FormatInt(w.column, 10),
		{"contents", "*"}: "README.md", {"users", "{username}"}: w.invitedName, {"members", "{username}"}: w.invitedName, {"wiki", "{slug}"}: "home",
		{"tag", "{tagName}"}: "v1", {"download", "{tag}"}: "v1", {"environments", "{name}"}: "production", {"environments", "{env}"}: "production", {"objects", "{oid}"}: strings.Repeat("0", 64),
	}
	// Rows of these say nothing of a branch, and one that isn't there will do.
	others := "approved bans discussions replies hooks keys labels releases assets protections tag-protections push-mirrors artifacts caches runners reviews line_comments " +
		"container generic {name} {version} {tag} download secrets locks settings gists raw import imports Groups ResourceTypes Schemas Users orgs teams topic invite complete reset unsubscribe static avatars v2 attachments"
	var out []string
	before := ""
	for _, s := range strings.Split(strings.Trim(pattern, "/"), "/") {
		at, isParam := param{before, s}, strings.Contains(s, "{") || s == "*"
		value, isHidden := hidden[at]
		other, isPlain := plain[at]
		switch {
		case !isParam:
			value = s
		case strings.Contains(s, "{ref}"), strings.Contains(s, "{sha}"):
			value, isHidden = strings.NewReplacer("{ref}", ref, "{sha}", ref).Replace(s), true
		case isHidden:
		case isPlain:
			value = other
		case before == "{ref}" || before == "{sha}":
			value = "README.md"
		case slices.Contains(strings.Fields(others), before):
			value = "1"
		default:
			w.t.Fatalf("%s: %s is a parameter this test doesn't know; say what it names", pattern, s)
		}
		named = named || isParam && isHidden
		out = append(out, value)
		before = s
	}
	path = "/" + strings.Join(out, "/")
	if strings.HasSuffix(pattern, "/") && path != "/" {
		path += "/"
	}
	return path, named
}

func (t target) query() string {
	q := url.Values{"q": {t.marker}, "path": {"README.md"}, "base_branch": {"main"}, "service": {"git-upload-pack"}}
	for _, name := range []string{"ref", "sha", "branch", "head", "head_branch", "name"} {
		q.Set(name, t.branch)
	}
	return "?" + q.Encode()
}

func (w *leakWorld) leaks(rr *httptest.ResponseRecorder) string {
	said := answer(rr, issueText)
	if !slices.ContainsFunc(w.signs, func(sign string) bool { return strings.Contains(said, sign) }) {
		return ""
	}
	if at := w.marks.FindStringIndex(said); at != nil {
		return clip(said[max(0, at[0]-120):])
	}
	return ""
}

func (w *leakWorld) routes(want func(method, pattern string) bool) (out [][2]string) {
	w.t.Helper()
	err := chi.Walk(w.h.(chi.Routes), func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if want(method, pattern) {
			out = append(out, [2]string{method, pattern})
		}
		return nil
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

func TestPrivateBranch_NoRouteLeaksIt(t *testing.T) {
	for _, level := range []model.ContributionLevel{model.ContributionEveryone, model.ContributionWriters} {
		t.Run("level "+string(level), func(t *testing.T) {
			testutil.Parallel(t)
			w := newLeakWorld(t)
			testutil.Exec(t, w.db, `INSERT INTO repo_contribution_levels (repo_id, pull_requests, issues, discussions, comments) VALUES ($1, $2, $2, $2, $2)`, w.repo.ID, level)
			checkNoRouteLeaks(t, w, func(pattern string) bool {
				return level == model.ContributionEveryone || strings.Contains(pattern, "{owner}/{repo}")
			})
		})
	}
}

func checkNoRouteLeaks(t *testing.T, w *leakWorld, covers func(pattern string) bool) {
	hidden, absent, visible := w.hiddenTarget(), absentTarget(), w.visibleTarget()
	viewers := []viewerCookie{{"signed out", &http.Cookie{Name: "theme", Value: "dark"}}, {"a reader", w.reader}, {"an uninvited writer", w.privateRepo.stranger}}
	shown := 0

	same := func(method, pattern, suffixHidden, suffixAbsent string, bySHA bool, body any) {
		t.Helper()
		hp, _ := w.fill(pattern, hidden, bySHA)
		ap, _ := w.fill(pattern, absent, bySHA)
		for _, v := range viewers {
			var got, want string
			// Tests of other packages change what the home page lists, between two requests too. A leak differs every time.
			for range 5 {
				got = hidden.normal(w.send(method, hp+suffixHidden, body, v.cookie), hp)
				want = absent.normal(w.send(method, ap+suffixAbsent, body, v.cookie), ap)
				if got == want {
					break
				}
			}
			if got != want {
				t.Errorf("%s %s%s as %s: hidden and absent differ\n%s", method, hp, suffixHidden, v.who, firstDifference(got, want))
			}
		}
	}
	silent := func(method, pattern, query string, body any) {
		t.Helper()
		path, _ := w.fill(pattern, visible, false)
		for _, v := range viewers {
			if said := w.leaks(w.send(method, path+query, body, v.cookie)); said != "" {
				t.Errorf("%s %s%s as %s tells of the private branch:\n%s", method, path, query, v.who, said)
			}
		}
	}

	for _, r := range w.routes(func(method, pattern string) bool { return method == http.MethodGet && covers(pattern) }) {
		pattern := r[1]
		_, named := w.fill(pattern, hidden, false)
		if named {
			same(r[0], pattern, "", "", false, nil)
			same(r[0], pattern, "", "", true, nil)
		}
		same(r[0], pattern, hidden.query(), absent.query(), false, nil)
		silent(r[0], pattern, "", nil)
		silent(r[0], pattern, absent.query(), nil)

		path, _ := w.fill(pattern, visible, false)
		if w.leaks(w.get(path, w.privateRepo.invited)) != "" && w.leaks(w.get(path, w.owner)) != "" {
			shown++
		}
	}
	if shown < 15 {
		t.Errorf("only %d routes show the private branch to people who may see it, so their silence proves little", shown)
	}

	pull, tip := *w.pull(hiddenPull), w.tip(leakBranch)
	for _, r := range w.routes(func(method, pattern string) bool {
		return strings.Contains(pattern, "{owner}/{repo}") && slices.Contains([]string{"POST", "PUT", "PATCH", "DELETE"}, method)
	}) {
		if _, named := w.fill(r[1], hidden, false); named {
			same(r[0], r[1], "", "", false, map[string]any{})
			same(r[0], r[1], "", "", true, map[string]any{})
		}
		silent(r[0], r[1], "", map[string]any{})
	}
	if now := *w.pull(hiddenPull); now.UpdatedAt != pull.UpdatedAt || now.State != pull.State || w.tip(leakBranch) != tip {
		t.Error("somebody who can't see the pull request changed it")
	}
	if l := w.readList(w.list, w.owner); len(l.Members) != 1 {
		t.Errorf("somebody who can't see the list changed it: %+v", l)
	}
	if n := w.scan(`SELECT COUNT(*) FROM secret_scan_alerts WHERE repo_id = $1 AND state = 'open'`, w.repo.ID); n != 1 {
		t.Error("somebody who can't see the alert closed it")
	}
}
