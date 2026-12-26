package service_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type userRenameEnv struct {
	repoDirsEnv
	users  *service.UserService
	id     int64
	name   string
	repoID int64
}

func newUserRenameEnv(t *testing.T) userRenameEnv {
	t.Helper()
	env, _ := newAliasEnv(t)
	id, name := env.seedUser(t)
	t.Cleanup(func() {
		testutil.Exec(t, env.db, `DELETE FROM user_aliases WHERE user_id = $1 OR lower(name) = lower($2)`, id, name)
	})
	return userRenameEnv{
		repoDirsEnv: env,
		users:       service.NewUserService(store.NewUserStore(env.db), config.AuthConfig{}).WithAccounts(config.AccountsConfig{UsernameHold: time.Hour}, env.root),
		id:          id, name: name,
		repoID: env.createWithWiki(t, name, "app"),
	}
}

func (e userRenameEnv) rename(t *testing.T, to string) {
	t.Helper()
	if _, err := e.users.Rename(context.Background(), e.id, to, service.RenameOptions{}); err != nil {
		t.Fatalf("rename to %s: %v", to, err)
	}
}

func (e userRenameEnv) expireHold(t *testing.T, name string) {
	t.Helper()
	testutil.Exec(t, e.db, `UPDATE user_aliases SET held_until = NOW() - INTERVAL '1 minute' WHERE name = $1`, name)
}

