package service_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type grantedEnv struct {
	*forkCIEnv
	maintainer ciUser
}

func newGrantedEnv(t *testing.T) *grantedEnv {
	t.Helper()
	e := &grantedEnv{forkCIEnv: newForkBanEnv(t)}
	e.maintainer = e.role(e.repo, model.RoleWriter)
	e.must(e.svcs.HeadGrant.Allow(testCtx, e.repo, e.stored(), granter(e.forker)))
	return e
}

func granter(u ciUser) service.HeadGranter {
	return service.HeadGranter{UserID: u.id, Username: u.name, MayWrite: true}
}

func (e *grantedEnv) holds(ctx context.Context) bool {
	e.t.Helper()
	fork, err := e.svcs.Repo.GetByID(testCtx, e.fork.ID)
	if err != nil {
		return false
	}
	ok, err := e.svcs.HeadGrant.Holds(ctx, fork, "fix-x", e.maintainer.id)
	e.must(err)
	if any := e.svcs.HeadGrant.Any(ctx, fork, e.maintainer.id); any != ok {
		e.t.Errorf("Any = %v, Holds = %v", any, ok)
	}
	return ok
}

func (e *grantedEnv) setRole(repo *model.Repository, u ciUser, role model.Role) {
	e.t.Helper()
	e.exec(`INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, $3)
	        ON CONFLICT (repo_id, user_id) DO UPDATE SET role = EXCLUDED.role`, repo.ID, u.id, string(role))
}

func TestHeadGrant_HoldsForAWriterOfTheBase(t *testing.T) {
	e := newGrantedEnv(t)
	if !e.holds(testCtx) {
		t.Fatal("a writer of the base has no grant")
	}
	if e.svcs.Repo.CanWrite(testCtx, e.fork, e.maintainer.id) {
		t.Error("the grant made CanWrite answer yes")
	}
	for _, branch := range []string{"main", "fix", "FIX-X", "", "fix-x/sub"} {
		if ok, err := e.svcs.HeadGrant.Holds(testCtx, e.fork, branch, e.maintainer.id); err != nil || ok {
			t.Errorf("branch %q: holds = %v, %v", branch, ok, err)
		}
	}
}

