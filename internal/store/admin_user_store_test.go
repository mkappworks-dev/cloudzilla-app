package store_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestUserStore_NeverZeroActiveSuperadmins(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	ctx := context.Background()
	users := store.NewUserStore(db)
	only := testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t))

	if _, err := users.Suspend(ctx, only); !errors.Is(err, store.ErrLastSuperadmin) {
		t.Errorf("suspend last: got %v", err)
	}
	if err := users.Demote(ctx, only); !errors.Is(err, store.ErrLastSuperadmin) {
		t.Errorf("demote last: got %v", err)
	}
	if _, err := users.DeleteWithOwnedRepos(ctx, only, nil); !errors.Is(err, store.ErrLastSuperadmin) {
		t.Errorf("delete last: got %v", err)
	}
	if last, err := users.IsLastActiveSuperadmin(ctx, only); err != nil || !last {
		t.Errorf("IsLastActiveSuperadmin = %v, %v; want true", last, err)
	}

	other := testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t))
	testutil.Exec(t, db, `UPDATE users SET suspended_at = NOW() WHERE id = $1`, other)
	if err := users.Demote(ctx, only); !errors.Is(err, store.ErrLastSuperadmin) {
		t.Errorf("demote with only a suspended other: got %v", err)
	}

	plain := testutil.SeedUser(t, db, testutil.UniqueSuffix(t))
	if _, err := users.Suspend(ctx, plain); err != nil {
		t.Errorf("suspend plain user: %v", err)
	}
}