func TestUserService_Rename_MovesDirsRowsAndRedirects(t *testing.T) {
	env := newUserRenameEnv(t)
	ctx := context.Background()
	next := newOwnerName(t)

	env.rename(t, next)

	oldGit, _ := env.dirs(env.name, "app")
	newGit, newWiki := env.dirs(next, "app")
	if pathExists(oldGit) || !pathExists(newGit) || !pathExists(newWiki) {
		t.Error("the directories did not move")
	}
	if repo, err := env.repos.Get(ctx, next, "app"); err != nil || repo.ID != env.repoID {
		t.Fatalf("Get(new/app) = %v, %v", repo, err)
	}
	if repo, err := env.repos.ResolveAlias(ctx, strings.ToUpper(env.name), "app"); err != nil || repo.ID != env.repoID {
		t.Errorf("ResolveAlias(old/app) = %v, %v", repo, err)
	}
	if u, err := env.users.ResolveAlias(ctx, env.name); err != nil || u.ID != env.id {
		t.Errorf("ResolveAlias(old) = %v, %v", u, err)
	}
	var journal int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM owner_moves WHERE from_name = $1`, env.name).Scan(&journal); err != nil || journal != 0 {
		t.Errorf("journal rows = %d, %v; want 0", journal, err)
	}
}

func TestUserService_Rename_OldPathFollowsALaterRepoRename(t *testing.T) {
	env := newUserRenameEnv(t)
	ctx := context.Background()
	next := newOwnerName(t)
	env.rename(t, next)
	repo, err := env.repos.Get(ctx, next, "app")
	if err != nil {
		t.Fatal(err)
	}
	if err := env.repos.RenameRepo(ctx, repo, env.id, "core"); err != nil {
		t.Fatal(err)
	}
	if got, err := env.repos.ResolveAlias(ctx, env.name, "app"); err != nil || got.ID != env.repoID {
		t.Errorf("ResolveAlias(old/app) = %v, %v; want repo %d", got, err, env.repoID)
	}
}

func TestHeldName_IsRefusedByEveryAccountPath(t *testing.T) {
	env := newUserRenameEnv(t)
	ctx := context.Background()
	env.rename(t, newOwnerName(t))
	users, sso := store.NewUserStore(env.db), store.NewSSOStore(env.db)
	otherID, otherName := env.seedUser(t)
	org := env.createOrg(t, otherID)
	mail := func(s string) string { return s + testutil.UniqueSuffix(t) + "@example.test" }

	for _, name := range []string{env.name, strings.ToUpper(env.name)} {
		cases := map[string]func() error{
			"register": func() error {
				return users.Create(ctx, &model.User{Username: name, Email: mail("a"), PasswordHash: "x"})
			},
			"oauth": func() error {
				_, err := users.CreateOAuthUser(ctx, name, mail("b"), "google", mail("id"), "", true)
				return err
			},
			"superadmin": func() error { _, err := users.CreateSuperadmin(ctx, name, mail("c"), "x"); return err },
			"sso":        func() error { _, err := sso.ProvisionSSOUser(ctx, name, mail("d"), "ldap", mail("dn")); return err },
			"org create": func() error { _, err := env.orgs.Create(ctx, otherID, name, "", ""); return err },
			"org rename": func() error { return env.orgs.RenameOrg(ctx, org, otherID, name) },
			"rename": func() error {
				_, err := env.users.Rename(ctx, otherID, name, service.RenameOptions{SkipHoldLimit: true})
				return err
			},
			"trigger": func() error {
				_, err := env.db.Exec(`UPDATE users SET username = $1 WHERE id = $2`, name, otherID)
				if err != nil && strings.Contains(err.Error(), "is held after a rename") {
					return service.ErrUsernameTaken
				}
				return err
			},
		}
		for path, try := range cases {
			if err := try(); !errors.Is(err, service.ErrUsernameTaken) && !errors.Is(err, service.ErrOrgNameTaken) {
				t.Errorf("%s of held name %s: err = %v, want name taken", path, name, err)
			}
		}
	}
	if u, err := users.GetByID(ctx, otherID); err != nil || u.Username != otherName {
		t.Errorf("the other account is now %v, %v", u, err)
	}
}

func TestUserService_Rename_ANameTakenAfterTheHoldLeadsOnlyToItsNewOwner(t *testing.T) {
	env := newUserRenameEnv(t)
	ctx := context.Background()
	env.rename(t, newOwnerName(t))
	env.expireHold(t, env.name)
	if _, err := env.users.ResolveAlias(ctx, env.name); err != nil {
		t.Errorf("the redirect ended with the hold: %v", err)
	}
	otherID, _ := env.seedUser(t)

	if _, err := env.users.Rename(ctx, otherID, env.name, service.RenameOptions{}); err != nil {
		t.Fatalf("take a name whose hold ended: %v", err)
	}

	wantNoAlias(t, env.repoDirsEnv, env.name, "app")
	if _, err := env.users.ResolveAlias(ctx, env.name); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("ResolveAlias err = %v, want sql.ErrNoRows", err)
	}
	if o, err := store.NewPackageStore(env.db).ResolveOwner(ctx, env.name); err != nil || o.UserID != otherID {
		t.Errorf("ResolveOwner = %+v, %v; want user %d", o, err, otherID)
	}
}

func TestUserService_Rename_HoldLimit(t *testing.T) {
	env := newUserRenameEnv(t)
	ctx := context.Background()
	names := []string{env.name}
	for i := range service.MaxHeldNames {
		names = append(names, newOwnerName(t)+string(rune('a'+i)))
		env.rename(t, names[len(names)-1])
	}

	if _, err := env.users.Rename(ctx, env.id, "x"+newOwnerName(t), service.RenameOptions{}); !errors.Is(err, service.ErrTooManyHeldNames) {
		t.Errorf("err = %v, want ErrTooManyHeldNames", err)
	}
	if gitDir, _ := env.dirs(names[len(names)-1], "app"); !pathExists(gitDir) {
		t.Error("the refused rename moved the directory")
	}
	var journal int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM owner_moves WHERE from_name = $1`, names[len(names)-1]).Scan(&journal); err != nil || journal != 0 {
		t.Errorf("journal rows after a refused rename = %d, %v", journal, err)
	}
	env.rename(t, env.name)
	if _, err := env.users.Rename(ctx, env.id, "y"+newOwnerName(t), service.RenameOptions{SkipHoldLimit: true}); err != nil {
		t.Errorf("rename without the limit: %v", err)
	}
}