func TestHeadGrant_EndsWhenAConditionFails(t *testing.T) {
	for name, end := range map[string]func(e *grantedEnv){
		"switch off":         func(e *grantedEnv) { e.must(e.svcs.HeadGrant.Stop(testCtx, e.repo, e.stored(), granter(e.forker))) },
		"closed":             func(e *grantedEnv) { e.setState(model.PRStateClosed) },
		"merged":             func(e *grantedEnv) { e.setState(model.PRStateMerged) },
		"reader of the base": func(e *grantedEnv) { e.setRole(e.repo, e.maintainer, model.RoleReader) },
		"no role on the base": func(e *grantedEnv) {
			e.exec(`DELETE FROM permissions WHERE repo_id = $1 AND user_id = $2`, e.repo.ID, e.maintainer.id)
		},
		"granter no longer owns the fork": func(e *grantedEnv) {
			e.exec(`UPDATE repositories SET owner_id = $2 WHERE id = $1`, e.fork.ID, e.user().id)
		},
		"granter suspended": func(e *grantedEnv) { e.exec(`UPDATE users SET suspended_at = NOW() WHERE id = $1`, e.forker.id) },
		"maintainer banned from the base": func(e *grantedEnv) {
			e.exec(`INSERT INTO repo_bans (repo_id, user_id) VALUES ($1, $2)`, e.repo.ID, e.maintainer.id)
		},
		"maintainer banned from the fork": func(e *grantedEnv) {
			e.exec(`INSERT INTO repo_bans (repo_id, user_id) VALUES ($1, $2)`, e.fork.ID, e.maintainer.id)
		},
		"author banned from the base": func(e *grantedEnv) { e.mustBan(e.forker) },
		"base archived":               func(e *grantedEnv) { e.exec(`UPDATE repositories SET is_archived = TRUE WHERE id = $1`, e.repo.ID) },
		"fork archived":               func(e *grantedEnv) { e.exec(`UPDATE repositories SET is_archived = TRUE WHERE id = $1`, e.fork.ID) },
		"base deleted":                func(e *grantedEnv) { e.exec(`UPDATE repositories SET deleted_at = NOW() WHERE id = $1`, e.repo.ID) },
		"fork deleted":                func(e *grantedEnv) { e.exec(`UPDATE repositories SET deleted_at = NOW() WHERE id = $1`, e.fork.ID) },
		"fork a mirror": func(e *grantedEnv) {
			e.exec(`INSERT INTO repo_mirrors (repo_id, remote_url, interval_seconds, next_sync_at) VALUES ($1, 'https://x.test/y.git', 3600, NOW())`, e.fork.ID)
		},
		"fork's default branch": func(e *grantedEnv) {
			e.exec(`UPDATE repositories SET default_branch = 'fix-x' WHERE id = $1`, e.fork.ID)
		},
		"branch gone": func(e *grantedEnv) {
			e.must(e.git(e.fork).Storer.RemoveReference(plumbing.NewBranchReferenceName("fix-x")))
		},
		"branch private": func(e *grantedEnv) { e.hide(e.fork, "fix-x", e.forker) },
		"pull request hidden from the maintainer": func(e *grantedEnv) {
			e.hide(e.repo, "secret", e.owner)
			e.exec(`UPDATE pull_requests SET base_branch = 'secret', base_list_id = (SELECT list_id FROM private_branches WHERE repo_id = $2) WHERE id = $1`, e.pull.ID, e.repo.ID)
		},
		"auto-merge inside the fork": func(e *grantedEnv) {
			pr, err := e.svcs.Pull.Create(testCtx, e.fork.OwnerName, e.fork.Name, e.forker.id, "Inside", "", "fix-x", "main", false, nil)
			e.must(err)
			e.exec(`UPDATE pull_requests SET auto_merge_enabled = TRUE WHERE id = $1`, pr.ID)
		},
		"a merge queue inside the fork": func(e *grantedEnv) {
			pr, err := e.svcs.Pull.Create(testCtx, e.fork.OwnerName, e.fork.Name, e.forker.id, "Inside", "", "fix-x", "main", false, nil)
			e.must(err)
			e.must(store.NewMergeQueueStore(e.db).Add(testCtx, e.fork.ID, "main", &model.MergeQueueEntry{
				AddedBy: &e.forker.id, Strategy: "squash", Pulls: []model.MergeQueuePull{{PullID: pr.ID, HeadSHA: pr.HeadSHA}},
			}))
		},
		// Auto-merge on a member above merges this one too.
		"a Stack inside the fork": func(e *grantedEnv) {
			pr, err := e.svcs.Pull.Create(testCtx, e.fork.OwnerName, e.fork.Name, e.forker.id, "Inside", "", "fix-x", "main", false, nil)
			e.must(err)
			e.exec(`WITH s AS (INSERT INTO pull_stacks (repo_id) VALUES ($2) RETURNING id)
			        UPDATE pull_requests SET stack_id = (SELECT id FROM s), stack_position = 1 WHERE id = $1`, pr.ID, e.fork.ID)
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newGrantedEnv(t)
			if !e.holds(testCtx) {
				t.Fatal("no grant to begin with")
			}
			end(e)
			if e.holds(testCtx) {
				t.Error("the grant still holds")
			}
		})
	}
}

func (e *grantedEnv) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	e.must(e.db.QueryRowContext(testCtx, query, args...).Scan(&n))
	return n
}

func (e *grantedEnv) forkRuns() int {
	e.t.Helper()
	e.must(concurrency.Wait(testCtx))
	return e.count(`SELECT COUNT(*) FROM workflow_runs WHERE repo_id = $1`, e.fork.ID)
}

func (e *grantedEnv) setState(state model.PRState) {
	e.t.Helper()
	e.must(store.NewPullStore(e.db).UpdateState(testCtx, e.pull.ID, state))
}

func (e *grantedEnv) hide(repo *model.Repository, branch string, by ciUser) {
	e.t.Helper()
	e.exec(`WITH l AS (INSERT INTO invite_lists (repo_id, created_by) VALUES ($1, $2) RETURNING id)
	        INSERT INTO private_branches (repo_id, name, list_id) SELECT $1, $3, id FROM l`, repo.ID, by.id, branch)
	e.exec(`UPDATE repositories SET private_refs_since = NOW() WHERE id = $1`, repo.ID)
}

