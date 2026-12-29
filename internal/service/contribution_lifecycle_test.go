package service_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e *ciEnv) importContributions(section string) *model.SettingsPlan {
	e.t.Helper()
	in := service.SettingsImport{File: []byte(`{"version": 1, "contributions": ` + section + `}`)}
	p, err := e.svcs.RepoSettingsFile.Preview(testCtx, e.repo, e.owner.id, in)
	e.must(err)
	_, err = e.svcs.RepoSettingsFile.Import(testCtx, e.repo, e.owner.id, e.owner.name, in, p.Digest)
	e.must(err)
	return p
}

func (e *ciEnv) approvedNames() string {
	e.t.Helper()
	list, err := e.svcs.Contribution.Approved(testCtx, e.repo.ID)
	e.must(err)
	names := make([]string, len(list))
	for i, a := range list {
		names[i] = a.Name
	}
	return strings.Join(names, ",")
}

func TestImportContributions_ReplacesTheListAndTellsOnlyWhoIsNew(t *testing.T) {
	e := newCIEnv(t, nil)
	kept, dropped, added, writer := e.user(), e.user(), e.user(), e.role(e.repo, model.RoleWriter)
	e.mustApprove(kept.name)
	e.mustApprove(dropped.name)

	p := e.importContributions(`{"pull_requests": "approved", "approved_contributors": ["` + kept.name + `", "@` + added.name + `", "` + writer.name + `"]}`)
	wantItem(t, p, "contributions", "Open pull requests", model.SettingsChangeChanged, "everyone who can read → write access and approved contributors")
	wantItem(t, p, "contributions", "Start discussions", model.SettingsChangeUnchanged)
	if got, want := e.approvedNames(), kept.name+","+added.name+","+writer.name; got != want {
		t.Errorf("approved = %s, want %s", got, want)
	}
	levels, err := e.svcs.Contribution.Levels(testCtx, e.repo.ID)
	e.must(err)
	want := model.DefaultContributionLevels()
	want.PullRequests = model.ContributionApproved
	if levels != want {
		t.Errorf("levels = %+v", levels)
	}
	for who, n := range map[ciUser]int{kept: 0, added: 1, writer: 0} {
		if got := e.toldApproved(who); got != n {
			t.Errorf("%s was told %d times, want %d", who.name, got, n)
		}
	}

	before := e.approvedNames()
	e.importContributions(`{"issues": "writers"}`)
	if got := e.approvedNames(); got != before {
		t.Errorf("a file without the list changed it to %s", got)
	}
	if levels, err := e.svcs.Contribution.Levels(testCtx, e.repo.ID); err != nil || !levels.DeletionRequests {
		t.Errorf("a file without deletion_requests changed it: %v", err)
	}
	p = e.importContributions(`{"deletion_requests": false}`)
	wantItem(t, p, "contributions", "Delete what they opened", model.SettingsChangeChanged, "authors can ask an administrator → administrators only")
	if levels, err := e.svcs.Contribution.Levels(testCtx, e.repo.ID); err != nil || levels.DeletionRequests {
		t.Errorf("deletion_requests wasn't imported: %v", err)
	}
}

func TestImportContributions_LeavesOutWhoCantBeApproved(t *testing.T) {
	e := newCIEnv(t, nil)
	stranger, banned := e.user(), e.role(e.repo, model.RoleReader)
	e.mustBan(banned)
	e.setPrivate(e.repo, true)
	ghost := "ghost" + testutil.UniqueSuffix(t)

	p := e.importContributions(`{"issues": "approved", "approved_contributors": ["` + ghost + `", "` + stranger.name + `", "` + banned.name + `"]}`)
	text := strings.Join(planItem(t, p, "contributions", "Approved contributors").Warnings, "\n")
	for _, want := range []string{"There is no user " + ghost + " here.", stranger.name + " can't read this repository.",
		banned.name + " is banned from this repository.", "Nobody is on the list"} {
		if !strings.Contains(text, want) {
			t.Errorf("warnings %q miss %q", text, want)
		}
	}
	if got := e.approvedNames(); got != "" {
		t.Errorf("approved = %s", got)
	}
}

type contributionRows struct{ levels, accounts, teams, bans int }

func (e repoDirsEnv) contributionRows(t *testing.T, repoID int64) contributionRows {
	t.Helper()
	var r contributionRows
	if err := e.db.QueryRow(`SELECT
		(SELECT COUNT(*) FROM repo_contribution_levels WHERE repo_id = $1),
		(SELECT COUNT(user_id) FROM repo_approved_contributors WHERE repo_id = $1),
		(SELECT COUNT(team_id) FROM repo_approved_contributors WHERE repo_id = $1),
		(SELECT COUNT(*) FROM repo_bans WHERE repo_id = $1)`, repoID).Scan(&r.levels, &r.accounts, &r.teams, &r.bans); err != nil {
		t.Fatal(err)
	}
	return r
}

func (e *grantEnv) seedContributions(t *testing.T, repoID, approved int64, banned ...int64) {
	t.Helper()
	team := e.team(t, nil, "")
	testutil.Exec(t, e.db, `INSERT INTO repo_contribution_levels (repo_id, pull_requests) VALUES ($1, 'approved')`, repoID)
	testutil.Exec(t, e.db, `INSERT INTO repo_approved_contributors (repo_id, user_id) VALUES ($1, $2)`, repoID, approved)
	testutil.Exec(t, e.db, `INSERT INTO repo_approved_contributors (repo_id, team_id) SELECT $1, id FROM teams WHERE org_id = $2 AND slug = $3`, repoID, e.orgID, team)
	for _, id := range banned {
		testutil.Exec(t, e.db, `INSERT INTO repo_bans (repo_id, user_id) VALUES ($1, $2)`, repoID, id)
	}
}