func TestUserService_Rename_CaseOnlyChangeRedirectsWithoutAHold(t *testing.T) {
	env := newUserRenameEnv(t)
	ctx := context.Background()
	upper := strings.ToUpper(env.name)
	env.rename(t, upper)
	if names, err := env.users.FormerNames(ctx, env.id); err != nil || len(names) != 0 {
		t.Errorf("FormerNames = %v, %v; want none", names, err)
	}
	if got, err := env.users.GetManyByNamedUsers(ctx, []string{env.name}); err != nil || got[env.name].ID != env.id {
		t.Errorf("the old spelling names %v, %v; want user %d", got, err, env.id)
	}
	if repo, err := env.repos.ResolveAlias(ctx, env.name, "app"); err != nil || repo.ID != env.repoID {
		t.Errorf("ResolveAlias(old spelling/app) = %v, %v", repo, err)
	}
	if _, err := env.users.ResolveAlias(ctx, upper); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("ResolveAlias(current) err = %v, want sql.ErrNoRows", err)
	}
	if _, err := env.repos.ResolveAlias(ctx, upper, "app"); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("ResolveAlias(current/app) err = %v, want sql.ErrNoRows", err)
	}
	for i := range service.MaxHeldNames {
		env.rename(t, newOwnerName(t)+string(rune('a'+i)))
	}
}

// during renames the account to next and runs op once the rename has locked its rows but not yet moved the directory.
func (e userRenameEnv) during(t *testing.T, next string, op func() error) error {
	t.Helper()
	done := make(chan error, 1)
	r := store.UserRename{UserID: e.id, Old: e.name, New: next, Hold: time.Hour}
	err := store.NewUserStore(e.db).Rename(context.Background(), r, store.OwnerDirs{
		Move: func() error {
			go func() { done <- op() }()
			select {
			case err := <-done:
				t.Errorf("the operation did not wait for the rename: %v", err)
				done <- err
			case <-time.After(500 * time.Millisecond):
			}
			return os.Rename(filepath.Join(e.root, e.name), filepath.Join(e.root, next))
		},
		Undo: func() {},
	})
	if err != nil {
		t.Fatal(err)
	}
	return <-done
}

func TestUserRename_ARepositoryOperationMeanwhileLeavesNoStrandedDirectory(t *testing.T) {
	ctx := context.Background()
	t.Run("transfer in", func(t *testing.T) {
		env := newUserRenameEnv(t)
		giverID, giver := env.seedUser(t)
		gift := env.personalRepo(t, giverID, giver, "gift")
		offer := env.offer(t, gift, giverID, env.name)
		err := env.during(t, newOwnerName(t), func() error {
			_, err := env.repos.AcceptTransfer(ctx, offer.ID, env.id, giver+"/gift")
			return err
		})
		if !errors.Is(err, service.ErrUserRenamed) {
			t.Errorf("err = %v, want ErrUserRenamed", err)
		}
		env.wantUnder(t, gift.ID, giver)
	})
	for name, op := range map[string]func(userRenameEnv, *model.Repository) error{
		"repository rename": func(e userRenameEnv, r *model.Repository) error { return e.repos.RenameRepo(ctx, r, e.id, "core") },
		"delete":            func(e userRenameEnv, r *model.Repository) error { return e.repos.Delete(ctx, r.ID, e.id) },
	} {
		t.Run(name, func(t *testing.T) {
			env := newUserRenameEnv(t)
			next := newOwnerName(t)
			repo, err := env.repos.Get(ctx, env.name, "app")
			if err != nil {
				t.Fatal(err)
			}
			if err := env.during(t, next, func() error { return op(env, repo) }); !errors.Is(err, service.ErrRepoChanged) {
				t.Errorf("err = %v, want ErrRepoChanged", err)
			}
			env.wantUnder(t, env.repoID, next)
		})
	}
}