func TestUserStore_ConcurrentDemotionsLeaveOneSuperadmin(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	ctx := context.Background()
	users := store.NewUserStore(db)
	a := testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t))
	b := testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t))

	for round := 0; round < 10; round++ {
		testutil.Exec(t, db, `UPDATE users SET is_superadmin = TRUE, suspended_at = NULL WHERE id IN ($1, $2)`, a, b)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, id := range []int64{a, b} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if i == 0 {
					errs[i] = users.Demote(ctx, id)
				} else {
					_, errs[i] = users.Suspend(ctx, id)
				}
			}()
		}
		wg.Wait()
		var active int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE is_superadmin AND suspended_at IS NULL AND id <> ghost_user_id()`).Scan(&active); err != nil {
			t.Fatal(err)
		}
		if active != 1 {
			t.Fatalf("round %d: %d active superadmins left (errs %v)", round, active, errs)
		}
		if !errors.Is(errs[0], store.ErrLastSuperadmin) && !errors.Is(errs[1], store.ErrLastSuperadmin) {
			t.Fatalf("round %d: neither removal was refused: %v", round, errs)
		}
	}
}

func TestUserStore_SuspendEndsSessionsForGood(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	users := store.NewUserStore(db)
	id := testutil.SeedUser(t, db, testutil.UniqueSuffix(t))
	before, err := users.SessionState(ctx, id)
	if err != nil {
		t.Fatal(err)
	}

	if changed, err := users.Suspend(ctx, id); err != nil || !changed {
		t.Fatalf("Suspend = %v, %v", changed, err)
	}
	if changed, err := users.Suspend(ctx, id); err != nil || changed {
		t.Errorf("second Suspend = %v, %v; want false", changed, err)
	}
	if _, err := users.SessionState(ctx, id); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("SessionState while suspended: %v", err)
	}
	if changed, err := users.Unsuspend(ctx, id); err != nil || !changed {
		t.Fatalf("Unsuspend = %v, %v", changed, err)
	}
	after, err := users.SessionState(ctx, id)
	if err != nil || after.Version == before.Version {
		t.Errorf("session version %d → %d (%v); want it bumped", before.Version, after.Version, err)
	}
}

func TestUserStore_PromoteRefusesSuspended(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	users := store.NewUserStore(db)
	id := testutil.SeedUser(t, db, testutil.UniqueSuffix(t))
	testutil.Exec(t, db, `UPDATE users SET suspended_at = NOW() WHERE id = $1`, id)
	if err := users.Promote(ctx, id); !errors.Is(err, store.ErrUserSuspended) {
		t.Errorf("Promote suspended: %v", err)
	}
	testutil.Exec(t, db, `UPDATE users SET suspended_at = NULL WHERE id = $1`, id)
	if err := users.Promote(ctx, id); err != nil {
		t.Fatalf("Promote: %v", err)
	}
	if st, _ := users.SessionState(ctx, id); !st.IsSuperadmin {
		t.Error("not promoted")
	}
}

func TestUserStore_RevokeCredentialsKeepsDeployKeys(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	users := store.NewUserStore(db)
	sfx := testutil.UniqueSuffix(t)
	id := testutil.SeedUser(t, db, sfx)
	repoID := testutil.SeedRepo(t, db, id, "testuser_"+sfx, sfx)
	testutil.Exec(t, db, `INSERT INTO access_tokens (user_id, name, token_hash, last_eight) VALUES ($1, 't', $2, '12345678')`, id, "revoke_"+sfx)
	testutil.Exec(t, db, `INSERT INTO ssh_keys (user_id, title, public_key, fingerprint) VALUES ($1, 'k', 'ssh-ed25519 AAAA', $2)`, id, "fp_user_"+sfx)
	testutil.Exec(t, db, `INSERT INTO deploy_keys (repo_id, title, public_key, fingerprint) VALUES ($1, 'd', 'ssh-ed25519 BBBB', $2)`, repoID, "fp_deploy_"+sfx)
	testutil.Exec(t, db, `INSERT INTO gpg_keys (user_id, key_id, fingerprint, public_key) VALUES ($1, 'k', $2, 'armored')`, id, "fp_gpg_"+sfx)
	testutil.Exec(t, db, `INSERT INTO ssh_signing_keys (user_id, title, public_key, fingerprint) VALUES ($1, 's', 'ssh-ed25519 CCCC', $2)`, id, "fp_sign_"+sfx)
	testutil.Exec(t, db, `INSERT INTO passkeys (user_id, credential_id, public_key, aaguid, backup_eligible, backup_state, rp_id, name) VALUES ($1, $2, 'k', '', FALSE, FALSE, 'localhost', 'p')`, id, []byte("cred_"+sfx))
	testutil.Exec(t, db, `INSERT INTO passkey_challenges (challenge_hash, purpose, user_id, browser_hash, session, expires_at) VALUES ($2, 'register', $1, '', '{}', NOW() + INTERVAL '5 minutes')`, id, "hash_"+sfx)
	before, _ := users.SessionState(ctx, id)

	got, err := users.RevokeCredentials(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got != (model.RevokedCredentials{AccessTokens: 1, SSHKeys: 1, GPGKeys: 1, SSHSigningKeys: 1, Passkeys: 1}) {
		t.Errorf("revoked %+v", got)
	}
	var challenges int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM passkey_challenges WHERE user_id = $1`, id).Scan(&challenges); err != nil || challenges != 0 {
		t.Errorf("a passkey being added survived: %d challenges (%v)", challenges, err)
	}
	var deployKeys int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM deploy_keys WHERE repo_id = $1`, repoID).Scan(&deployKeys); err != nil || deployKeys != 1 {
		t.Errorf("deploy keys left = %d (%v), want 1", deployKeys, err)
	}
	if after, _ := users.SessionState(ctx, id); after.Version != before.Version+1 {
		t.Errorf("session version %d → %d, want bumped", before.Version, after.Version)
	}
}

func TestUserStore_SoleOwnedOrgNames(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	sfx := testutil.UniqueSuffix(t)
	owner := testutil.SeedUser(t, db, "owner_"+sfx)
	coOwner := testutil.SeedUser(t, db, "co_"+sfx)
	seedOrg := func(name string, owners ...int64) {
		var orgID int64
		if err := db.QueryRowContext(ctx, `INSERT INTO organizations (name) VALUES ($1) RETURNING id`, name).Scan(&orgID); err != nil {
			t.Fatal(err)
		}
		testutil.DeleteOrgOnCleanup(t, db, orgID)
		for _, u := range owners {
			testutil.Exec(t, db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'owner')`, orgID, u)
		}
	}
	seedOrg("testorg_solo_"+sfx, owner)
	seedOrg("testorg_shared_"+sfx, owner, coOwner)

	got, err := store.NewUserStore(db).SoleOwnedOrgNames(ctx, owner)
	if err != nil || !slices.Equal(got, []string{"testorg_solo_" + sfx}) {
		t.Errorf("SoleOwnedOrgNames = %v, %v", got, err)
	}
}

