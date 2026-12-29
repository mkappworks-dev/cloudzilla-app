package seed_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/seed"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var testNow = time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)

func newInstance(t *testing.T) (*service.Services, *sql.DB, string) {
	t.Helper()
	db := testutil.OpenFreshTestDB(t)
	root := t.TempDir()
	cfg := &config.Config{
		Auth:    config.AuthConfig{JWTSecret: "seed-test-secret-0123456789abcdef", JWTExpiry: time.Hour, CookieName: "cz_seed_test"},
		Release: config.ReleaseConfig{MaxAssetBytes: 1 << 20, MaxAssets: 5},
		Git:     config.GitConfig{ReposRoot: root},
	}
	return service.New(store.New(db), cfg), db, root
}

func count(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func smallWorld(seedValue uint64) seed.Options {
	return seed.Options{Users: 6, Orgs: 2, Repos: 5, Seed: seedValue, Now: testNow}
}

func TestRun_SeedsAFreshInstance(t *testing.T) {
	svcs, db, root := newInstance(t)
	ctx := context.Background()

	rep, err := seed.Run(ctx, svcs, root, smallWorld(7))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	for _, c := range []struct {
		query string
		want  int
	}{
		{`SELECT count(*) FROM users WHERE username NOT IN ('ghost', 'cloudzilla-actions')`, rep.Users},
		{`SELECT count(*) FROM organizations`, rep.Orgs},
		{`SELECT count(*) FROM repositories`, rep.Repos},
		{`SELECT count(*) FROM issues`, rep.Issues},
		{`SELECT count(*) FROM pull_requests`, rep.Pulls},
		{`SELECT count(*) FROM discussions`, rep.Discussions},
		{`SELECT count(*) FROM releases`, rep.Releases},
		{`SELECT count(*) FROM stars`, rep.Stars},
		{`SELECT count(*) FROM gists`, rep.Gists},
	} {
		if got := count(t, db, c.query); got != c.want {
			t.Errorf("%s = %d, report says %d", c.query, got, c.want)
		}
	}
	if rep.Users != 7 || rep.Orgs != 2 || rep.Repos != 6 {
		t.Errorf("report = %+v, want 7 users (admin included), 2 orgs, 5 repos and a fork", rep)
	}
	if rep.Pulls == 0 || count(t, db, `SELECT count(*) FROM pull_requests WHERE state = 'merged'`) == 0 {
		t.Errorf("want merged pull requests, report %+v", rep)
	}
	unrecorded := count(t, db, `SELECT count(*) FROM pull_requests WHERE state = 'merged'
		AND (merged_commit_sha IS NULL OR merged_base_sha IS NULL OR merged_head_sha IS NULL)`)
	if unrecorded != 0 {
		t.Errorf("%d merged pull requests lack a merge commit or range", unrecorded)
	}
	if n := count(t, db, `SELECT count(*) FROM pull_events WHERE event_type = 'merged' AND detail = ''`); n != 0 {
		t.Errorf("%d merged events have no commit count", n)
	}

	if n := count(t, db, `SELECT count(*) FROM users u WHERE u.username NOT IN ('ghost', 'cloudzilla-actions') AND NOT EXISTS (SELECT 1 FROM saved_replies s WHERE s.user_id = u.id)`); n != 0 {
		t.Errorf("%d people have no saved replies", n)
	}

	if _, _, err := svcs.User.Authenticate(ctx, seed.AdminEmail, seed.DefaultPassword); err != nil {
		t.Errorf("admin cannot sign in with the default password: %v", err)
	}
	if n := count(t, db, `SELECT count(*) FROM users WHERE is_superadmin`); n != 1 {
		t.Errorf("%d superadmins, want 1", n)
	}

	old := count(t, db, `SELECT count(*) FROM commit_day_counts WHERE day < '2026-09-01'`)
	if old == 0 {
		t.Error("no commit_day_counts before September: history was not backdated or not ingested")
	}
	if n := count(t, db, `SELECT count(*) FROM events WHERE event_type = 'push'`); n == 0 {
		t.Error("no push events recorded")
	}
}

func TestRun_SeedsEveryShapeTheUIRenders(t *testing.T) {
	svcs, db, root := newInstance(t)
	// Milestones scale with repo popularity, which is skewed low, so five repos rarely carry every shape.
	rep, err := seed.Run(context.Background(), svcs, root, seed.Options{Users: 14, Orgs: 2, Repos: 14, Seed: 7, Now: testNow})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	for _, c := range []struct{ name, query string }{
		{"issue open", `SELECT count(*) FROM issues WHERE state = 'open'`},
		{"issue closed", `SELECT count(*) FROM issues WHERE state = 'closed'`},
		{"private repository the superadmin owns", `SELECT count(*) FROM repositories r JOIN users u ON u.username = r.owner_name WHERE r.private AND u.is_superadmin`},
		{"pull open", `SELECT count(*) FROM pull_requests WHERE state = 'open' AND NOT is_draft`},
		{"pull draft", `SELECT count(*) FROM pull_requests WHERE state = 'open' AND is_draft`},
		{"pull merged", `SELECT count(*) FROM pull_requests WHERE state = 'merged'`},
		{"pull closed", `SELECT count(*) FROM pull_requests WHERE state = 'closed'`},
		{"stack of three", `SELECT count(*) FROM (SELECT stack_id FROM pull_requests WHERE stack_id IS NOT NULL GROUP BY stack_id HAVING count(*) = 3) st`},
		{"pull that needs a restack", `SELECT count(*) FROM pull_requests WHERE needs_restack AND restack_reason <> ''`},
		{"pull in a milestone", `SELECT count(*) FROM pull_requests WHERE milestone_id IS NOT NULL`},
		{"private branch someone is invited to, with an open pull request", `SELECT count(*) FROM private_branches b
			JOIN pull_requests p ON p.repo_id = b.repo_id AND p.head_branch = b.name AND p.head_list_id = b.list_id AND p.state = 'open'
			JOIN invite_list_members m ON m.list_id = b.list_id WHERE b.deleted_at IS NULL`},
		{"release published", `SELECT count(*) FROM releases WHERE NOT is_draft AND NOT is_prerelease`},
		{"release prerelease", `SELECT count(*) FROM releases WHERE NOT is_draft AND is_prerelease`},
		{"release draft", `SELECT count(*) FROM releases WHERE is_draft`},
		{"open milestone with issues", `SELECT count(DISTINCT m.id) FROM milestones m JOIN issues i ON i.milestone_id = m.id WHERE m.state = 'open'`},
		{"closed milestone with issues", `SELECT count(DISTINCT m.id) FROM milestones m JOIN issues i ON i.milestone_id = m.id WHERE m.state = 'closed'`},
		{"milestone due in the past", `SELECT count(*) FROM milestones WHERE due_date < '2026-10-01'`},
		{"milestone due in the future", `SELECT count(*) FROM milestones WHERE due_date > '2026-10-01'`},
		{"issue with labels and assignee", `SELECT count(*) FROM issues i WHERE EXISTS (SELECT 1 FROM issue_labels l WHERE l.issue_id = i.id) AND EXISTS (SELECT 1 FROM issue_assignees a WHERE a.issue_id = i.id)`},
		{"board with three columns", `SELECT count(*) FROM (SELECT project_id FROM project_columns GROUP BY project_id HAVING count(*) >= 3) b`},
		{"closed board", `SELECT count(*) FROM projects WHERE closed_at IS NOT NULL`},
		{"open board", `SELECT count(*) FROM projects WHERE closed_at IS NULL`},
		{"note with description and due date", `SELECT count(*) FROM project_cards WHERE title <> '' AND note <> '' AND due_date IS NOT NULL AND issue_id IS NULL AND pull_id IS NULL`},
		{"note with assignees and labels", `SELECT count(*) FROM project_cards c WHERE c.title <> '' AND EXISTS (SELECT 1 FROM card_assignees a WHERE a.card_id = c.id) AND EXISTS (SELECT 1 FROM card_labels l WHERE l.card_id = c.id)`},
		{"titled note linked to an issue", `SELECT count(*) FROM project_cards WHERE title <> '' AND issue_id IS NOT NULL`},
		{"plain issue card", `SELECT count(*) FROM project_cards WHERE title = '' AND issue_id IS NOT NULL`},
		{"plain pull card", `SELECT count(*) FROM project_cards WHERE title = '' AND pull_id IS NOT NULL`},
		{"overdue card", `SELECT count(*) FROM project_cards WHERE due_date < '2026-10-01'`},
		{"repository with more contributors than the sidebar lists", `SELECT count(*) FROM (SELECT repo_id FROM contributor_week_stats GROUP BY repo_id HAVING count(DISTINCT user_id) > 10) b`},
		{"open pull request from the superadmin's fork", `SELECT count(*) FROM pull_requests p JOIN repositories f ON f.id = p.head_repo_id WHERE p.state = 'open' AND f.owner_name = 'siteadmin' AND f.fork_of_id = p.repo_id`},
		{"gists sharing a description", `SELECT count(*) FROM gists a JOIN gists b ON a.owner_id = b.owner_id AND a.description = b.description AND a.id < b.id`},
		{"gist without a description", `SELECT count(*) FROM gists WHERE description = ''`},
		{"open pull request reviewed by two deleted accounts", `SELECT count(*) FROM pull_requests p WHERE p.state = 'open' AND (SELECT count(*) FROM pull_reviews v WHERE v.pull_id = p.id AND v.author_id = ghost_user_id()) = 2`},
		{"discussion with a reply by a deleted account", `SELECT count(*) FROM discussion_replies WHERE author_id = ghost_user_id()`},
		{"audit entry with details", `SELECT count(*) FROM audit_log WHERE metadata->>'from' <> ''`},
		{"audit entry with an IPv6 address", `SELECT count(*) FROM audit_log WHERE ip_address LIKE '%:%'`},
		{"audit entry without an account or address", `SELECT count(*) FROM audit_log WHERE actor_id IS NULL AND ip_address = ''`},
		{"issue with several assignees", `SELECT count(*) FROM (SELECT issue_id FROM issue_assignees GROUP BY issue_id HAVING count(*) > 1) x`},
		{"private gist of the superadmin", `SELECT count(*) FROM gists WHERE NOT public AND owner_name = 'siteadmin'`},
		{"gist with a star, a comment and a fork", `SELECT count(*) FROM gists g WHERE EXISTS (SELECT 1 FROM gist_stars s WHERE s.gist_id = g.id) AND EXISTS (SELECT 1 FROM gist_comments c WHERE c.gist_id = g.id) AND EXISTS (SELECT 1 FROM gists f WHERE f.forked_from_id = g.id)`},
		{"card referencing a seeded issue", `SELECT count(*) FROM project_cards c JOIN project_columns pc ON pc.id = c.column_id JOIN projects p ON p.id = pc.project_id JOIN issues i ON i.repo_id = p.repo_id AND c.note LIKE '%#' || i.number || '%'`},
	} {
		if got := count(t, db, c.query); got == 0 {
			t.Errorf("no %s", c.name)
		}
	}

	var owner, name string
	if err := db.QueryRow(`SELECT owner_name, name FROM repositories ORDER BY id LIMIT 1`).Scan(&owner, &name); err != nil {
		t.Fatal(err)
	}
	if p, err := svcs.Code.ListBranchPage(context.Background(), service.FullViewOf(owner, name), "main", "", "", 2, 20); err != nil || len(p.Rows) == 0 {
		t.Errorf("%s/%s has no second page of branches (err %v)", owner, name, err)
	}

	if got := count(t, db, `SELECT count(*) FROM projects`); got != rep.Projects {
		t.Errorf("projects = %d, report says %d", got, rep.Projects)
	}
	if got := count(t, db, `SELECT count(*) FROM project_cards`); got != rep.Cards {
		t.Errorf("cards = %d, report says %d", got, rep.Cards)
	}
	if got := count(t, db, `SELECT count(*) FROM issues`); got != rep.Issues {
		t.Errorf("issues = %d, report says %d: a converted card creates an issue the report must count", got, rep.Issues)
	}
}

func TestRun_FillsEveryRepository(t *testing.T) {
	svcs, db, root := newInstance(t)
	backend, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svcs.WithStorage(backend)
	ctx := context.Background()
	rep, err := seed.Run(ctx, svcs, root, smallWorld(3))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	for _, c := range []struct{ name, exists string }{
		{"website and license", `r.website <> '' AND r.license <> ''`},
		{"issue with every field", `EXISTS (SELECT 1 FROM issues i WHERE i.repo_id = r.id AND i.priority <> '' AND i.milestone_id IS NOT NULL AND i.is_pinned
			AND EXISTS (SELECT 1 FROM issue_labels l WHERE l.issue_id = i.id) AND EXISTS (SELECT 1 FROM issue_assignees a WHERE a.issue_id = i.id)
			AND EXISTS (SELECT 1 FROM comments c WHERE c.issue_id = i.id))`},
		{"locked issue", `EXISTS (SELECT 1 FROM issues i WHERE i.repo_id = r.id AND i.is_locked)`},
		{"private issue with an assignee", `EXISTS (SELECT 1 FROM issues i JOIN issue_assignees a ON a.issue_id = i.id WHERE i.repo_id = r.id AND i.visibility = 'private')`},
		{"issue closed as not planned", `EXISTS (SELECT 1 FROM issues i WHERE i.repo_id = r.id AND i.close_reason = 'not_planned')`},
		{"open pull request with a review and line comments", `EXISTS (SELECT 1 FROM pull_requests p WHERE p.repo_id = r.id AND p.state = 'open' AND NOT p.is_draft
			AND EXISTS (SELECT 1 FROM pull_reviews v WHERE v.pull_id = p.id) AND EXISTS (SELECT 1 FROM pull_line_comments l WHERE l.pull_id = p.id))`},
		{"resolved review thread", `EXISTS (SELECT 1 FROM pull_requests p JOIN pull_review_threads t ON t.pull_id = p.id WHERE p.repo_id = r.id AND t.resolved_at IS NOT NULL)`},
		{"draft pull request", `EXISTS (SELECT 1 FROM pull_requests p WHERE p.repo_id = r.id AND p.state = 'open' AND p.is_draft)`},
		{"closed pull request", `EXISTS (SELECT 1 FROM pull_requests p WHERE p.repo_id = r.id AND p.state = 'closed')`},
		{"commit status", `EXISTS (SELECT 1 FROM commit_statuses s WHERE s.repo_id = r.id)`},
		{"closed milestone", `EXISTS (SELECT 1 FROM milestones m WHERE m.repo_id = r.id AND m.state = 'closed')`},
		{"milestone without a date", `EXISTS (SELECT 1 FROM milestones m WHERE m.repo_id = r.id AND m.due_date IS NULL)`},
		{"board", `EXISTS (SELECT 1 FROM projects p WHERE p.repo_id = r.id AND p.closed_at IS NULL)`},
		{"answered question", `EXISTS (SELECT 1 FROM discussions d WHERE d.repo_id = r.id AND d.answer_id IS NOT NULL)`},
		{"locked discussion", `EXISTS (SELECT 1 FROM discussions d WHERE d.repo_id = r.id AND d.is_locked)`},
		{"release with files", `EXISTS (SELECT 1 FROM release_assets a WHERE a.repo_id = r.id)`},
		{"draft release", `EXISTS (SELECT 1 FROM releases e WHERE e.repo_id = r.id AND e.is_draft)`},
	} {
		if n := count(t, db, `SELECT count(*) FROM repositories r WHERE r.fork_of_id IS NULL AND NOT (`+c.exists+`)`); n != 0 {
			t.Errorf("%d of %d repositories have no %s", n, rep.Repos, c.name)
		}
	}

	rows, err := db.Query(`SELECT owner_name, name FROM repositories WHERE fork_of_id IS NULL`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	pages := 0
	for rows.Next() {
		var owner, name string
		if err := rows.Scan(&owner, &name); err != nil {
			t.Fatal(err)
		}
		slugs, err := svcs.Code.WikiPageList(ctx, owner, name)
		if err != nil {
			t.Fatal(err)
		}
		if len(slugs) == 0 || slugs[0] != "Home" {
			t.Errorf("%s/%s wiki pages = %v, want Home first", owner, name, slugs)
		}
		pages += len(slugs)

		var base, head string
		if err := db.QueryRow(`SELECT base_branch, head_branch FROM pull_requests p JOIN repositories r ON r.id = p.repo_id
			WHERE r.owner_name = $1 AND r.name = $2 AND p.base_branch = 'release/next'`, owner, name).Scan(&base, &head); err != nil {
			t.Fatalf("%s/%s pull request into a release branch: %v", owner, name, err)
		}
		if m, err := svcs.Code.Mergeability(ctx, service.FullViewOf(owner, name), base, head); err != nil || !m.HasConflicts {
			t.Errorf("%s/%s %s into %s = %+v (err %v), want a conflict", owner, name, head, base, m, err)
		}
		if ahead, err := svcs.Code.NewestBranchAhead(ctx, service.FullViewOf(owner, name), service.FullViewOf("", ""), "main"); err != nil || !strings.HasPrefix(ahead, "chore/") {
			t.Errorf("%s/%s newest branch ahead = %q (err %v), want the one without a pull request", owner, name, ahead, err)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if pages != rep.WikiPages {
		t.Errorf("wiki pages = %d, report says %d", pages, rep.WikiPages)
	}
}

func TestRun_RefusesAnInstanceThatAlreadyHasAccounts(t *testing.T) {
	svcs, db, root := newInstance(t)
	ctx := context.Background()
	if _, err := seed.Run(ctx, svcs, root, seed.Options{Users: 1, Repos: 1, Seed: 1, Now: testNow}); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	before := count(t, db, `SELECT count(*) FROM users`)

	_, err := seed.Run(ctx, svcs, t.TempDir(), seed.Options{Users: 1, Repos: 1, Seed: 2, Now: testNow})
	if !errors.Is(err, seed.ErrNotFresh) {
		t.Fatalf("second Run err = %v, want ErrNotFresh", err)
	}
	if after := count(t, db, `SELECT count(*) FROM users`); after != before {
		t.Errorf("refused Run still created users: %d -> %d", before, after)
	}
}

func TestRun_RefusesANonEmptyReposRoot(t *testing.T) {
	svcs, db, root := newInstance(t)
	if err := os.WriteFile(filepath.Join(root, "leftover"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := seed.Run(context.Background(), svcs, root, smallWorld(1))
	if !errors.Is(err, seed.ErrNotFresh) {
		t.Fatalf("err = %v, want ErrNotFresh", err)
	}
	if n := count(t, db, `SELECT count(*) FROM users WHERE username NOT IN ('ghost', 'cloudzilla-actions')`); n != 0 {
		t.Errorf("refused Run created %d users", n)
	}
}

func TestRun_SameSeedBuildsTheSameWorld(t *testing.T) {
	// Each query yields one stable-keyed line per row; database ids never appear.
	fingerprints := map[string]string{
		"repositories": `SELECT owner_name || '/' || name FROM repositories`,
		"milestones":   `SELECT r.owner_name || '/' || r.name || ' ' || m.title || ' ' || m.state || ' ' || coalesce((m.due_date - $1::timestamptz)::text, '') FROM milestones m JOIN repositories r ON r.id = m.repo_id`,
		"issues":       `SELECT r.owner_name || '/' || r.name || '#' || i.number || ' ' || i.state || ' ' || coalesce(m.title, '') FROM issues i JOIN repositories r ON r.id = i.repo_id LEFT JOIN milestones m ON m.id = i.milestone_id`,
		"pulls":        `SELECT r.owner_name || '/' || r.name || '#' || p.number || ' ' || p.state || ' draft=' || p.is_draft || ' ' || coalesce(m.title, '') FROM pull_requests p JOIN repositories r ON r.id = p.repo_id LEFT JOIN milestones m ON m.id = p.milestone_id`,
		"releases":     `SELECT r.owner_name || '/' || r.name || ' ' || e.tag_name || ' draft=' || e.is_draft || ' pre=' || e.is_prerelease FROM releases e JOIN repositories r ON r.id = e.repo_id`,
		"projects":     `SELECT r.owner_name || '/' || r.name || ' ' || p.name || ' closed=' || (p.closed_at IS NOT NULL) FROM projects p JOIN repositories r ON r.id = p.repo_id`,
		"cards": `SELECT r.owner_name || '/' || r.name || ' ' || p.name || ' [' || pc.name || '] ' || c.title || ' | ' || c.note || ' | due=' || coalesce((c.due_date - ($1::timestamptz AT TIME ZONE 'UTC')::date)::text, '') ||
			' | ' || CASE WHEN i.id IS NOT NULL THEN 'issue#' || i.number WHEN pr.id IS NOT NULL THEN 'pull#' || pr.number ELSE 'note' END ||
			' | @' || coalesce((SELECT string_agg(u.username, ',' ORDER BY u.username) FROM card_assignees a JOIN users u ON u.id = a.user_id WHERE a.card_id = c.id), '') ||
			' | ' || coalesce((SELECT string_agg(l.name, ',' ORDER BY l.name) FROM card_labels cl JOIN labels l ON l.id = cl.label_id WHERE cl.card_id = c.id), '')
			FROM project_cards c JOIN project_columns pc ON pc.id = c.column_id JOIN projects p ON p.id = pc.project_id
			JOIN repositories r ON r.id = p.repo_id LEFT JOIN issues i ON i.id = c.issue_id LEFT JOIN pull_requests pr ON pr.id = c.pull_id`,
	}
	world := func(now time.Time) map[string][]string {
		svcs, db, root := newInstance(t)
		if _, err := seed.Run(context.Background(), svcs, root, seed.Options{Users: 8, Orgs: 2, Repos: 14, Seed: 9, Now: now}); err != nil {
			t.Fatalf("Run: %v", err)
		}
		out := map[string][]string{}
		for name, query := range fingerprints {
			var args []any
			if strings.Contains(query, "$1") {
				args = append(args, now)
			}
			rows, err := db.Query(query, args...)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			for rows.Next() {
				var line string
				if err := rows.Scan(&line); err != nil {
					t.Fatal(err)
				}
				out[name] = append(out[name], line)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			_ = rows.Close()
			slices.Sort(out[name])
		}
		return out
	}
	// A Thursday noon and a Saturday evening.
	a, b := world(testNow), world(testNow.Add(55*time.Hour))
	for name := range fingerprints {
		if len(a[name]) == 0 {
			t.Errorf("%s: empty fingerprint, the comparison proves nothing", name)
		}
		if slices.Equal(a[name], b[name]) {
			continue
		}
		for _, line := range a[name] {
			if !slices.Contains(b[name], line) {
				t.Errorf("%s only in the first run: %s", name, line)
			}
		}
		for _, line := range b[name] {
			if !slices.Contains(a[name], line) {
				t.Errorf("%s only in the second run: %s", name, line)
			}
		}
	}
}

func TestRun_SeedsFinishedWorkflowRuns(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	root := t.TempDir()
	cfg := &config.Config{
		Auth:    config.AuthConfig{JWTSecret: "seed-test-secret-0123456789abcdef", JWTExpiry: time.Hour, CookieName: "cz_seed_test"},
		Release: config.ReleaseConfig{MaxAssetBytes: 1 << 20, MaxAssets: 5},
		Git:     config.GitConfig{ReposRoot: root},
		CI:      config.DefaultCI(),
	}
	backend, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svcs := service.New(store.New(db), cfg).WithStorage(backend)
	rep, err := seed.Run(context.Background(), svcs, root, smallWorld(7))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := count(t, db, `SELECT count(*) FROM workflow_runs`); got != rep.Runs || got == 0 {
		t.Fatalf("workflow_runs = %d, report says %d", got, rep.Runs)
	}
	if n := count(t, db, `SELECT count(DISTINCT r.id) FROM workflow_runs w JOIN repositories r ON r.id = w.repo_id
		WHERE r.owner_name = 'siteadmin'`); n != 1 {
		t.Errorf("runs belong to %d of the admin's repositories, want 1", n)
	}
	for _, status := range []string{"success", "failure", "cancelled"} {
		if count(t, db, `SELECT count(*) FROM workflow_runs WHERE status = '`+status+`'`) == 0 {
			t.Errorf("no %s run", status)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM workflow_runs WHERE status IN ('queued', 'running')`); n != 0 {
		t.Errorf("%d runs left unfinished", n)
	}
	if count(t, db, `SELECT count(*) FROM workflow_log_chunks`) == 0 {
		t.Error("finished jobs have no logs")
	}
	if count(t, db, `SELECT count(*) FROM commit_statuses WHERE context LIKE 'ci/%'`) == 0 {
		t.Error("no ci/ commit statuses, so pull request checks stay empty")
	}
}

func TestRun_LeavesTheSuperadminSomethingOnEveryAccountTab(t *testing.T) {
	svcs, db, root := newInstance(t)
	ctx := context.Background()
	if _, err := seed.Run(ctx, svcs, root, seed.Options{Users: 14, Orgs: 2, Repos: 14, Seed: 7, Now: testNow}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := store.NewSeedStore(db).SpreadTimes(ctx, now); err != nil {
		t.Fatal(err)
	}
	admin, err := svcs.User.GetByUsername(ctx, seed.AdminUsername)
	if err != nil {
		t.Fatal(err)
	}

	if got, err := svcs.Event.UnproposedPushes(ctx, admin.ID, now.AddDate(0, 0, -14), 10); err != nil || len(got) == 0 {
		t.Errorf("unproposed branches = %d, %v", len(got), err)
	}
	if got, err := svcs.Repo.ListIncomingTransfers(ctx, admin.ID); err != nil || len(got) != 2 {
		t.Errorf("incoming transfers = %d, %v; want 2", len(got), err)
	}
	if got, err := svcs.Team.ListForUser(ctx, admin.ID); err != nil || len(got) == 0 {
		t.Errorf("teams = %d, %v", len(got), err)
	}
	items, err := svcs.Attention.ForUser(ctx, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	old := 0
	for _, it := range items {
		if now.Sub(it.WaitingSince) >= 72*time.Hour {
			old++
		}
	}
	if old == 0 || old == len(items) {
		t.Errorf("%d of %d attention items have waited three days; want some on each side", old, len(items))
	}
}