func TestUserService_Rename_RefusedWhileARepositoryIsBeingFilled(t *testing.T) {
	env := newUserRenameEnv(t)
	ctx := context.Background()
	_, src := env.seedUser(t)
	srcID, err := store.NewUserStore(env.db).GetByUsername(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	env.personalRepo(t, srcID.ID, src, "upstream")
	testutil.Exec(t, env.db, `UPDATE repositories SET is_template = TRUE, private = FALSE WHERE owner_id = $1`, srcID.ID)
	upstream, err := env.repos.Get(ctx, src, "upstream")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.repos.Fork(ctx, src, "upstream", env.id, env.name, service.ForkOptions{Name: "forked"}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.repos.CreateFromTemplate(ctx, upstream.ID, env.id, env.name, "templated", ""); err != nil {
		t.Fatal(err)
	}
	next := newOwnerName(t)
	env.rename(t, next)

	late := &model.Repository{OwnerID: env.id, CreatedBy: env.id, OwnerName: next, Name: "late", DefaultBranch: "main"}
	if err := store.NewRepoStore(env.db).CreateToFill(ctx, late); err != nil {
		t.Fatal(err)
	}
	if _, err := env.users.Rename(ctx, env.id, env.name, service.RenameOptions{}); !errors.Is(err, service.ErrUserCreating) {
		t.Errorf("err = %v, want ErrUserCreating", err)
	}
}

func TestImportCreate_WithANameFromBeforeTheRenameFails(t *testing.T) {
	env := newUserRenameEnv(t)
	env.rename(t, newOwnerName(t))
	job := &model.Import{ID: "imp" + testutil.UniqueSuffix(t), UserID: env.id, TargetOwnerID: env.id, Owner: env.name, Name: "a", SourceURL: "https://example.test/a.git"}
	if err := store.NewImportStore(env.db).Create(context.Background(), job, "h", time.Minute, 5); !errors.Is(err, service.ErrUserRenamed) {
		t.Errorf("err = %v, want ErrUserRenamed", err)
	}
}

func TestUserService_Rename_RefusedWhileWorkUsesTheDirectory(t *testing.T) {
	env := newUserRenameEnv(t)
	ctx := context.Background()
	testutil.Exec(t, env.db, `INSERT INTO repo_mirrors (repo_id, remote_url, interval_seconds, next_sync_at, lease_until)
		VALUES ($1, 'https://example.test/a.git', 3600, NOW(), NOW() + INTERVAL '1 minute')`, env.repoID)
	if _, err := env.users.Rename(ctx, env.id, newOwnerName(t), service.RenameOptions{}); !errors.Is(err, service.ErrUserSyncing) {
		t.Errorf("err = %v, want ErrUserSyncing", err)
	}
	testutil.Exec(t, env.db, `DELETE FROM repo_mirrors WHERE repo_id = $1`, env.repoID)
	importID := "imp" + testutil.UniqueSuffix(t)
	testutil.Exec(t, env.db, `INSERT INTO imports (id, user_id, source_url, owner_id, owner_name, name, status)
		VALUES ($1, $2, 'https://example.test/a.git', $2, $3, 'a', 'running')`, importID, env.id, env.name)
	t.Cleanup(func() { testutil.Exec(t, env.db, `DELETE FROM imports WHERE id = $1`, importID) })
	if _, err := env.users.Rename(ctx, env.id, newOwnerName(t), service.RenameOptions{}); !errors.Is(err, service.ErrUserImporting) {
		t.Errorf("err = %v, want ErrUserImporting", err)
	}
}

func TestUserService_Rename_RewritesStoredCopies(t *testing.T) {
	env := newUserRenameEnv(t)
	next := newOwnerName(t)
	gistID := "gist" + testutil.UniqueSuffix(t)
	if err := env.repos.Delete(context.Background(), env.repoID, env.id); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, env.db, `INSERT INTO gists (id, owner_id, owner_name) VALUES ($1, $2, $3)`, gistID, env.id, env.name)
	testutil.Exec(t, env.db, `INSERT INTO events (actor_id, actor_name, repo_id, repo_name, owner_name, event_type) VALUES ($1, $2, $3, 'app', $2, 'push')`,
		env.id, env.name, env.repoID)
	testutil.Exec(t, env.db, `INSERT INTO notifications (user_id, actor_id, actor_name, type, repo_id, repo_name, owner_name, subject_id, subject_url)
		VALUES ($1, $1, $2, 'mention', $3, 'app', $2, 1, '/' || $2 || '/app/issues/1')`, env.id, env.name, env.repoID)
	followeeID, _ := env.seedUser(t)
	testutil.Exec(t, env.db, `INSERT INTO notifications (user_id, actor_id, actor_name, type, subject_id, subject_url)
		VALUES ($1, $2, $3, 'followed', $2, '/' || $3)`, followeeID, env.id, env.name)

	env.rename(t, next)

	for query, want := range map[string]string{
		`SELECT owner_name FROM repositories WHERE owner_id = $1`:                                              next,
		`SELECT owner_name FROM gists WHERE owner_id = $1`:                                                     next,
		`SELECT actor_name || ' ' || owner_name FROM events WHERE actor_id = $1`:                               next + " " + next,
		`SELECT actor_name || ' ' || subject_url FROM notifications WHERE actor_id = $1 AND type = 'mention'`:  next + " /" + next + "/app/issues/1",
		`SELECT actor_name || ' ' || subject_url FROM notifications WHERE actor_id = $1 AND type = 'followed'`: next + " /" + next,
	} {
		var got string
		if err := env.db.QueryRow(query, env.id).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", query, got, err, want)
		}
	}
	if err := env.repos.Restore(context.Background(), env.repoID, env.id, false); err != nil {
		t.Fatalf("restore after the rename: %v", err)
	}
	if gitDir, _ := env.dirs(next, "app"); !pathExists(gitDir) {
		t.Error("the restored repository has no directory")
	}
}

