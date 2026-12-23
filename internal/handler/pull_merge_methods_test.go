package handler_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (r editRepo) pullSettings(t *testing.T, set string) {
	t.Helper()
	testutil.Exec(t, r.db, `UPDATE repositories SET `+set+` WHERE id = $1`, r.id)
}

func (r editRepo) mergeVia(t *testing.T, strategy string) (int, string) {
	t.Helper()
	rr := requestAPIBody(r.api, http.MethodPatch, "/api/repos"+r.path+"/pulls/1", r.owner.token,
		`{"state":"merged","merge_strategy":"`+strategy+`"}`)
	return rr.Code, rr.Body.String()
}

func (r editRepo) pullState(t *testing.T) string {
	t.Helper()
	var state string
	if err := r.db.QueryRow(`SELECT state FROM pull_requests WHERE repo_id = $1 AND number = 1`, r.id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestMergePull_RebaseReplaysTheCommitsSignedByTheInstance(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	oldMain := branchHash(t, r.git, "main")

	if code, body := r.mergeVia(t, "rebase"); code != http.StatusOK {
		t.Fatalf("rebase merge = %d %s", code, body)
	}

	tip, err := r.git.CommitObject(branchHash(t, r.git, "main"))
	if err != nil {
		t.Fatal(err)
	}
	if len(tip.ParentHashes) != 1 || tip.ParentHashes[0] != oldMain {
		t.Errorf("parents = %v, want the old main %s alone", tip.ParentHashes, oldMain)
	}
	if tip.Author.Name != raceAuthor.Name || tip.Committer.Name != "Cloudzilla" || tip.Hash == r.featureTip {
		t.Errorf("author %s, committer %s, hash %s: want the kept author, the instance as committer and a new hash",
			tip.Author.Name, tip.Committer.Name, tip.Hash)
	}
	if got := r.pullState(t); got != "merged" {
		t.Errorf("pull state = %q, want merged", got)
	}
}

func TestMergePull_RebaseConflictIsRefusedAndWritesNothing(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	r.commitMain(t, "f.txt", "conflicting\n")
	before := branchHash(t, r.git, "main")

	code, body := r.mergeVia(t, "rebase")
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "conflicting changes") {
		t.Errorf("rebase over a conflict = %d %s, want 422 naming the conflict", code, body)
	}
	assertRef(t, r.raceRepo, "main", before)
	if got := r.pullState(t); got != "open" {
		t.Errorf("pull state = %q, want open", got)
	}
}

func TestMergePull_RebaseOfAMergeCommitIsRefused(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	if _, err := r.code.ThreeWayMergePullRequest(context.Background(), r.owner.name, r.name, "feature", "main", branchHash(t, r.git, "main"), raceAuthor, ""); err != nil {
		t.Fatal(err)
	}
	before := branchHash(t, r.git, "main")

	code, body := r.mergeVia(t, "rebase")
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "merge commit") {
		t.Errorf("rebase of a merge commit = %d %s, want 422 naming it", code, body)
	}
	assertRef(t, r.raceRepo, "main", before)
}

func TestMergePull_DisallowedMethodIsRefusedByEveryPath(t *testing.T) {
	for _, tc := range []struct{ strategy, column string }{
		{"ff", "allow_fast_forward"}, {"merge", "allow_merge_commit"}, {"squash", "allow_squash_merge"}, {"rebase", "allow_rebase_merge"},
	} {
		t.Run(tc.strategy, func(t *testing.T) {
			r := seedEditRepo(t)
			seedOpenPull(t, r.db, r.seededRepo)
			r.pullSettings(t, tc.column+" = FALSE")
			before := branchHash(t, r.git, "main")

			code, body := r.mergeVia(t, tc.strategy)
			if code != http.StatusUnprocessableEntity || !strings.Contains(body, "does not allow") {
				t.Errorf("merge = %d %s, want 422 naming the setting", code, body)
			}
			rr := requestAPIBody(r.api, http.MethodPatch, "/api/repos"+r.path+"/pulls/1", r.owner.token,
				`{"auto_merge":"enable","auto_merge_strategy":"`+tc.strategy+`"}`)
			if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "does not allow") {
				t.Errorf("enable auto-merge = %d %s, want 422 naming the setting", rr.Code, rr.Body.String())
			}
			assertRef(t, r.raceRepo, "main", before)
		})
	}
}

