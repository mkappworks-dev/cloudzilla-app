package router_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (w *deletionWorld) deletePull(number int) {
	w.t.Helper()
	w.want(w.delete("pulls", number, strconv.Itoa(number), "password1", w.owner), http.StatusSeeOther, "delete")
}

// neverPrivate makes the repository one that had no private branch, where every stored commit opens by its address.
func (w *deletionWorld) neverPrivate() {
	w.t.Helper()
	testutil.Exec(w.t, w.db, `DELETE FROM private_branches WHERE repo_id = $1`, w.repo.ID)
	testutil.Exec(w.t, w.db, `UPDATE repositories SET private_refs_since = NULL WHERE id = $1`, w.repo.ID)
}

func (w *deletionWorld) object(name, content string) string {
	w.t.Helper()
	key := "ci/test/" + testutil.UniqueSuffix(w.t) + "/" + name
	if err := w.objects.Put(context.Background(), key, strings.NewReader(content), int64(len(content))); err != nil {
		w.t.Fatal(err)
	}
	return key
}

func TestDeletePull_LeavesNothingOfIt(t *testing.T) {
	w := newDeletionWorld(t)
	ctx, marker := context.Background(), strings.ReplaceAll(goneMarker+testutil.UniqueSuffix(t), "_", "")
	w.listen()
	w.neverPrivate()
	author := service.GitAuthor{Name: "Tester", Email: "tester@example.com"}
	commit := func(from, branch, file, content string) string {
		t.Helper()
		upd, err := w.svc.Code.CommitFileOnNewBranch(ctx, service.FullView(w.repo), from, branch, file, []byte(content), author, "change")
		if err != nil {
			t.Fatal(err)
		}
		return upd.New.String()
	}
	kept := commit("main", "kept", "kept.go", "package kept\n")
	lost := commit("kept", "lost", "lost.go", "package lost\n")

	rr := w.send(http.MethodPost, w.api("/pulls"), map[string]any{"title": marker, "body": marker, "head_branch": "lost", "base_branch": "main"}, w.stranger)
	w.want(rr, http.StatusCreated, "open")
	number := w.scan(`SELECT number FROM pull_requests WHERE repo_id = $1 AND title = $2`, w.repo.ID, marker)
	pr, at := w.pull(number), fmt.Sprintf("/pulls/%d", number)
	image := w.image()
	w.want(w.post(w.api("%s/comments", at), url.Values{"body": {marker}}, w.invited), http.StatusSeeOther, "comment")
	w.want(w.send(http.MethodPost, w.api("%s/reviews", at), map[string]any{"state": "changes_requested", "body": marker + " " + image.URL()}, w.invited), http.StatusCreated, "review")
	testutil.Exec(t, w.db, `INSERT INTO saved_threads (user_id, repo_id, kind, number) VALUES ($1, $2, 'pull', $3)`, w.strangerID, w.repo.ID, number)

	_, job := testutil.SeedWorkflowToken(t, w.db, testutil.WorkflowJobSeed{RepoID: w.repo.ID, SHA: lost, ForkPullID: pr.ID})
	run := w.scan(`SELECT run_id FROM workflow_jobs WHERE id = $1`, job)
	log, artifact, cache := w.object("log", marker), w.object("artifact", marker), w.object("cache", marker)
	namespaced, others := w.object("namespaced", marker), w.object("others", "")
	testutil.Exec(t, w.db, `INSERT INTO workflow_log_chunks (job_id, repo_id, seq, first_line, line_count, size_bytes, storage_key) VALUES ($1, $2, 0, 0, 1, 1, $3)`, job, w.repo.ID, log)
	testutil.Exec(t, w.db, `INSERT INTO workflow_artifacts (run_id, job_id, repo_id, name, size, sha256, storage_key, expires_at) VALUES ($1, $2, $3, $4, 1, '', $5, NOW() + interval '1 day')`, run, job, w.repo.ID, marker, artifact)
	scope := fmt.Sprintf("refs/pull/%d/head", number)
	for i, c := range [][2]string{{scope, cache}, {model.CacheNamespacePrefix + "someone:" + scope, namespaced}, {"refs/pull/9" + strconv.Itoa(number) + "/head", others}} {
		testutil.Exec(t, w.db, `INSERT INTO ci_caches (repo_id, scope, key, version, size, sha256, storage_key) VALUES ($1, $2, $3, 'v', 1, '', $4)`, w.repo.ID, c[0], strconv.Itoa(i), c[1])
	}
	testutil.Exec(t, w.db, `INSERT INTO commit_statuses (repo_id, sha, context, state, target_url, creator_id, run_id) VALUES ($1, $2, 'CI / test', 'pending', 'http://x/actions/runs/1', $3, $4)`, w.repo.ID, lost, w.strangerID, run)
	testutil.Exec(t, w.db, `INSERT INTO notifications (user_id, actor_id, actor_name, type, repo_id, repo_name, owner_name, subject_id, subject_url, subject_title)
		SELECT $1, $1, '', 'run_failed', $2, '', '', number, '', $3 FROM workflow_runs WHERE id = $4`, w.strangerID, w.repo.ID, marker, run)
	hook := w.scan(`SELECT id FROM webhooks WHERE repo_id = $1`, w.repo.ID)
	testutil.Exec(t, w.db, `INSERT INTO webhook_deliveries (webhook_id, event, payload, subject_repo_id, subject_kind, subject_number) VALUES ($1, 'workflow_run', $2, $3, 'run', $4)`, hook, `{"x":"`+marker+`"}`, w.repo.ID, run)

	alerts := store.NewSecretAlertStore(w.db)
	alert, _, err := alerts.Record(ctx, w.repo.ID, "aws-access-key", "hash", "AKIA…", model.SecretEventFound, model.SecretSighting{CommitSHA: lost, FilePath: marker + ".go", Line: 3, Ref: scope, ActorID: w.strangerID})
	if err != nil {
		t.Fatal(err)
	}
	if err := alerts.AppendLocation(ctx, w.repo.ID, "hash", model.SecretSighting{CommitSHA: lost, FilePath: marker + "-2.go", Line: 4, Ref: scope}); err != nil {
		t.Fatal(err)
	}
	blob := func(content string) []byte {
		h := plumbing.ComputeHash(plumbing.BlobObject, []byte(content))
		return h[:]
	}
	for _, content := range []string{"package lost\n", "package kept\n"} {
		testutil.Exec(t, w.db, `INSERT INTO symbol_files (repo_id, blob, language, version, data) VALUES ($1, $2, 'go', 1, $3)`, w.repo.ID, blob(content), []byte("names"))
	}
	w.deleteBranch("lost")
	if err := w.svc.Code.SetPullHeadRef(ctx, service.FullView(w.repo), number, plumbing.NewHash(lost)); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{number, number + 1000} {
		if err := w.svc.Code.SetQueueRef(ctx, service.FullView(w.repo), n, plumbing.NewHash(lost)); err != nil {
			t.Fatal(err)
		}
	}

	w.eventually("the feed entry, notification and delivery", func() bool { return len(w.columnsWith(marker)) >= 9 })
	page := func(sha string) string { return w.path + "/commit/" + sha }
	w.want(w.get(page(lost), w.stranger), http.StatusOK, "the commit before the deletion")

	w.want(w.delete("pulls", number, strconv.Itoa(number), "password1", w.stranger), http.StatusForbidden, "a writer")
	w.deletePull(number)

	w.want(w.get(w.path+at, nil), http.StatusGone, "the old address")
	if in := w.columnsWith(marker); len(in) > 0 {
		t.Errorf("the marker is still in %v", in)
	}
	for _, key := range []string{log, artifact, cache, namespaced, image.StorageKey} {
		if r, err := w.objects.Get(ctx, key); err == nil {
			_ = r.Close()
			t.Errorf("%s is still stored", key)
		}
	}
	if w.scan(`SELECT COUNT(*) FROM ci_caches WHERE repo_id = $1`, w.repo.ID) != 1 {
		t.Error("the cache of another pull request went too")
	}
	if n := w.scan(`SELECT COUNT(*) FROM workflow_runs WHERE id = $1`, run); n != 0 {
		t.Error("the Run is still there")
	}
	if n := w.scan(`SELECT COUNT(*) FROM commit_statuses WHERE repo_id = $1 AND sha = $2 AND state = 'error' AND target_url = '' AND run_id IS NULL`, w.repo.ID, lost); n != 1 {
		t.Error("the status of the unfinished Run still waits, or links to it")
	}
	if ref := w.svc.Code.RefHash(ctx, service.FullView(w.repo), service.PullHeadRef(number)); ref != "" {
		t.Error("the ref is still there")
	}
	if ref := w.svc.Code.RefHash(ctx, service.FullView(w.repo), service.QueueRef(number)); ref != "" {
		t.Error("the queue ref is still there")
	}

	w.want(w.get(page(lost), w.stranger), http.StatusNotFound, "the commit nothing else holds")
	w.want(w.get(w.path+"/symbols/"+lost+"/search?q=lost", w.stranger), http.StatusNotFound, "a search of the names in it")
	w.want(w.get(page(lost), w.owner), http.StatusOK, "that commit for the owner")
	w.want(w.get(page(kept), w.stranger), http.StatusOK, "the commit on a branch")
	if w.scan(`SELECT COUNT(*) FROM symbol_files WHERE repo_id = $1 AND blob = $2`, w.repo.ID, blob("package lost\n")) != 0 ||
		w.scan(`SELECT COUNT(*) FROM symbol_files WHERE repo_id = $1 AND blob = $2`, w.repo.ID, blob("package kept\n")) != 1 {
		t.Error("the names in the lost file stayed, or those in the kept one went")
	}
	got, err := alerts.GetByID(ctx, alert.ID)
	if err != nil || got.Blocked || got.State != model.SecretAlertOpen {
		t.Errorf("the alert after it: %+v, %v", got, err)
	}
	if n := w.scan(`SELECT COUNT(*) FROM secret_scan_events WHERE alert_id = $1 AND (ref <> '' OR commit_sha <> '')`, alert.ID); n != 0 {
		t.Errorf("%d alert events name the commit", n)
	}
	alertPage := w.get(fmt.Sprintf("%s/security/secrets/%d", w.path, alert.Number), w.owner)
	if w.want(alertPage, http.StatusOK, "the alert"); !strings.Contains(alertPage.Body.String(), "in a deleted pull request") || strings.Contains(alertPage.Body.String(), lost[:7]) {
		t.Error("the alert's page doesn't say where its secret was, or names the commit")
	}

	if _, err := store.NewCICacheStore(w.db).Insert(ctx, &model.CICache{RepoID: w.repo.ID, Scope: scope, Key: "late", Version: "v"}, int64(run), 1<<30); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("a cache saved by the deleted Run: %v", err)
	}
}