func TestContributions_ATransferDropsTeamsAndTheNewOwnersBan(t *testing.T) {
	ctx := context.Background()
	want := contributionRows{levels: 1, accounts: 1, bans: 1}

	t.Run("moved at once", func(t *testing.T) {
		e := newGrantEnv(t)
		approved, _ := e.seedUser(t)
		banned, _ := e.seedUser(t)
		to, toName := e.seedUser(t)
		e.seedContributions(t, e.private.ID, approved, banned, to)
		if err := store.NewRepoStore(e.db).UpdateOwner(ctx, e.private.ID, e.orgName, e.private.Name, to, 0, toName, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		if got := e.contributionRows(t, e.private.ID); got != want {
			t.Errorf("rows = %+v, want %+v", got, want)
		}
	})
	t.Run("into an organization", func(t *testing.T) {
		e := newGrantEnv(t)
		approved, _ := e.seedUser(t)
		from, fromName := e.seedUser(t)
		banned, _ := e.seedUser(t)
		repo := e.personalRepo(t, from, fromName, "moving")
		e.seedContributions(t, repo.ID, approved, banned, e.ownerID)
		if err := store.NewRepoStore(e.db).UpdateOwner(ctx, repo.ID, fromName, repo.Name, 0, e.orgID, e.orgName, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		if got := e.contributionRows(t, repo.ID); got != want {
			t.Errorf("rows = %+v, want %+v", got, want)
		}
	})
	t.Run("accepted", func(t *testing.T) {
		e := newGrantEnv(t)
		approved, _ := e.seedUser(t)
		banned, _ := e.seedUser(t)
		from, fromName := e.seedUser(t)
		to, toName := e.seedUser(t)
		repo := e.personalRepo(t, from, fromName, "gift")
		e.seedContributions(t, repo.ID, approved, banned, to)
		transfer := e.offer(t, repo, from, toName)
		if _, err := e.repos.AcceptTransfer(ctx, transfer.ID, to, fromName+"/gift"); err != nil {
			t.Fatal(err)
		}
		if got := e.contributionRows(t, repo.ID); got != want {
			t.Errorf("rows = %+v, want %+v", got, want)
		}
	})
}

func TestContributions_FollowARenameAndGoWithTheAccountOrTeam(t *testing.T) {
	e := newCIEnv(t, nil)
	approved, banned := e.user(), e.user()
	e.mustApprove(approved.name)
	e.mustBan(banned)
	renamed := "renamed" + testutil.UniqueSuffix(t)
	e.exec(`UPDATE users SET username = $2 WHERE id = $1`, approved.id, renamed)
	if got := e.approvedNames(); got != renamed {
		t.Errorf("approved after a rename = %s", got)
	}

	team := e.teamOf(e.user())
	e.exec(`INSERT INTO repo_approved_contributors (repo_id, team_id) VALUES ($1, $2)`, e.repo.ID, team)
	levels := model.DefaultContributionLevels()
	levels.Issues = model.ContributionApproved
	e.setLevels(levels)
	e.exec(`DELETE FROM teams WHERE id = $1`, team)
	e.exec(`DELETE FROM users WHERE id = ANY($1)`, []int64{approved.id, banned.id})
	if got := e.approvedNames(); got != "" {
		t.Errorf("approved after the deletions = %s", got)
	}
	if bans, err := e.svcs.Contribution.Bans(testCtx, e.repo.ID); err != nil || len(bans) != 0 {
		t.Errorf("bans after the deletion = %v %v", bans, err)
	}
	if got, err := e.svcs.Contribution.Levels(testCtx, e.repo.ID); err != nil || got != levels {
		t.Errorf("an emptied list changed the levels to %+v %v", got, err)
	}
}

func TestContributions_AForkAndATemplateCopyStartWithTheDefaults(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{"README.md": "hi"})
	approved, banned, copier := e.user(), e.user(), e.user()
	e.setLevels(allLevels(model.ContributionApproved))
	e.mustApprove(approved.name)
	e.mustBan(banned)
	e.exec(`UPDATE repositories SET is_template = TRUE WHERE id = $1`, e.repo.ID)

	fork, err := e.svcs.Repo.Fork(testCtx, e.repo.OwnerName, e.repo.Name, copier.id, copier.name, service.ForkOptions{Name: "forked"})
	e.must(err)
	made, err := e.svcs.Repo.CreateFromTemplate(testCtx, e.repo.ID, copier.id, copier.name, "made", "")
	e.must(err)
	for _, repo := range []*model.Repository{fork, made} {
		levels, err := e.svcs.Contribution.Levels(testCtx, repo.ID)
		e.must(err)
		list, err := e.svcs.Contribution.Approved(testCtx, repo.ID)
		e.must(err)
		bans, err := e.svcs.Contribution.Bans(testCtx, repo.ID)
		e.must(err)
		if levels != model.DefaultContributionLevels() || len(list) != 0 || len(bans) != 0 {
			t.Errorf("%s starts with %+v %v %v", repo.Name, levels, list, bans)
		}
	}
}