func TestUserStore_ListForAdmin(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	ctx := context.Background()
	users := store.NewUserStore(db)
	admin := testutil.SeedSuperadmin(t, db, "a")
	plain := testutil.SeedUser(t, db, "b")
	suspended := testutil.SeedUser(t, db, "c")
	wild := testutil.SeedUser(t, db, "x_y")
	testutil.Exec(t, db, `UPDATE users SET suspended_at = NOW() WHERE id = $1`, suspended)
	testutil.Exec(t, db, `UPDATE users SET created_at = NOW() - make_interval(mins => id::int)`)

	ids := func(f model.AdminUserFilter, page, perPage int) ([]int64, int) {
		t.Helper()
		rows, total, err := users.ListForAdmin(ctx, f, page, perPage)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, r := range rows {
			out = append(out, r.User.ID)
		}
		return out, total
	}

	if got, total := ids(model.AdminUserFilter{}, 1, 50); total != 4 || !slices.Equal(got, []int64{admin, plain, suspended, wild}) {
		t.Errorf("all = %v (total %d); want newest first, ghost excluded", got, total)
	}
	if got, total := ids(model.AdminUserFilter{}, 2, 3); total != 4 || !slices.Equal(got, []int64{wild}) {
		t.Errorf("page 2 = %v (total %d)", got, total)
	}
	if got, _ := ids(model.AdminUserFilter{Role: model.AdminUserRoleSuperadmin}, 1, 50); !slices.Equal(got, []int64{admin}) {
		t.Errorf("superadmins = %v", got)
	}
	if got, _ := ids(model.AdminUserFilter{Status: model.AdminUserStatusSuspended}, 1, 50); !slices.Equal(got, []int64{suspended}) {
		t.Errorf("suspended = %v", got)
	}
	if got, _ := ids(model.AdminUserFilter{Status: model.AdminUserStatusActive}, 1, 50); slices.Contains(got, suspended) || len(got) != 3 {
		t.Errorf("active = %v", got)
	}
	if got, _ := ids(model.AdminUserFilter{Query: "TESTUSER_B"}, 1, 50); !slices.Equal(got, []int64{plain}) {
		t.Errorf("username prefix = %v", got)
	}
	if got, _ := ids(model.AdminUserFilter{Query: "testadmin_a@"}, 1, 50); !slices.Equal(got, []int64{admin}) {
		t.Errorf("email prefix = %v", got)
	}
	if got, _ := ids(model.AdminUserFilter{Query: "testuser_x_"}, 1, 50); !slices.Equal(got, []int64{wild}) {
		t.Errorf("literal underscore = %v", got)
	}
	if got, _ := ids(model.AdminUserFilter{Query: "%"}, 1, 50); len(got) != 0 {
		t.Errorf("percent = %v, want none", got)
	}
	if got, _ := ids(model.AdminUserFilter{Query: "R_X"}, 1, 50); !slices.Equal(got, []int64{wild}) {
		t.Errorf("contains literal underscore = %v", got)
	}
	if got, _ := ids(model.AdminUserFilter{Query: "@test"}, 1, 50); len(got) != 4 {
		t.Errorf("email middle = %v, want all four", got)
	}
	if got, _ := ids(model.AdminUserFilter{TwoFactor: "on"}, 1, 50); len(got) != 0 {
		t.Errorf("2fa on before any is enabled = %v", got)
	}
	if got, _ := ids(model.AdminUserFilter{TwoFactor: "sideways"}, 1, 50); len(got) != 4 {
		t.Errorf("unknown 2fa value = %v, want it ignored", got)
	}
	if got, _ := ids(model.AdminUserFilter{Sort: "username"}, 1, 50); !slices.Equal(got, []int64{admin, plain, suspended, wild}) {
		t.Errorf("username asc = %v", got)
	}
	if got, _ := ids(model.AdminUserFilter{Sort: "email", Desc: true}, 1, 50); !slices.Equal(got, []int64{wild, suspended, plain, admin}) {
		t.Errorf("email desc = %v", got)
	}
	if got, _ := ids(model.AdminUserFilter{Sort: "created"}, 1, 50); !slices.Equal(got, []int64{wild, suspended, plain, admin}) {
		t.Errorf("created asc = %v", got)
	}
}