func TestDeletePull_MergedKeepsItsCommitsAndWhoApproved(t *testing.T) {
	w := newDeletionWorld(t)
	w.branch("topic", "main", w.strangerID)
	head := w.tip("topic")
	number := w.openPull("topic", "main", w.stranger)
	w.want(w.send(http.MethodPost, w.api("/pulls/%d/reviews", number), map[string]any{"state": "approved"}, w.invited), http.StatusCreated, "approve")
	w.want(w.merge(number, "merge", false, w.stranger), http.StatusOK, "merge")
	dialog := w.get(fmt.Sprintf("/fragments%s/pulls/%d/delete", w.path, number), w.owner)
	if w.want(dialog, http.StatusOK, "the dialog"); !strings.Contains(dialog.Body.String(), "This pull request is merged.") {
		t.Error("the dialog doesn't warn about a merged pull request")
	}
	w.deletePull(number)
	w.want(w.get(w.path+"/commit/"+head, nil), http.StatusOK, "the merged commit")
	if w.tip("topic") != head {
		t.Error("the branch moved")
	}
	if n := w.scan(`SELECT COUNT(*) FROM audit_log WHERE action = 'pull.delete' AND target_name = $1 AND metadata->>'merge_commit' = $2 AND metadata->'approved_by' = jsonb_build_array($3::text)`,
		fmt.Sprintf("%s/%s#%d", w.repo.OwnerName, w.repo.Name, number), w.tip("main"), w.username(w.invitedID)); n != 1 {
		t.Errorf("%d audit entries with the merge commit and who approved", n)
	}
	if next := w.openPull(hiddenBranch, "main", w.invited); next != number+1 {
		t.Errorf("the next pull request is #%d, want #%d", next, number+1)
	}
}