func TestUserService_StopNameRedirect_KeepsTheHoldAndEndsEveryLink(t *testing.T) {
	env := newUserRenameEnv(t)
	ctx := context.Background()
	repo, err := env.repos.Get(ctx, env.name, "app")
	if err != nil {
		t.Fatal(err)
	}
	if err := env.repos.RenameRepo(ctx, repo, env.id, "core"); err != nil {
		t.Fatal(err)
	}
	env.rename(t, newOwnerName(t))

	if err := env.users.StopNameRedirect(ctx, env.id, env.name); err != nil {
		t.Fatal(err)
	}

	wantNoAlias(t, env.repoDirsEnv, env.name, "core")
	wantNoAlias(t, env.repoDirsEnv, env.name, "app")
	if _, err := env.users.ResolveAlias(ctx, env.name); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("ResolveAlias err = %v, want sql.ErrNoRows", err)
	}
	if _, err := store.NewPackageStore(env.db).ResolveOwner(ctx, env.name); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("ResolveOwner err = %v, want sql.ErrNoRows", err)
	}
	if taken, err := store.NewUserStore(env.db).OwnerNameTaken(ctx, env.name); err != nil || !taken {
		t.Errorf("OwnerNameTaken = %v, %v; want the name still held", taken, err)
	}
}

func TestUserService_ReleaseName(t *testing.T) {
	env := newUserRenameEnv(t)
	ctx := context.Background()
	env.rename(t, newOwnerName(t))
	otherID, _ := env.seedUser(t)

	if err := env.users.ReleaseName(ctx, otherID, env.name); !errors.Is(err, service.ErrNameNotHeld) {
		t.Errorf("release by someone else: err = %v, want ErrNameNotHeld", err)
	}
	if err := env.users.ReleaseName(ctx, env.id, env.name); err != nil {
		t.Fatal(err)
	}
	wantNoAlias(t, env.repoDirsEnv, env.name, "app")
	if _, err := env.users.Rename(ctx, otherID, env.name, service.RenameOptions{}); err != nil {
		t.Errorf("take a released name: %v", err)
	}
}

func TestDeletedAccount_KeepsItsHoldWithoutRedirecting(t *testing.T) {
	env := newUserRenameEnv(t)
	ctx := context.Background()
	env.rename(t, newOwnerName(t))
	testutil.Exec(t, env.db, `DELETE FROM repositories WHERE owner_id = $1`, env.id)
	testutil.Exec(t, env.db, `DELETE FROM users WHERE id = $1`, env.id)

	if _, err := env.users.ResolveAlias(ctx, env.name); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("ResolveAlias err = %v, want sql.ErrNoRows", err)
	}
	if taken, err := store.NewUserStore(env.db).OwnerNameTaken(ctx, env.name); err != nil || !taken {
		t.Errorf("OwnerNameTaken = %v, %v; want held", taken, err)
	}
}

func TestCreateRepo_WithANameFromBeforeTheRenameFails(t *testing.T) {
	env := newUserRenameEnv(t)
	env.rename(t, newOwnerName(t))
	err := store.NewRepoStore(env.db).CreateWithOwnerName(context.Background(),
		&model.Repository{OwnerID: env.id, CreatedBy: env.id, OwnerName: env.name, Name: "late", DefaultBranch: "main"})
	if !errors.Is(err, service.ErrUserRenamed) {
		t.Errorf("err = %v, want ErrUserRenamed", err)
	}
}