func TestHeadGrant_ReopeningDoesNotBringItBack(t *testing.T) {
	e := newGrantedEnv(t)
	for _, state := range []model.PRState{model.PRStateClosed, model.PRStateOpen} {
		_, err := e.svcs.Pull.SetState(testCtx, e.repo.OwnerName, e.repo.Name, e.pull.Number, state, e.maintainer.id)
		e.must(err)
	}
	if pr := e.stored(); pr.State != model.PRStateOpen || pr.MaintainerEditsBy != nil || e.holds(testCtx) {
		t.Errorf("state %s, switch %v", pr.State, pr.MaintainerEditsBy)
	}
}

func TestHeadGrant_ATransferEndsIt(t *testing.T) {
	for _, which := range []string{"base", "fork"} {
		t.Run(which, func(t *testing.T) {
			e := newGrantedEnv(t)
			repo, owner := e.repo, e.owner
			if which == "fork" {
				repo, owner = e.fork, e.forker
			}
			next := e.user()
			offer, err := e.svcs.Repo.TransferRepo(testCtx, repo, owner.id, next.name)
			e.must(err)
			if !e.holds(testCtx) {
				t.Fatal("the offer alone ended it")
			}
			_, err = e.svcs.Repo.AcceptTransfer(testCtx, offer.ID, next.id, offer.FullName())
			e.must(err)
			if pr := e.stored(); pr.MaintainerEditsBy != nil {
				t.Error("the switch is still on")
			}
			if n := e.count(`SELECT COUNT(*) FROM pull_events WHERE pull_id = $1 AND event_type = 'maintainer_edits_off' AND detail = 'transfer'`, e.pull.ID); n != 1 {
				t.Errorf("timeline events = %d", n)
			}
		})
	}
}

func TestHeadGrant_AdminModeAndWorkflowTokensGetNone(t *testing.T) {
	e := newGrantedEnv(t)
	admin := e.user()
	e.exec(`UPDATE users SET is_superadmin = TRUE WHERE id = $1`, admin.id)
	ctx, _ := adminmode.With(testCtx, admin.id, time.Now().Add(time.Hour))
	if ok, err := e.svcs.HeadGrant.Holds(ctx, e.fork, "fix-x", admin.id); err != nil || ok {
		t.Errorf("admin mode: %v, %v", ok, err)
	}
	bot := jobgrant.With(testCtx, jobgrant.Grant{RepoID: e.repo.ID, BotID: e.maintainer.id, RepoReadable: true, Permissions: jobgrant.All(jobgrant.Write)}, jobgrant.AccessWrite)
	if e.holds(bot) {
		t.Error("a Workflow token has the grant")
	}
}

func TestHeadGrant_WhoMayTurnTheSwitch(t *testing.T) {
	e := newGrantedEnv(t)
	writer, manager := e.role(e.fork, model.RoleWriter), e.role(e.fork, model.RoleAdmin)
	admin := e.user()
	adminCtx, _ := adminmode.With(testCtx, admin.id, time.Now().Add(time.Hour))
	noWrite, elsewhere, here := granter(e.forker), granter(e.forker), granter(e.forker)
	noWrite.MayWrite = false
	elsewhere.Targets = []string{e.repo.OwnerName + "/" + e.repo.Name}
	here.Targets = []string{e.fork.OwnerName + "/" + e.fork.Name}
	for name, tc := range map[string]struct {
		ctx       context.Context
		by        service.HeadGranter
		on, stops bool
	}{
		"fork owner":                      {testCtx, granter(e.forker), true, true},
		"fork admin":                      {testCtx, granter(manager), true, true},
		"fork writer":                     {testCtx, granter(writer), false, false},
		"base writer":                     {testCtx, granter(e.maintainer), false, false},
		"base owner":                      {testCtx, granter(e.owner), false, false},
		"admin mode":                      {adminCtx, granter(admin), false, true},
		"token that can't write":          {testCtx, noWrite, false, true},
		"token without the fork":          {testCtx, elsewhere, false, true},
		"token with the fork as a target": {testCtx, here, true, true},
	} {
		e.exec(`UPDATE pull_requests SET maintainer_edits_by = NULL WHERE id = $1`, e.pull.ID)
		if err := e.svcs.HeadGrant.Allow(tc.ctx, e.repo, e.stored(), tc.by); (err == nil) != tc.on || err != nil && !errors.Is(err, service.ErrMaintainerEditsForbidden) {
			t.Errorf("%s turns it on: %v", name, err)
		}
		e.exec(`UPDATE pull_requests SET maintainer_edits_by = $2 WHERE id = $1`, e.pull.ID, e.forker.id)
		if err := e.svcs.HeadGrant.Stop(tc.ctx, e.repo, e.stored(), tc.by); (err == nil) != tc.stops || (e.stored().MaintainerEditsBy == nil) != tc.stops {
			t.Errorf("%s turns it off: %v", name, err)
		}
	}
}