func TestDeletePull_SquashedKeepsTheNamesOfFilesOnItsBase(t *testing.T) {
	w := newDeletionWorld(t)
	w.branch("topic", "main", w.strangerID)
	number := w.openPull("topic", "main", w.stranger)
	w.want(w.merge(number, "squash", false, w.stranger), http.StatusOK, "merge")
	w.deleteBranch("topic")
	blob := plumbing.ComputeHash(plumbing.BlobObject, []byte("topic\n"))
	testutil.Exec(t, w.db, `INSERT INTO symbol_files (repo_id, blob, language, version, data) VALUES ($1, $2, 'go', 1, 'names')`, w.repo.ID, blob[:])
	w.deletePull(number)
	if w.scan(`SELECT COUNT(*) FROM symbol_files WHERE repo_id = $1`, w.repo.ID) != 1 {
		t.Error("the names in a file that main has are gone")
	}
}

func TestDeletePull_LeavesItsStackAsWhenClosed(t *testing.T) {
	for name, tc := range map[string]struct {
		gone    int
		bases   map[int]string
		rebased int
	}{
		"bottom": {0, map[int]string{1: "main", 2: "b"}, 1},
		"middle": {1, map[int]string{0: "main", 2: "a"}, 2},
		"top":    {2, map[int]string{0: "main", 1: "a"}, -1},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDeletionWorld(t)
			branches := []string{"a", "b", "c"}
			var numbers []int
			for i, b := range branches {
				base := "main"
				if i > 0 {
					base = branches[i-1]
				}
				w.branch(b, base, w.strangerID)
				numbers = append(numbers, w.openPull(b, base, w.stranger))
			}
			dialog := w.get(fmt.Sprintf("/fragments%s/pulls/%d/delete", w.path, numbers[tc.gone]), w.owner).Body.String()
			if warns := strings.Contains(dialog, "is stacked on this pull request"); warns != (tc.rebased >= 0) {
				t.Errorf("the dialog warns about a member above: %v", warns)
			}
			w.deletePull(numbers[tc.gone])
			for i, base := range tc.bases {
				if pr := w.pull(numbers[i]); pr.BaseBranch != base || pr.NeedsRestack || pr.StackID == nil {
					t.Errorf("%s: base %s, needs restack %v (%s), stack %v; want base %s", branches[i], pr.BaseBranch, pr.NeedsRestack, pr.RestackReason, pr.StackID, base)
				}
			}
			if tc.rebased >= 0 {
				log, err := w.svc.Code.GetCommits(context.Background(), service.FullView(w.repo), branches[tc.rebased], 1, 20)
				if err != nil {
					t.Fatal(err)
				}
				for _, c := range log.Commits {
					if strings.TrimSpace(c.Message) == branches[tc.gone] {
						t.Errorf("%s still holds the deleted one's commit", branches[tc.rebased])
					}
				}
			}
		})
	}
}