func TestRepairOwnerMoves_LeavesADirectorySomebodyElseHolds(t *testing.T) {
	env := newUserRenameEnv(t)
	_, loser := env.seedUser(t)
	testutil.Exec(t, env.db, `INSERT INTO owner_moves (from_name, to_name) VALUES ($1, $2)`, loser, env.name)
	if err := env.repos.RepairOwnerMoves(context.Background()); err != nil {
		t.Fatal(err)
	}
	if gitDir, _ := env.dirs(env.name, "app"); !pathExists(gitDir) {
		t.Error("the repair moved the directory of the account that has the name")
	}
	var n int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM owner_moves WHERE to_name = $1`, env.name).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d journal rows left, %v", n, err)
	}
}

func TestUserRename_OnePendingMovePerName(t *testing.T) {
	env := newUserRenameEnv(t)
	next := newOwnerName(t)
	testutil.Exec(t, env.db, `INSERT INTO owner_moves (from_name, to_name) VALUES ('crashed', $1)`, strings.ToUpper(next))
	t.Cleanup(func() { testutil.Exec(t, env.db, `DELETE FROM owner_moves WHERE from_name = 'crashed'`) })
	err := store.NewUserStore(env.db).Rename(context.Background(), store.UserRename{UserID: env.id, Old: env.name, New: next}, store.OwnerDirs{})
	if !errors.Is(err, service.ErrUsernameTaken) {
		t.Errorf("err = %v, want ErrUsernameTaken", err)
	}
}

func TestRepairOwnerMoves_WaitsForARenameInProgress(t *testing.T) {
	env := newUserRenameEnv(t)
	tx, err := env.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext('owner_move'), 0)`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := env.repos.RepairOwnerMoves(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want it to wait for the lock", err)
	}
}

func TestRepairOwnerMoves(t *testing.T) {
	env := newUserRenameEnv(t)
	ctx := context.Background()
	next := newOwnerName(t)
	oldDir, newDir := filepath.Join(env.root, env.name), filepath.Join(env.root, next)
	journal := func() {
		testutil.Exec(t, env.db, `INSERT INTO owner_moves (from_name, to_name) VALUES ($1, $2)`, env.name, next)
	}
	check := func(when string) {
		t.Helper()
		if err := env.repos.RepairOwnerMoves(ctx); err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if gitDir, _ := env.dirs(env.name, "app"); !pathExists(gitDir) || pathExists(newDir) {
			t.Errorf("%s: the directory is not back at the old name", when)
		}
		var n int
		if err := env.db.QueryRow(`SELECT COUNT(*) FROM owner_moves WHERE from_name = $1`, env.name).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d journal rows left, %v", when, n, err)
		}
	}

	journal()
	check("crash before the move")

	journal()
	if err := os.Rename(oldDir, newDir); err != nil {
		t.Fatal(err)
	}
	check("crash after the move")

	journal()
	if err := os.Rename(oldDir, newDir); err != nil {
		t.Fatal(err)
	}
	late := filepath.Join(oldDir, "late.git")
	if err := os.MkdirAll(late, 0o755); err != nil {
		t.Fatal(err)
	}
	check("a repository created meanwhile")
	if !pathExists(late) {
		t.Error("the repository created meanwhile is gone")
	}
}

// A new column that copies a username must be renamed too, or be listed here with the reason it isn't.
func TestUserRename_CoversEveryNameColumn(t *testing.T) {
	env := newUserRenameEnv(t)
	other := map[string]string{
		"password_reset_tokens.issued_by": "a channel, not a person", "audit_log.actor_name": "keeps the name of the time", "audit_log.target_name": "keeps the name of the time",
		"repo_aliases.owner_name": "a former path",
	}
	covered := store.RenamedNameColumns()
	rows, err := env.db.Query(`SELECT table_name || '.' || column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND data_type = 'text'
		  AND (column_name ~ '^(actor|author|owner|user)_?name$' OR column_name ~ '_by(_name)?$')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		if _, ok := other[c]; !ok && !covered[c] {
			t.Errorf("%s looks like a copied username that a rename leaves behind", c)
		}
	}
	if err := rows.Err(); err != nil {
		t.Error(err)
	}
}
