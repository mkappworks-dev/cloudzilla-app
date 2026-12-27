package router_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// listedPull is a hidden pull request that everything able to point at a pull request points at, with stranger as its
// assignee and reviewer from before the branch was private.
type listedPull struct {
	*privateRepo
	number, issue, milestone int
	id, project, column      int64
	milestoneID              int64
	plain, titled            *model.ProjectCard
}

func newListedPull(t *testing.T) *listedPull {
	p := newPrivateRepo(t)
	ctx := context.Background()
	l := &listedPull{privateRepo: p}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	owner, name := p.repo.OwnerName, p.repo.Name
	l.number = p.openPull(hiddenBranch, "main", p.invited)
	l.id = p.pull(l.number).ID

	m, err := p.svc.Milestone.Create(ctx, owner, name, "v1", "", nil)
	must(err)
	l.milestone, l.milestoneID = m.Number, m.ID
	must(p.svc.Milestone.SetPull(ctx, l.id, &m.ID))

	// Private issues have their own rule, so this one is public; its number differs from the pull request's.
	_, err = p.svc.Issue.Create(ctx, owner, name, p.strangerID, "First", "", "public")
	must(err)
	issue, err := p.svc.Issue.Create(ctx, owner, name, p.strangerID, "Second", fmt.Sprintf("see #%d", 40), "public")
	must(err)
	l.issue = issue.Number
	testutil.Exec(t, p.db, `UPDATE pull_requests SET number = 40 WHERE id = $1`, l.id)
	l.number = 40
	must(p.svc.Issue.LinkPull(ctx, l.id, issue.ID))
	testutil.Exec(t, p.db, `INSERT INTO issue_events (issue_id, actor_id, actor_name, event_type, pull_id, source_repo_id) VALUES ($1, $2, 'x', 'closed', $3, $4)`,
		issue.ID, p.invitedID, l.id, p.repo.ID)
	testutil.Exec(t, p.db, `INSERT INTO pull_assignees (pull_id, user_id) VALUES ($1, $2)`, l.id, p.strangerID)
	testutil.Exec(t, p.db, `INSERT INTO pull_reviews (repo_id, pull_id, author_id, author_name, state) VALUES ($1, $2, $3, 'x', 'requested')`, p.repo.ID, l.id, p.strangerID)

	project, err := p.svc.Project.CreateProject(ctx, owner, name, p.invitedID, "Board", "")
	must(err)
	column, err := p.svc.Project.CreateColumn(ctx, project.ID, p.invitedID, "Todo")
	must(err)
	l.project, l.column = project.ID, column.ID
	l.plain, err = p.svc.Project.CreateCard(ctx, project.ID, column.ID, p.invitedID, model.CardDetails{PullID: &l.id, Description: hiddenMarker})
	must(err)
	l.titled, err = p.svc.Project.CreateCard(ctx, project.ID, column.ID, p.invitedID, model.CardDetails{Title: "Ship", PullID: &l.id})
	must(err)
	return l
}

func (l *listedPull) named(body string) bool {
	return strings.Contains(body, "PR of ") || strings.Contains(body, "/pulls/40") || strings.Contains(body, hiddenMarker)
}

func TestPrivatePull_NoListNamesIt(t *testing.T) {
	l := newListedPull(t)
	api := "/api/v1/repos" + l.path
	type page struct {
		path     string
		signedIn bool
	}
	for _, pg := range []page{
		{l.path + "/pulls", false},
		{l.path + "/pulls?q=is%3Aopen+" + hiddenMarker, false},
		{l.path + "/pulls?q=milestone%3Av1", false},
		{api + "/pulls", false},
		{l.path + "/milestones/" + strconv.Itoa(l.milestone) + "?tab=pulls", false},
		{l.path + "/issues/" + strconv.Itoa(l.issue), false},
		{l.path + "/projects/" + strconv.FormatInt(l.project, 10), false},
		{"/search?type=pulls&q=" + hiddenMarker, false},
		{"/search/palette?q=" + hiddenMarker, false},
		{"/search/palette?q=%2340&owner=" + l.repo.OwnerName + "&repo=" + l.repo.Name, false},
		{l.path + "/issues/new", true},
		{api + "/projects/" + strconv.FormatInt(l.project, 10) + "/card-targets?q=40", true},
		{"/pulls?q=author%3A%40me", true},
		{"/pulls?q=assignee%3A%40me", true},
		{"/", true},
	} {
		for who, cookie := range map[string]*http.Cookie{"signed out": nil, "uninvited writer": l.stranger} {
			if pg.signedIn && cookie == nil {
				continue
			}
			rr := l.get(pg.path, cookie)
			body := strings.ReplaceAll(rr.Body.String(), "value=\""+hiddenMarker, "")
			if rr.Code != http.StatusOK {
				t.Errorf("%s as %s: %d", pg.path, who, rr.Code)
			}
			if strings.Contains(body, "PR of ") || strings.Contains(body, "/pulls/40") {
				t.Errorf("%s names it to a %s", pg.path, who)
			}
		}
		if pg.path == "/" || pg.path == "/pulls?q=assignee%3A%40me" {
			continue
		}
		if rr := l.get(pg.path, l.invited); !l.named(rr.Body.String()) {
			t.Errorf("%s doesn't show it to somebody invited: %d", pg.path, rr.Code)
		}
	}
}