func TestDeletePull_InAReadOnlyRepositoryMovesNoBranch(t *testing.T) {
	w := newDeletionWorld(t)
	w.branch("a", "main", w.strangerID)
	w.branch("b", "a", w.strangerID)
	bottom, top := w.openPull("a", "main", w.stranger), w.openPull("b", "a", w.stranger)
	before := w.tip("b")
	testutil.Exec(t, w.db, `UPDATE repositories SET is_archived = TRUE WHERE id = $1`, w.repo.ID)
	w.deletePull(bottom)
	if pr := w.pull(top); pr.BaseBranch != "main" || !pr.NeedsRestack || pr.RestackReason != fmt.Sprintf("#%d was deleted while the repository was read-only", bottom) || w.tip("b") != before {
		t.Errorf("base %s, needs restack %v (%s), branch moved %v", pr.BaseBranch, pr.NeedsRestack, pr.RestackReason, w.tip("b") != before)
	}
}

func TestDeletePull_PrivateStaysUnknown(t *testing.T) {
	w := newDeletionWorld(t)
	number := w.openPull(hiddenBranch, "main", w.invited)
	w.deletePull(number)
	at := fmt.Sprintf("%s/pulls/%d", w.path, number)
	w.want(w.get(at, w.stranger), http.StatusNotFound, "a writer nobody invited")
	w.want(w.get(at, w.owner), http.StatusGone, "the owner")
	w.want(w.get(w.path+"/commit/"+w.hidden, w.stranger), http.StatusNotFound, "its commit")
	w.want(w.get(w.path+"/commit/"+w.hidden, w.invited), http.StatusOK, "its commit for the people of the branch")
	if n := w.scan(`SELECT COUNT(*) FROM audit_log WHERE action = 'pull.delete' AND target_id IS NULL AND target_name = $1 AND metadata->>'number' = '(private pull request)'`, w.repo.OwnerName+"/"+w.repo.Name); n != 1 {
		t.Errorf("%d masked audit entries", n)
	}
}