func TestUserStore_ListForAdmin_ContainsAndTwoFactor(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	ctx := context.Background()
	users := store.NewUserStore(db)
	seed := func(username, email string, superadmin, totp, suspended bool) int64 {
		t.Helper()
		var id int64
		err := db.QueryRowContext(ctx,
			`INSERT INTO users (username, email, password_hash, is_superadmin, totp_enabled, suspended_at)
			 VALUES ($1, $2, 'x', $3, $4, CASE WHEN $5 THEN NOW() END) RETURNING id`,
			username, email, superadmin, totp, suspended).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ines := seed("ines", "ines.novak@example.com", false, true, false)
	ci := seed("novak-ci", "ci@example.com", false, false, false)
	boss := seed("boss", "boss@example.com", true, true, false)
	gone := seed("gonenovak", "gone@example.com", false, true, true)
	odd := seed("pct", "100%_sure@example.com", false, false, false)

	ids := func(f model.AdminUserFilter) []int64 {
		t.Helper()
		rows, _, err := users.ListForAdmin(ctx, f, 1, 50)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, r := range rows {
			out = append(out, r.User.ID)
		}
		slices.Sort(out)
		return out
	}
	sorted := func(v ...int64) []int64 { slices.Sort(v); return v }

	for _, c := range []struct {
		name string
		f    model.AdminUserFilter
		want []int64
	}{
		{"contains username or email", model.AdminUserFilter{Query: "NOVAK"}, sorted(ines, ci, gone)},
		{"underscore is literal", model.AdminUserFilter{Query: "_"}, sorted(odd)},
		{"percent is literal", model.AdminUserFilter{Query: "%"}, sorted(odd)},
		{"backslash is literal", model.AdminUserFilter{Query: `\`}, nil},
		{"2fa on", model.AdminUserFilter{TwoFactor: model.AdminUserTwoFactorOn}, sorted(ines, boss, gone)},
		{"2fa off", model.AdminUserFilter{TwoFactor: model.AdminUserTwoFactorOff}, sorted(ci, odd)},
		{"2fa any", model.AdminUserFilter{}, sorted(ines, ci, boss, gone, odd)},
		{"2fa on and search", model.AdminUserFilter{Query: "novak", TwoFactor: model.AdminUserTwoFactorOn}, sorted(ines, gone)},
		{"2fa off and search", model.AdminUserFilter{Query: "novak", TwoFactor: model.AdminUserTwoFactorOff}, sorted(ci)},
		{"2fa on and role", model.AdminUserFilter{Role: model.AdminUserRoleSuperadmin, TwoFactor: model.AdminUserTwoFactorOn}, sorted(boss)},
		{"2fa on and status", model.AdminUserFilter{Status: model.AdminUserStatusActive, TwoFactor: model.AdminUserTwoFactorOn}, sorted(ines, boss)},
		{"2fa on, suspended, search", model.AdminUserFilter{Query: "novak", Status: model.AdminUserStatusSuspended, TwoFactor: model.AdminUserTwoFactorOn}, sorted(gone)},
	} {
		if got := ids(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