func TestHeadGrant_TheSwitchNeedsAForksOtherBranch(t *testing.T) {
	e := newForkBanEnv(t)
	e.exec(`UPDATE repositories SET default_branch = 'fix-x' WHERE id = $1`, e.fork.ID)
	if err := e.svcs.HeadGrant.Allow(testCtx, e.repo, e.stored(), granter(e.forker)); !errors.Is(err, service.ErrMaintainerEditsDefault) {
		t.Errorf("default branch: %v", err)
	}
	e.exec(`UPDATE repositories SET default_branch = 'main' WHERE id = $1`, e.fork.ID)
	e.must(store.NewPullStore(e.db).UpdateState(testCtx, e.pull.ID, model.PRStateClosed))
	if err := e.svcs.HeadGrant.Allow(testCtx, e.repo, e.stored(), granter(e.forker)); !errors.Is(err, service.ErrMaintainerEditsNotFork) {
		t.Errorf("closed: %v", err)
	}
	own := *e.pull
	own.CrossRepo = false
	if err := e.svcs.HeadGrant.Allow(testCtx, e.repo, &own, granter(e.owner)); !errors.Is(err, service.ErrMaintainerEditsNotFork) {
		t.Errorf("same repository: %v", err)
	}
}

func TestHeadGrant_WhenTheGranterLeaves(t *testing.T) {
	e := newGrantedEnv(t)
	manager, author := e.role(e.fork, model.RoleAdmin), e.forker
	e.exec(`UPDATE pull_requests SET maintainer_edits_by = $2 WHERE id = $1`, e.pull.ID, manager.id)
	e.setRole(e.fork, manager, model.RoleReader)
	if st := e.svcs.HeadGrant.State(testCtx, e.stored(), &e.maintainer.id); st == nil || st.On {
		t.Errorf("a maintainer sees %+v", st)
	}
	e.must(e.svcs.HeadGrant.Allow(testCtx, e.repo, e.stored(), granter(author)))
	e.exec(`UPDATE users SET suspended_at = NOW() WHERE id = $1`, author.id)
	e.setRole(e.fork, manager, model.RoleAdmin)
	e.must(e.svcs.HeadGrant.Allow(testCtx, e.repo, e.stored(), granter(manager)))
	if got := e.stored().MaintainerEditsBy; got == nil || *got != manager.id || !e.holds(testCtx) {
		t.Errorf("after the first one was suspended, the switch is by %v", got)
	}

	// The author of a pull request doesn't always manage the fork, and must be able to end what could come back.
	writer := e.role(e.fork, model.RoleWriter)
	e.exec(`UPDATE pull_requests SET author_id = $2 WHERE id = $1`, e.pull.ID, writer.id)
	e.setRole(e.fork, manager, model.RoleReader)
	if st := e.svcs.HeadGrant.State(testCtx, e.stored(), &writer.id); st == nil || !st.On || !st.MayChange {
		t.Errorf("the author sees %+v", st)
	}
	e.must(e.svcs.HeadGrant.Stop(testCtx, e.repo, e.stored(), granter(writer)))
	e.setRole(e.fork, manager, model.RoleAdmin)
	if e.stored().MaintainerEditsBy != nil {
		t.Error("the switch came back")
	}
}