func TestDeletePull_FailedCleanupIsDoneByTheSweep(t *testing.T) {
	w := newDeletionWorld(t)
	ctx := context.Background()
	w.branch("topic", "main", w.strangerID)
	sha := w.tip("topic")
	number := w.openPull("topic", "main", w.stranger)
	w.deleteBranch("topic")
	_, job := testutil.SeedWorkflowToken(t, w.db, testutil.WorkflowJobSeed{RepoID: w.repo.ID, SHA: sha, ForkPullID: w.pull(number).ID})
	testutil.Exec(t, w.db, `INSERT INTO workflow_log_chunks (job_id, repo_id, seq, first_line, line_count, size_bytes, storage_key) VALUES ($1, $2, 0, 0, 1, 1, $3)`, job, w.repo.ID, w.object("log", "x"))
	sum := sha256.Sum256([]byte("value"))
	if _, _, err := store.NewSecretAlertStore(w.db).Record(ctx, w.repo.ID, "aws-access-key", hex.EncodeToString(sum[:]), "AKIA…", model.SecretEventFound, model.SecretSighting{CommitSHA: sha, FilePath: "a.go", Line: 1}); err != nil {
		t.Fatal(err)
	}
	named := func() int {
		return w.scan(`SELECT COUNT(*) FROM secret_scan_locations l JOIN secret_scan_alerts a ON a.id = l.alert_id WHERE a.repo_id = $1 AND l.file_path <> ''`, w.repo.ID)
	}
	w.objects.refuses.Store(true)
	w.deletePull(number)
	w.want(w.get(w.path+"/commit/"+sha, w.stranger), http.StatusNotFound, "the commit before the sweep")
	if named() != 1 || w.svc.Deletion.Sweep(ctx) == nil {
		t.Fatal("the cleanup counts as done")
	}
	w.objects.refuses.Store(false)
	if err := w.svc.Deletion.Sweep(ctx); err != nil || named() != 0 {
		t.Errorf("after the sweep: %v, %d locations with a file", err, named())
	}
}

func TestDeletePull_NewBranchNamesStayInTheAuditLog(t *testing.T) {
	w := newDeletionWorld(t)
	w.neverPrivate()
	w.branch("topic", "main", w.strangerID)
	w.deletePull(w.openPull("topic", "main", w.stranger))
	lists := store.NewInviteListStore(w.db)
	strict, err := lists.Strict(context.Background(), w.repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	private, err := lists.HadPrivateBranch(context.Background(), w.repo.ID)
	if err != nil || !strict || private {
		t.Errorf("strict %v, had a private branch %v, %v", strict, private, err)
	}
}