func TestPrivatePull_TotalsAgreeWithTheRows(t *testing.T) {
	l := newListedPull(t)
	ctx := context.Background()
	for i := range 2 {
		name := fmt.Sprintf("open-%d", i)
		l.branch(name, "main", l.strangerID)
		l.openPull(name, "main", l.stranger)
	}
	for who, tc := range map[string]struct {
		cookie *http.Cookie
		id     *int64
		want   int
	}{"signed out": {nil, nil, 2}, "uninvited writer": {l.stranger, &l.strangerID, 2}, "invited": {l.invited, &l.invitedID, 3}, "owner": {l.owner, &l.repo.OwnerID, 3}} {
		if got := l.get("/api/v1/repos"+l.path+"/pulls?per_page=1", tc.cookie).Header().Get("X-Total-Count"); got != strconv.Itoa(tc.want) {
			t.Errorf("%s: API total %s, want %d", who, got, tc.want)
		}
		v, err := l.svc.RefAccess.View(ctx, l.repo, tc.id)
		if err != nil {
			t.Fatal(err)
		}
		_, total, err := l.svc.Pull.ListWithCIStatus(ctx, v, store.ListFilter{State: "open", Limit: 1})
		if err != nil || total != tc.want {
			t.Errorf("%s: list total %d (%v), want %d", who, total, err, tc.want)
		}
		states, err := l.svc.Pull.CountByState(ctx, v)
		open, err2 := l.svc.Pull.CountOpen(ctx, v)
		byRepo, err3 := l.svc.Pull.CountOpenByRepoIDs(ctx, []int64{l.repo.ID}, tc.id)
		if err != nil || err2 != nil || err3 != nil || states.Open != tc.want || open != tc.want || byRepo[l.repo.ID] != tc.want {
			t.Errorf("%s: %d by state, %d open, %d by repository, want %d", who, states.Open, open, byRepo[l.repo.ID], tc.want)
		}
		since := time.Now().Add(-time.Hour)
		created, err := l.svc.Pull.CountCreatedSince(ctx, v, since)
		weekly, err2 := l.svc.Pull.WeeklyCreated(ctx, v, 1)
		if err != nil || err2 != nil || created != tc.want || len(weekly) != 1 || weekly[0] != tc.want {
			t.Errorf("%s: pulse counts %d opened, %v by week, want %d", who, created, weekly, tc.want)
		}
		// The hidden pull request is the milestone's only one.
		milestone, _, err := l.svc.Milestone.PullCounts(ctx, v, l.milestoneID)
		if err != nil || milestone != tc.want-2 {
			t.Errorf("%s: milestone counts %d, want %d (%v)", who, milestone, tc.want-2, err)
		}
		testutil.Exec(t, l.db, `UPDATE pull_requests SET state = 'merged', merged_at = NOW() WHERE id = $1`, l.id)
		merged, err := l.svc.Pull.CountMergedSince(ctx, v, since)
		if err != nil || merged != tc.want-2 {
			t.Errorf("%s: pulse counts %d merged, want %d (%v)", who, merged, tc.want-2, err)
		}
		testutil.Exec(t, l.db, `UPDATE pull_requests SET state = 'open', merged_at = NULL WHERE id = $1`, l.id)
	}
	counts, err := l.svc.Pull.CountsForUser(ctx, l.strangerID)
	if err != nil || counts["assigned:open"] != 0 || counts["review_requested:open"] != 0 || counts["all:open"] != 2 {
		t.Errorf("personal counts = %v, %v", counts, err)
	}
	if n, err := l.svc.Pull.CountOpenAssignedTo(ctx, l.strangerID); err != nil || n != 0 {
		t.Errorf("assigned count = %d, %v", n, err)
	}
	testutil.Exec(t, l.db, `UPDATE pull_requests SET author_id = $2 WHERE id = $1`, l.id, l.strangerID)
	if n, err := l.svc.Pull.CountOpenAuthoredBy(ctx, l.strangerID); err != nil || n != 2 {
		t.Errorf("an author who isn't invited any more counts %d, want 2 (%v)", n, err)
	}
}