func TestHeadGrant_IsRecorded(t *testing.T) {
	e := newGrantedEnv(t)
	e.must(e.svcs.HeadGrant.Allow(testCtx, e.repo, e.stored(), granter(e.forker)))
	e.must(e.svcs.HeadGrant.Stop(testCtx, e.repo, e.stored(), granter(e.forker)))
	for query, what := range map[string]string{
		`SELECT COUNT(*) FROM pull_events WHERE event_type = $1 AND pull_id = ` + fmt.Sprint(e.pull.ID):                      "maintainer_edits_",
		`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND target_type = 'repo' AND target_id = ` + fmt.Sprint(e.fork.ID): "pull.maintainer_edits.",
	} {
		suffixes := []string{"on", "off"}
		if what != "maintainer_edits_" {
			suffixes = []string{"enable", "disable"}
		}
		for _, suffix := range suffixes {
			if n := e.count(query, what+suffix); n != 1 {
				t.Errorf("%s: %d entries", what+suffix, n)
			}
		}
	}
}

func (e *grantedEnv) check(old, new plumbing.Hash, branch string) (*service.HeadGrant, error) {
	return e.svcs.HeadGrant.Check(testCtx, e.fork, e.git(e.fork), e.maintainer.id,
		&packp.Command{Name: plumbing.NewBranchReferenceName(branch), Old: old, New: new})
}