func TestMergePull_AutoMergeTakesRebase(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	rr := requestAPIBody(r.api, http.MethodPatch, "/api/repos"+r.path+"/pulls/1", r.owner.token,
		`{"auto_merge":"enable","auto_merge_strategy":"rebase"}`)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"auto_merge_strategy":"rebase"`) {
		t.Errorf("enable auto-merge with rebase = %d %.200s, want 200 with the strategy", rr.Code, rr.Body.String())
	}
}

func TestPullSettings_SaveAndRefuseDisablingEveryMethod(t *testing.T) {
	r := seedEditRepo(t)
	path := r.path + "/settings/pulls"

	rr := send(t, r.api, http.MethodPost, r.owner.token, path, url.Values{}, true)
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "at least one merge method") {
		t.Errorf("all methods off = %d %.200s, want 422", rr.Code, rr.Body.String())
	}
	var rebase bool
	if err := r.db.QueryRow(`SELECT allow_rebase_merge FROM repositories WHERE id = $1`, r.id).Scan(&rebase); err != nil || !rebase {
		t.Errorf("refused save changed the settings: allow_rebase_merge = %v, %v", rebase, err)
	}

	rr = send(t, r.api, http.MethodPost, r.owner.token, path,
		url.Values{"allow_rebase_merge": {"on"}, "delete_branch_on_merge": {"on"}}, true)
	if rr.Code >= 300 {
		t.Fatalf("save = %d %.200s", rr.Code, rr.Body.String())
	}
	var ff, merge, squash, del bool
	if err := r.db.QueryRow(`SELECT allow_fast_forward, allow_merge_commit, allow_squash_merge, delete_branch_on_merge FROM repositories WHERE id = $1`, r.id).
		Scan(&ff, &merge, &squash, &del); err != nil {
		t.Fatal(err)
	}
	if ff || merge || squash || !del {
		t.Errorf("saved ff=%v merge=%v squash=%v delete=%v, want only rebase and auto-delete on", ff, merge, squash, del)
	}

	rr = send(t, r.api, http.MethodPost, seedSignedInUser(t, r.db).token, path, url.Values{"allow_rebase_merge": {"on"}}, true)
	if rr.Code != http.StatusForbidden && rr.Code != http.StatusNotFound {
		t.Errorf("save by a stranger = %d, want 403 or 404", rr.Code)
	}

	page := send(t, r.api, http.MethodGet, r.owner.token, r.path+"/settings", nil, false)
	assertContains(t, page.Body.String(), "Delete head branch after merge")
	assertContains(t, page.Body.String(), "Rebase and merge")
}

func TestMergeBox_OffersOnlyAllowedMethods(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	r.pullSettings(t, "allow_squash_merge = FALSE, allow_merge_commit = FALSE")

	body := send(t, r.api, http.MethodGet, r.owner.token, r.path+"/pulls/1", nil, false).Body.String()
	assertContains(t, body, "Rebase and merge")
	for _, gone := range []string{"Squash and merge", "Create merge commit"} {
		if strings.Contains(body, gone) {
			t.Errorf("the merge box offers %q although the repository disallows it", gone)
		}
	}
}

func (r editRepo) seedMergedPull(t *testing.T) {
	t.Helper()
	testutil.Exec(t, r.db, `UPDATE pull_requests SET state = 'merged', merged_at = NOW(), merged_head_sha = $2 WHERE repo_id = $1`,
		r.id, r.featureTip.String())
}

func (r editRepo) headBranch(t *testing.T, method, token string) *headResult {
	t.Helper()
	rr := send(t, r.api, method, token, "/api/repos"+r.path+"/pulls/1/head-branch", nil, false)
	return &headResult{rr.Code, rr.Body.String()}
}

type headResult struct {
	code int
	body string
}

func (r editRepo) conversationPage(t *testing.T) string {
	t.Helper()
	return send(t, r.api, http.MethodGet, r.owner.token, r.path+"/pulls/1/conversation", nil, false).Body.String()
}

func (r editRepo) pullPage(t *testing.T, token string) string {
	t.Helper()
	return send(t, r.api, http.MethodGet, token, r.path+"/pulls/1", nil, false).Body.String()
}

func TestMergedPull_DeleteAndRestoreTheHeadBranch(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	r.seedMergedPull(t)
	stranger := seedSignedInUser(t, r.db).token

	assertContains(t, r.pullPage(t, r.owner.token), "Delete branch")
	if strings.Contains(r.pullPage(t, stranger), "Delete branch") {
		t.Error("a reader is offered Delete branch")
	}
	if res := r.headBranch(t, http.MethodDelete, stranger); res.code != http.StatusForbidden && res.code != http.StatusNotFound {
		t.Errorf("delete by a reader = %d, want 403 or 404", res.code)
	}
	assertRef(t, r.raceRepo, "feature", r.featureTip)

	if res := r.headBranch(t, http.MethodDelete, r.owner.token); res.code != http.StatusOK {
		t.Fatalf("delete = %d %s", res.code, res.body)
	}
	if h := r.code.RefHash(context.Background(), r.owner.name, r.name, plumbing.NewBranchReferenceName("feature")); h != "" {
		t.Errorf("feature still points at %s", h)
	}
	page := r.pullPage(t, r.owner.token)
	assertContains(t, page, "Restore branch")
	assertContains(t, r.conversationPage(t), "deleted the")

	if res := r.headBranch(t, http.MethodPost, r.owner.token); res.code != http.StatusCreated {
		t.Fatalf("restore = %d %s", res.code, res.body)
	}
	assertRef(t, r.raceRepo, "feature", r.featureTip)
}

func TestMergedPull_HeadBranchStaysWhenProtected(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	r.seedMergedPull(t)
	testutil.Exec(t, r.db, `INSERT INTO branch_protections (repo_id, pattern, block_force_push) VALUES ($1, 'feature', TRUE)`, r.id)

	if strings.Contains(r.pullPage(t, r.owner.token), "Delete branch") {
		t.Error("Delete branch is offered for a protected branch")
	}
	if res := r.headBranch(t, http.MethodDelete, r.owner.token); res.code != http.StatusUnprocessableEntity {
		t.Errorf("delete = %d %s, want 422", res.code, res.body)
	}
	assertRef(t, r.raceRepo, "feature", r.featureTip)
}

func TestMergedPull_HeadBranchStaysWhileAnotherOpenPullUsesIt(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	r.seedMergedPull(t)
	testutil.Exec(t, r.db, `INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
		VALUES ($1, 2, $2, 'second', 'open', 'feature', 'other')`, r.id, r.owner.id)

	if res := r.headBranch(t, http.MethodDelete, r.owner.token); res.code != http.StatusUnprocessableEntity {
		t.Errorf("delete = %d %s, want 422", res.code, res.body)
	}
	assertRef(t, r.raceRepo, "feature", r.featureTip)
}

func TestMergePull_AutoDeletesTheHeadBranchWhenEnabled(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	r.pullSettings(t, "delete_branch_on_merge = TRUE")

	if code, body := r.mergeVia(t, "squash"); code != http.StatusOK {
		t.Fatalf("merge = %d %s", code, body)
	}
	if h := r.code.RefHash(context.Background(), r.owner.name, r.name, plumbing.NewBranchReferenceName("feature")); h != "" {
		t.Errorf("feature still points at %s after the merge", h)
	}
}

func TestMergePull_AutoDeleteSkipsABranchAnotherOpenPullUses(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)
	testutil.Exec(t, r.db, `INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
		VALUES ($1, 2, $2, 'second', 'open', 'feature', 'other')`, r.id, r.owner.id)
	r.pullSettings(t, "delete_branch_on_merge = TRUE")

	if code, body := r.mergeVia(t, "squash"); code != http.StatusOK {
		t.Fatalf("merge = %d %s", code, body)
	}
	assertRef(t, r.raceRepo, "feature", r.featureTip)
}

func TestMergePull_AutoDeleteLeavesAnUnsetSettingAlone(t *testing.T) {
	r := seedEditRepo(t)
	seedOpenPull(t, r.db, r.seededRepo)

	if code, body := r.mergeVia(t, "squash"); code != http.StatusOK {
		t.Fatalf("merge = %d %s", code, body)
	}
	assertRef(t, r.raceRepo, "feature", r.featureTip)
}

func TestUpdateRepoPulls_DisarmsAutoMergeWhoseMethodIsNoLongerAllowed(t *testing.T) {
	r := seedEditRepo(t)
	rebasePull := seedOpenPull(t, r.db, r.seededRepo)
	var squashPull int64
	if err := r.db.QueryRow(
		`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch, auto_merge_enabled, auto_merge_strategy, auto_merge_by)
		 VALUES ($1, 2, $2, 'other', 'open', 'feature', 'main', TRUE, 'squash', $2) RETURNING id`, r.id, r.owner.id,
	).Scan(&squashPull); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, r.db, `UPDATE repositories SET allow_rebase_merge = TRUE WHERE id = $1`, r.id)
	testutil.Exec(t, r.db, `UPDATE pull_requests SET auto_merge_enabled = TRUE, auto_merge_strategy = 'rebase', auto_merge_by = $2 WHERE id = $1`, rebasePull, r.owner.id)
	armed := func(id int64) (on bool, by sql.NullInt64) {
		if err := r.db.QueryRow(`SELECT auto_merge_enabled, auto_merge_by FROM pull_requests WHERE id = $1`, id).Scan(&on, &by); err != nil {
			t.Fatal(err)
		}
		return on, by
	}

	rr := send(t, r.api, http.MethodPost, r.owner.token, r.path+"/settings/pulls",
		url.Values{"allow_fast_forward": {"on"}, "allow_squash_merge": {"on"}}, false)
	if rr.Code >= 400 {
		t.Fatalf("save settings = %d %s", rr.Code, rr.Body.String())
	}
	if on, by := armed(rebasePull); on || by.Valid {
		t.Errorf("rebase auto-merge still armed (by %v) after rebase was disallowed", by)
	}
	if on, _ := armed(squashPull); !on {
		t.Error("an auto-merge whose method is still allowed was disarmed")
	}
	if got := r.autoMergeEvents(t, rebasePull); len(got) != 1 || got[0].Detail != model.AutoMergeOffMethodDisallowed || got[0].ActorID != r.owner.id {
		t.Errorf("disarmed pull's events = %+v, want one %s by the settings editor", got, model.AutoMergeOffMethodDisallowed)
	}
	if got := r.autoMergeEvents(t, squashPull); len(got) != 0 {
		t.Errorf("a pull that stayed armed got events: %+v", got)
	}
	assertContains(t, r.conversationPage(t), "its merge method is no longer allowed")
}

func TestUpdateRepoPulls_TellsWhoArmedAutoMergeThatItWasTurnedOff(t *testing.T) {
	r := seedEditRepo(t)
	pull := seedOpenPull(t, r.db, r.seededRepo)
	armer := seedSignedInUser(t, r.db)
	testutil.Exec(t, r.db, `INSERT INTO permissions (user_id, repo_id, role) VALUES ($1, $2, 'writer')`, armer.id, r.id)
	testutil.Exec(t, r.db, `UPDATE repositories SET allow_rebase_merge = TRUE WHERE id = $1`, r.id)
	testutil.Exec(t, r.db, `UPDATE pull_requests SET auto_merge_enabled = TRUE, auto_merge_strategy = 'rebase', auto_merge_by = $2 WHERE id = $1`, pull, armer.id)

	rr := send(t, r.api, http.MethodPost, r.owner.token, r.path+"/settings/pulls",
		url.Values{"allow_fast_forward": {"on"}, "allow_squash_merge": {"on"}}, false)
	if rr.Code >= 400 {
		t.Fatalf("save settings = %d %s", rr.Code, rr.Body.String())
	}
	var typ, subjectURL string
	var actor int64
	if err := r.db.QueryRow(`SELECT type, subject_url, actor_id FROM notifications WHERE user_id = $1`, armer.id).Scan(&typ, &subjectURL, &actor); err != nil {
		t.Fatalf("no notification for the user who armed auto-merge: %v", err)
	}
	if typ != string(model.NotifAutoMergeDisabled) || actor != r.owner.id || !strings.HasSuffix(subjectURL, "/pulls/1") {
		t.Errorf("notification = %s %s by %d", typ, subjectURL, actor)
	}
	var n int
	if err := r.db.QueryRow(`SELECT count(*) FROM notifications WHERE user_id = $1`, r.owner.id).Scan(&n); err != nil || n != 0 {
		t.Errorf("the settings editor got %d notifications (err %v)", n, err)
	}
}

func (r editRepo) autoMergeEvents(t *testing.T, pullID int64) []model.PullEvent {
	t.Helper()
	rows, err := r.db.Query(`SELECT actor_id, actor_name, detail FROM pull_events WHERE pull_id = $1 AND event_type = $2 ORDER BY id`, pullID, model.PullEventAutoMergeDisabled)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []model.PullEvent
	for rows.Next() {
		var e model.PullEvent
		if err := rows.Scan(&e.ActorID, &e.ActorName, &e.Detail); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestUpdatePull_DisablingAutoMergeRecordsATimelineEvent(t *testing.T) {
	r := seedEditRepo(t)
	pullID := seedOpenPull(t, r.db, r.seededRepo)
	testutil.Exec(t, r.db, `UPDATE pull_requests SET auto_merge_enabled = TRUE, auto_merge_strategy = 'squash', auto_merge_by = $2 WHERE id = $1`, pullID, r.owner.id)
	patch := func(body string) {
		t.Helper()
		if rr := requestAPIBody(r.api, http.MethodPatch, "/api/repos"+r.path+"/pulls/1", r.owner.token, body); rr.Code >= 400 {
			t.Fatalf("PATCH %s = %d %s", body, rr.Code, rr.Body.String())
		}
	}

	patch(`{"auto_merge":"disable"}`)
	got := r.autoMergeEvents(t, pullID)
	if len(got) != 1 || got[0].Detail != model.AutoMergeOffUser || got[0].ActorID != r.owner.id || got[0].ActorName == "" {
		t.Fatalf("events = %+v, want one %s by the owner", got, model.AutoMergeOffUser)
	}

	patch(`{"auto_merge":"disable"}`)
	if got := r.autoMergeEvents(t, pullID); len(got) != 1 {
		t.Errorf("disabling an unarmed auto-merge added an event: %+v", got)
	}

	assertContains(t, r.conversationPage(t), "turned off auto-merge")
}