func TestPrivatePull_IntoAPrivateBranchIsNotNamedOnItsVisibleHead(t *testing.T) {
	p := newPrivateRepo(t)
	p.branch("open-head", "main", p.strangerID)
	p.openPull("open-head", hiddenBranch, p.invited)
	for name, tc := range map[string]struct {
		id   *int64
		want int
	}{"signed out": {nil, 0}, "uninvited": {&p.strangerID, 0}, "invited": {&p.invitedID, 1}} {
		byHead, err := store.NewPullStore(p.db).ListOpenByHeadBranches(context.Background(), p.repo.ID, []string{"open-head"}, tc.id)
		if err != nil || len(byHead["open-head"]) != tc.want {
			t.Errorf("%s: %v (%v), want %d", name, byHead, err, tc.want)
		}
	}
}

func TestPrivatePull_ItsPeopleAreNotOfferedAsFilters(t *testing.T) {
	l := newListedPull(t)
	ctx := context.Background()
	author, assignee := l.username(l.invitedID), l.repo.OwnerName
	testutil.Exec(t, l.db, `INSERT INTO pull_assignees (pull_id, user_id) SELECT $1, id FROM users WHERE username = $2`, l.id, assignee)
	for _, tc := range []struct {
		viewer *int64
		want   bool
	}{{nil, false}, {&l.strangerID, false}, {&l.invitedID, true}} {
		names, err := l.svc.Issue.Participants(ctx, l.repo.OwnerName, l.repo.Name, tc.viewer)
		if err != nil {
			t.Fatal(err)
		}
		for _, who := range []string{author, assignee} {
			if slices.Contains(names, who) != tc.want {
				t.Errorf("viewer %v: participants %v, want %s listed = %v", tc.viewer, names, who, tc.want)
			}
		}
	}
}

func TestPrivatePull_ItsCardIsBlankAndStaysPut(t *testing.T) {
	l := newListedPull(t)
	ctx := context.Background()
	cols, err := l.svc.Project.ListColumnsWithCardsExpanded(ctx, l.project, &l.strangerID)
	if err != nil {
		t.Fatal(err)
	}
	if c := cols[0].Cards[0]; c.Kind != "hidden" || c.Description != "" || c.LinkNumber != 0 || c.Title != "" {
		t.Errorf("card = %+v", c)
	}
	api := func(card int64) string {
		return fmt.Sprintf("/api/v1/repos%s/projects/%d/cards/%d", l.path, l.project, card)
	}
	move := map[string]any{"column_id": l.column, "position": 1}
	for _, req := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPatch, api(l.plain.ID), move},
		{http.MethodPatch, api(l.plain.ID) + "/details", map[string]any{"title": "mine"}},
		{http.MethodPatch, api(l.plain.ID) + "/fields", map[string]any{"title": "mine"}},
		{http.MethodDelete, api(l.plain.ID), nil},
	} {
		if rr := l.send(req.method, req.path, req.body, l.stranger); rr.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d %s", req.method, req.path, rr.Code, rr.Body)
		}
	}

	if rr := l.send(http.MethodPatch, api(l.titled.ID)+"/fields", map[string]any{"description": "new", "pull_id": nil}, l.stranger); rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), `"pull_id":`) {
		t.Errorf("editing a titled card: %d %s", rr.Code, rr.Body)
	}
	var pullID *int64
	if err := l.db.QueryRow(`SELECT pull_id FROM project_cards WHERE id = $1`, l.titled.ID).Scan(&pullID); err != nil || pullID == nil {
		t.Errorf("the edit dropped the link nobody showed its editor: %v, %v", pullID, err)
	}
	add := func(id int64) string {
		return answer(l.send(http.MethodPost, fmt.Sprintf("/api/v1/repos%s/projects/%d/cards", l.path, l.project), map[string]any{"column_id": l.column, "pull_id": id}, l.stranger))
	}
	if got, want := add(l.id), add(1<<40); got != want {
		t.Errorf("linking it: %s\nan absent one: %s", got, want)
	}
	if rr := l.send(http.MethodPatch, api(l.plain.ID), move, l.invited); rr.Code != http.StatusNoContent {
		t.Errorf("moved by somebody invited: %d %s", rr.Code, rr.Body)
	}
}