func TestHeadGrant_CIFilesOnlyAsOnTheBase(t *testing.T) {
	const fromBase = "on: push\njobs: {}\n"
	for name, tc := range map[string]struct {
		files map[string]string
		ok    bool
	}{
		"other files":               {map[string]string{"a.txt": "b"}, true},
		"a workflow":                {map[string]string{".cloudzilla/workflows/evil.yml": "on: push"}, false},
		"an action":                 {map[string]string{".cloudzilla/actions/x/run.sh": "x"}, false},
		"an action file":            {map[string]string{"tools/action.yml": "x"}, false},
		"the workflow of the base":  {map[string]string{ciPath: fromBase}, true},
		"that and one of their own": {map[string]string{ciPath: fromBase, ".cloudzilla/workflows/evil.yml": "on: push"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newGrantedEnv(t)
			e.commit(e.repo, "main", map[string]string{ciPath: fromBase})
			tip := e.commit(e.fork, "fix-x", tc.files)
			_, err := e.check(e.forkSHA, tip, "fix-x")
			if (err == nil) != tc.ok || err != nil && !errors.Is(err, service.ErrHeadGrantCIFiles) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestHeadGrant_ACommitBelowTheTipOfAPushGetsNoSecretsInTheFork(t *testing.T) {
	e := newGrantedEnv(t)
	below := e.commit(e.fork, "fix-x", map[string]string{"n.txt": "n"})
	tip := e.commit(e.fork, "fix-x", map[string]string{"m.txt": "m"})
	_, err := e.check(e.forkSHA, tip, "fix-x")
	e.must(err)
	if theirs, err := store.NewPullStore(e.db).IsMaintainerCommit(testCtx, e.fork.ID, below.String()); err != nil || theirs {
		t.Fatalf("recorded = %v, %v; then this test proves nothing", theirs, err)
	}
	before := e.forkRuns()
	pr := e.oldPull(e.fork, e.forker, below.String(), below)
	e.svcs.WorkflowRun.OnPullRequest(testCtx, e.fork, nil, pr, "opened", e.maintainer.id)
	if n := e.count(`SELECT COUNT(*) FROM workflow_runs WHERE repo_id = $1 AND status = 'waiting' AND no_secrets`, e.fork.ID); e.forkRuns() != before+1 || n != 1 {
		t.Errorf("waiting Runs without secrets = %d, want 1", n)
	}
}

func TestHeadGrant_ChecksOnlyAnUpdate(t *testing.T) {
	e := newGrantedEnv(t)
	tip := e.commit(e.fork, "fix-x", map[string]string{"n.txt": "n"})
	if g, err := e.check(e.forkSHA, tip, "fix-x"); err != nil || g.Pull.ID != e.pull.ID {
		t.Fatalf("update: %v", err)
	}
	for name, cmd := range map[string]*packp.Command{
		"delete":       {Name: "refs/heads/fix-x", Old: tip},
		"create":       {Name: "refs/heads/other", New: tip},
		"tag":          {Name: "refs/tags/fix-x", Old: e.forkSHA, New: tip},
		"main":         {Name: "refs/heads/main", Old: e.forkSHA, New: tip},
		"pull ref":     {Name: "refs/pull/1/head", Old: e.forkSHA, New: tip},
		"odd spelling": {Name: "refs/heads/../heads/fix-x", Old: e.forkSHA, New: tip},
	} {
		if _, err := e.svcs.HeadGrant.Check(testCtx, e.fork, e.git(e.fork), e.maintainer.id, cmd); !errors.Is(err, service.ErrNoHeadGrant) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestHeadGrant_APushStartsNoRunInTheFork(t *testing.T) {
	e := newGrantedEnv(t)
	inside, err := e.svcs.Pull.Create(testCtx, e.fork.OwnerName, e.fork.Name, e.forker.id, "Inside", "", "fix-x", "main", false, nil)
	e.must(err)
	was := e.commit(e.fork, "fix-x", map[string]string{ciPath: strings.Replace(forkPullWorkflow, "on: pull_request", "on: [push, pull_request]", 1)})
	e.commit(e.fork, "other", map[string]string{"o.txt": "o"})
	before := e.forkRuns()
	tip := e.commit(e.fork, "fix-x", map[string]string{"n.txt": "n"})
	cmd := &packp.Command{Name: "refs/heads/fix-x", Old: was, New: tip}
	grant, err := e.check(was, tip, "fix-x")
	e.must(err)
	e.svcs.Push.AfterPush(e.fork, e.git(e.fork), service.CloseActor{UserID: e.maintainer.id, Username: e.maintainer.name,
		Grants: map[plumbing.ReferenceName]*service.HeadGrant{cmd.Name: grant}}, []*packp.Command{cmd}, nil, nil)
	e.must(concurrency.Wait(testCtx))
	if after := e.forkRuns(); after != before {
		t.Errorf("the fork has %d Runs, had %d (pull request #%d inside it)", after, before, inside.Number)
	}
	if !slices.ContainsFunc(e.runs(), func(r model.WorkflowRun) bool {
		return r.SHA == tip.String() && r.Status == model.CIStatusWaiting && r.NoSecrets
	}) {
		t.Error("the base has no waiting Run without secrets")
	}
	if got := e.stored().HeadSHA; got != tip.String() {
		t.Errorf("the pull request is at %s", got)
	}
	if n := e.count(`SELECT COUNT(*) FROM audit_log WHERE action = 'pull.maintainer_push' AND target_id = $1 AND actor_id = $2
	     AND metadata->>'old' = $3 AND metadata->>'new' = $4`, e.fork.ID, e.maintainer.id, was.String(), tip.String()); n != 1 {
		t.Errorf("audit entries = %d", n)
	}

	// Anybody who reads the fork can do both.
	again, err := e.svcs.Pull.Create(testCtx, e.fork.OwnerName, e.fork.Name, e.maintainer.id, "Again", "", "fix-x", "other", false, nil)
	e.must(err)
	for _, state := range []model.PRState{model.PRStateClosed, model.PRStateOpen} {
		_, err := e.svcs.Pull.SetState(testCtx, e.fork.OwnerName, e.fork.Name, again.Number, state, e.maintainer.id)
		e.must(err)
	}
	if after := e.forkRuns(); after != before {
		t.Errorf("a pull request inside the fork started %d Runs from the maintainer's commit", after-before)
	}

	next := e.commit(e.fork, "fix-x", map[string]string{"m.txt": "m"})
	e.svcs.Push.AfterPush(e.fork, e.git(e.fork), service.CloseActor{UserID: e.forker.id, Username: e.forker.name},
		[]*packp.Command{{Name: cmd.Name, Old: tip, New: next}}, nil, nil)
	e.must(concurrency.Wait(testCtx))
	if e.forkRuns() == before {
		t.Error("the owner's own push started no Run, so this test proves nothing")
	}
}
