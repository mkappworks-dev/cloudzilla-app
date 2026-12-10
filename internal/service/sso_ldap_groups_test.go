package service

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const (
	testAdminsDN = "cn=admins,ou=groups,dc=test"
	testStaffDN  = "cn=staff,ou=groups,dc=test"
	testSyncDN   = "cn=sync,dc=test"
	testSyncPW   = "sync-pw"
)

func testUserDN(name string) string { return "uid=" + name + ",ou=people,dc=test" }

func newGroupTestService(t *testing.T) (*SSOService, *sql.DB, *fakeDir) {
	t.Helper()
	svc, db := newSSOTestService(t)
	svc.WithSecrets(samlTestBox()).WithAudit(NewAuditService(store.NewAuditLogStore(db)))
	dir := newFakeDir(t)
	dir.add(testAdminsDN, "", "")
	dir.add(testStaffDN, "", "")
	return svc, db, dir
}

// saveDirLDAP saves dir as the LDAP provider through SaveSettings, so the sync
// password is sealed as the settings page seals it, and turns it on.
func saveDirLDAP(t *testing.T, svc *SSOService, dir *fakeDir, extra map[string]string) {
	t.Helper()
	ctx := context.Background()
	cfg := map[string]string{
		model.LDAPKeyHost: dir.host, model.LDAPKeyPort: dir.port, model.LDAPKeyBindDNTmpl: "uid=%s,ou=people,dc=test",
	}
	for k, v := range extra {
		cfg[k] = v
	}
	if err := svc.SaveSettings(ctx, "ldap", cfg); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if err := svc.SetEnabled(ctx, "ldap", true); err != nil {
		t.Fatal(err)
	}
}

var adminsMap = map[string]string{model.LDAPKeyGroupMap: "superadmin: " + testAdminsDN + "\nuser: " + testStaffDN}

func withSync(m map[string]string) map[string]string {
	out := map[string]string{model.LDAPKeySyncBindDN: testSyncDN, model.LDAPKeySyncPassword: testSyncPW}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func isSuperadmin(t *testing.T, db *sql.DB, userID int64) bool {
	t.Helper()
	var v bool
	if err := db.QueryRow(`SELECT is_superadmin FROM users WHERE id = $1`, userID).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func setSuperadmin(t *testing.T, db *sql.DB, userID int64, v bool) {
	t.Helper()
	testutil.Exec(t, db, `UPDATE users SET is_superadmin = $2 WHERE id = $1`, userID, v)
}

func auditCount(t *testing.T, db *sql.DB, action string, userID int64) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND ($2 = 0 OR target_id = $2)`, action, userID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func signIn(t *testing.T, svc *SSOService, name, pw string) *model.User {
	t.Helper()
	u, token, err := svc.AuthenticateLDAP(context.Background(), name, pw)
	if err != nil || token == "" {
		t.Fatalf("sign in %s: %v", name, err)
	}
	return u
}

func TestLDAPGroups_SignInPromotesAndDemotes(t *testing.T) {
	svc, db, dir := newGroupTestService(t)
	testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t))
	saveDirLDAP(t, svc, dir, adminsMap)

	// A directory may spell the DN differently from the settings.
	dir.add(testUserDN("ann"), "pw", "", "CN=Admins, OU=groups,DC=test")
	u := signIn(t, svc, "ann", "pw")
	if !u.IsSuperadmin || !isSuperadmin(t, db, u.ID) {
		t.Fatal("member of the superadmin group was not promoted")
	}
	if n := auditCount(t, db, model.AuditActionLDAPRolePromote, u.ID); n != 1 {
		t.Errorf("promotions audited: %d, want 1", n)
	}

	dir.add(testUserDN("ann"), "pw", "", testStaffDN)
	u = signIn(t, svc, "ann", "pw")
	if u.IsSuperadmin || isSuperadmin(t, db, u.ID) {
		t.Fatal("non-member stayed superadmin")
	}
	if n := auditCount(t, db, model.AuditActionLDAPRoleDemote, u.ID); n != 1 {
		t.Errorf("demotions audited: %d, want 1", n)
	}

	// Signing in again with the same groups changes and audits nothing.
	signIn(t, svc, "ann", "pw")
	if n := auditCount(t, db, model.AuditActionLDAPRoleDemote, u.ID); n != 1 {
		t.Errorf("demotions audited after a no-op sign-in: %d, want 1", n)
	}
	// With no sync account the user's own bind reads its groups.
	binds, searches := dir.seen()
	if slices.Contains(binds, testSyncDN) || !slices.Contains(searches, testUserDN("ann")) {
		t.Errorf("binds %v, searches %v", binds, searches)
	}
}

func TestLDAPGroups_SignInKeepsTheLastActiveSuperadmin(t *testing.T) {
	svc, db, dir := newGroupTestService(t)
	saveDirLDAP(t, svc, dir, nil)
	dir.add(testUserDN("root"), "pw", "")
	u := signIn(t, svc, "root", "pw")
	setSuperadmin(t, db, u.ID, true)

	saveDirLDAP(t, svc, dir, adminsMap)
	if u := signIn(t, svc, "root", "pw"); !u.IsSuperadmin || !isSuperadmin(t, db, u.ID) {
		t.Error("the last active superadmin was demoted")
	}
	if n := auditCount(t, db, model.AuditActionLDAPRoleDemote, 0); n != 0 {
		t.Errorf("%d demotions audited", n)
	}
}

func TestLDAPGroups_FailedLookupChangesNothing(t *testing.T) {
	svc, db, dir := newGroupTestService(t)
	testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t))
	saveDirLDAP(t, svc, dir, adminsMap)
	dir.add(testUserDN("ann"), "pw", "")
	u := signIn(t, svc, "ann", "pw")
	setSuperadmin(t, db, u.ID, true)

	dir.setSearchCode(50) // insufficientAccessRights
	if u := signIn(t, svc, "ann", "pw"); !u.IsSuperadmin || !isSuperadmin(t, db, u.ID) {
		t.Error("a failed group lookup demoted the account")
	}

	// A sync account that no longer binds is a failed lookup too.
	dir.setSearchCode(0)
	saveDirLDAP(t, svc, dir, withSync(adminsMap))
	if u := signIn(t, svc, "ann", "pw"); !isSuperadmin(t, db, u.ID) {
		t.Error("a sync account that can't bind demoted the account")
	}
}

func TestLDAPGroups_ReadsAsTheSyncAccountWhenSaved(t *testing.T) {
	svc, _, dir := newGroupTestService(t)
	dir.add(testSyncDN, testSyncPW, "")
	dir.add(testUserDN("ann"), "pw", "", testAdminsDN)
	saveDirLDAP(t, svc, dir, withSync(adminsMap))
	if u := signIn(t, svc, "ann", "pw"); !u.IsSuperadmin {
		t.Error("not promoted")
	}
	if binds, _ := dir.seen(); !slices.Equal(binds, []string{testUserDN("ann"), testSyncDN}) {
		t.Errorf("binds %v", binds)
	}
}

func TestLDAPGroups_NoMapLeavesRolesAlone(t *testing.T) {
	svc, db, dir := newGroupTestService(t)
	testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t))
	saveDirLDAP(t, svc, dir, nil)
	dir.add(testUserDN("ann"), "pw", "")
	u := signIn(t, svc, "ann", "pw")
	setSuperadmin(t, db, u.ID, true)
	if u := signIn(t, svc, "ann", "pw"); !u.IsSuperadmin {
		t.Error("demoted with no group mapping")
	}
	if _, searches := dir.seen(); len(searches) != 0 {
		t.Errorf("searched %v with no group mapping", searches)
	}
}

// provision signs each name in with no mapping saved, so roles start as set.
func provision(t *testing.T, svc *SSOService, dir *fakeDir, names ...string) map[string]int64 {
	t.Helper()
	saveDirLDAP(t, svc, dir, nil)
	ids := map[string]int64{}
	for _, n := range names {
		dir.add(testUserDN(n), "pw", "")
		ids[n] = signIn(t, svc, n, "pw").ID
	}
	return ids
}

func TestLDAPSync_FollowsTheDirectory(t *testing.T) {
	svc, db, dir := newGroupTestService(t)
	testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t))
	ids := provision(t, svc, dir, "ann", "bob", "carol", "dave", "erin")
	for _, n := range []string{"bob", "carol", "dave", "erin"} {
		setSuperadmin(t, db, ids[n], true)
	}
	dir.add(testSyncDN, testSyncPW, "")
	dir.add(testUserDN("ann"), "pw", "", testAdminsDN)
	dir.add(testUserDN("bob"), "pw", "", testStaffDN)
	dir.remove(testUserDN("carol"))
	dir.add(testUserDN("dave"), "pw", "514", testAdminsDN) // 512 normal account + 2 disabled
	dir.add(testUserDN("erin"), "pw", "512", testAdminsDN)
	saveDirLDAP(t, svc, dir, withSync(adminsMap))

	report, err := svc.SyncLDAPRoles(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if report != (LDAPSyncReport{Checked: 5, Promoted: 1, Demoted: 3}) {
		t.Errorf("report %+v", report)
	}
	want := map[string]bool{"ann": true, "bob": false, "carol": false, "dave": false, "erin": true}
	for n, w := range want {
		if got := isSuperadmin(t, db, ids[n]); got != w {
			t.Errorf("%s superadmin = %v, want %v", n, got, w)
		}
	}
	var reasons []string
	rows, err := db.Query(`SELECT target_name || ':' || (metadata->>'reason') FROM audit_log WHERE action = $1 ORDER BY target_name`, model.AuditActionLDAPRoleDemote)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			t.Fatal(err)
		}
		reasons = append(reasons, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(reasons, []string{"bob:groups", "carol:not_found", "dave:disabled"}) {
		t.Errorf("audited demotions %v", reasons)
	}
	var stillActive bool
	if err := db.QueryRow(`SELECT suspended_at IS NULL FROM users WHERE id = $1`, ids["carol"]).Scan(&stillActive); err != nil || !stillActive {
		t.Errorf("a user missing from the Directory was suspended (err %v)", err)
	}
}

func TestLDAPSync_ErrorsChangeNothing(t *testing.T) {
	svc, db, dir := newGroupTestService(t)
	testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t))
	ids := provision(t, svc, dir, "ann", "bob")
	setSuperadmin(t, db, ids["ann"], true)
	dir.add(testSyncDN, testSyncPW, "")
	dir.add(testUserDN("ann"), "pw", "", testAdminsDN)
	dir.add(testUserDN("bob"), "pw", "", testAdminsDN)
	saveDirLDAP(t, svc, dir, withSync(adminsMap))

	dir.setSearchCode(80) // other
	if _, err := svc.SyncLDAPRoles(context.Background()); err == nil {
		t.Fatal("a server error was not reported")
	}
	if !isSuperadmin(t, db, ids["ann"]) || isSuperadmin(t, db, ids["bob"]) {
		t.Error("a failed sync changed roles")
	}

	dir.setSearchCode(0)
	dir.add(testSyncDN, "rotated", "")
	if _, err := svc.SyncLDAPRoles(context.Background()); err == nil || !strings.Contains(err.Error(), "sync account") {
		t.Fatalf("bind failure: got %v", err)
	}
	if !isSuperadmin(t, db, ids["ann"]) || isSuperadmin(t, db, ids["bob"]) {
		t.Error("a sync whose bind failed changed roles")
	}
}

// OpenLDAP answers noSuchObject for an entry the sync account may not see, so
// a sync account that can't see the superadmin group must not demote anyone.
func TestLDAPSync_StopsWhenTheSuperadminGroupIsInvisible(t *testing.T) {
	svc, db, dir := newGroupTestService(t)
	testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t))
	ids := provision(t, svc, dir, "ann", "bob")
	setSuperadmin(t, db, ids["bob"], true)
	dir.add(testSyncDN, testSyncPW, "")
	dir.add(testUserDN("ann"), "pw", "", testAdminsDN)
	dir.remove(testUserDN("bob"))
	dir.remove(testAdminsDN)
	saveDirLDAP(t, svc, dir, withSync(adminsMap))

	if _, err := svc.SyncLDAPRoles(context.Background()); err == nil || !strings.Contains(err.Error(), "can't read group") {
		t.Fatalf("got %v", err)
	}
	if !isSuperadmin(t, db, ids["bob"]) {
		t.Error("an unreadable group still let sync demote")
	}
}

func TestLDAPSync_RetriesAFailedRunSooner(t *testing.T) {
	svc, db, dir := newGroupTestService(t)
	testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t))
	provision(t, svc, dir, "ann")
	dir.add(testSyncDN, "rotated", "")
	saveDirLDAP(t, svc, dir, withSync(map[string]string{model.LDAPKeyGroupMap: adminsMap[model.LDAPKeyGroupMap], model.LDAPKeySyncInterval: "60"}))
	now := time.Now()
	svc.now = func() time.Time { return now }
	var last time.Time
	svc.syncLDAPIfDue(context.Background(), &last)
	if want := now.Add(ldapSyncRetry - time.Hour); !last.Equal(want) {
		t.Errorf("after a failed run last = %v, want %v", last, want)
	}
}

func TestLDAPSync_AbandonsARunThatDemotesEveryLDAPSuperadmin(t *testing.T) {
	svc, db, dir := newGroupTestService(t)
	testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t))
	ids := provision(t, svc, dir, "ann", "bob", "carol")
	setSuperadmin(t, db, ids["ann"], true)
	setSuperadmin(t, db, ids["bob"], true)
	dir.add(testSyncDN, testSyncPW, "")
	dir.add(testUserDN("carol"), "pw", "", testAdminsDN)
	// The admins group was renamed in the Directory: nobody is in the mapped one.
	saveDirLDAP(t, svc, dir, withSync(adminsMap))

	if _, err := svc.SyncLDAPRoles(context.Background()); !errors.Is(err, ErrLDAPSyncAbandoned) {
		t.Fatalf("got %v, want ErrLDAPSyncAbandoned", err)
	}
	if !isSuperadmin(t, db, ids["ann"]) || !isSuperadmin(t, db, ids["bob"]) || isSuperadmin(t, db, ids["carol"]) {
		t.Error("an abandoned sync changed roles")
	}
	if n := auditCount(t, db, model.AuditActionLDAPSyncAbandon, 0); n != 1 {
		t.Errorf("abandonments audited: %d", n)
	}

	// One superadmin left in the group is enough to go ahead.
	dir.add(testUserDN("ann"), "pw", "", testAdminsDN)
	if _, err := svc.SyncLDAPRoles(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !isSuperadmin(t, db, ids["ann"]) || isSuperadmin(t, db, ids["bob"]) || !isSuperadmin(t, db, ids["carol"]) {
		t.Error("roles after a sync that keeps one superadmin")
	}
}

func TestLDAPSync_NeedsMapAndSyncAccount(t *testing.T) {
	svc, db, dir := newGroupTestService(t)
	testutil.SeedSuperadmin(t, db, testutil.UniqueSuffix(t))
	ids := provision(t, svc, dir, "ann")
	setSuperadmin(t, db, ids["ann"], true)
	saveDirLDAP(t, svc, dir, adminsMap)
	if report, err := svc.SyncLDAPRoles(context.Background()); err != nil || report.Checked != 0 {
		t.Errorf("without a sync account: %+v, %v", report, err)
	}
	if !isSuperadmin(t, db, ids["ann"]) {
		t.Error("demoted without a sync account")
	}
}

func TestLDAPSettings_SyncPasswordIsSealed(t *testing.T) {
	svc, db, dir := newGroupTestService(t)
	ctx := context.Background()
	saveDirLDAP(t, svc, dir, withSync(nil))
	cfg, _ := svc.GetConfig(ctx, "ldap")
	sealed := cfg.Config[model.LDAPKeySyncPassword]
	var raw string
	if err := db.QueryRow(`SELECT config::text FROM sso_configs WHERE provider = 'ldap'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if sealed == "" || strings.Contains(raw, testSyncPW) {
		t.Fatalf("stored config %s", raw)
	}
	if pw, err := svc.openLDAPSyncPassword(cfg.Config); err != nil || pw != testSyncPW {
		t.Fatalf("opened %q, %v", pw, err)
	}

	base := map[string]string{
		model.LDAPKeyHost: dir.host, model.LDAPKeyPort: dir.port, model.LDAPKeyBindDNTmpl: "uid=%s,ou=people,dc=test",
		model.LDAPKeySyncBindDN: testSyncDN,
	}
	with := func(kv ...string) map[string]string {
		out := map[string]string{}
		for k, v := range base {
			out[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			out[kv[i]] = kv[i+1]
		}
		return out
	}

	// Blank keeps it.
	if err := svc.SaveSettings(ctx, "ldap", with()); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := svc.GetConfig(ctx, "ldap"); cfg.Config[model.LDAPKeySyncPassword] != sealed {
		t.Error("a blank password field replaced the saved one")
	}

	for _, tc := range []struct {
		name string
		cfg  map[string]string
	}{
		{"host changed", with(model.LDAPKeyHost, "localhost")},
		{"port changed", with(model.LDAPKeyPort, "1")},
		{"TLS changed", with(model.LDAPKeyUseTLS, "true")},
		{"interval under the minimum", with(model.LDAPKeyGroupMap, "superadmin: "+testAdminsDN, model.LDAPKeySyncInterval, "4")},
		{"interval not a number", with(model.LDAPKeySyncInterval, "often")},
		{"interval without a map", with(model.LDAPKeySyncInterval, "5")},
		{"password without a DN", with(model.LDAPKeySyncBindDN, "", model.LDAPKeySyncPassword, "x")},
		{"bad map line", with(model.LDAPKeyGroupMap, "admin: "+testAdminsDN)},
		{"map line with no DN", with(model.LDAPKeyGroupMap, "superadmin:")},
		{"same group twice", with(model.LDAPKeyGroupMap, "superadmin: "+testAdminsDN+"\nuser: CN=admins,ou=groups,dc=test")},
		{"map with a UPN template", with(model.LDAPKeyGroupMap, "superadmin: "+testAdminsDN, model.LDAPKeyBindDNTmpl, "%s@corp.test")},
	} {
		var se *SSOSettingError
		if err := svc.SaveSettings(ctx, "ldap", tc.cfg); !errors.As(err, &se) || !errors.Is(err, ErrSSOInvalidSetting) {
			t.Errorf("%s: got %v, want an SSOSettingError", tc.name, err)
		}
	}
	if cfg, _ := svc.GetConfig(ctx, "ldap"); cfg.Config[model.LDAPKeySyncPassword] != sealed || cfg.Config[model.LDAPKeyHost] != dir.host {
		t.Error("a refused save changed the settings")
	}

	if err := svc.SaveSettings(ctx, "ldap", with(model.LDAPKeyGroupMap, "  SuperAdmin :  "+testAdminsDN+"  \n\n", model.LDAPKeySyncInterval, "15")); err != nil {
		t.Fatal(err)
	}
	cfg, _ = svc.GetConfig(ctx, "ldap")
	if cfg.Config[model.LDAPKeyGroupMap] != "superadmin: "+testAdminsDN || cfg.Config[model.LDAPKeySyncInterval] != "15" {
		t.Errorf("stored %q, %q", cfg.Config[model.LDAPKeyGroupMap], cfg.Config[model.LDAPKeySyncInterval])
	}

	// A new password at a new host is fine; clearing the DN drops the password.
	if err := svc.SaveSettings(ctx, "ldap", with(model.LDAPKeyHost, "localhost", model.LDAPKeySyncPassword, "new")); err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveSettings(ctx, "ldap", with(model.LDAPKeyHost, "localhost", model.LDAPKeySyncBindDN, "")); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := svc.GetConfig(ctx, "ldap"); cfg.Config[model.LDAPKeySyncPassword] != "" {
		t.Error("clearing the sync DN kept the password")
	}
}

func TestLDAPSettings_SyncPasswordNeedsSecretKey(t *testing.T) {
	svc, _ := newSSOTestService(t)
	err := svc.SaveSettings(context.Background(), "ldap", withSync(map[string]string{model.LDAPKeyHost: "h", model.LDAPKeyBindDNTmpl: "uid=%s"}))
	var se *SSOSettingError
	if !errors.As(err, &se) || !strings.Contains(se.Message, "security.secret_key") {
		t.Errorf("got %v", err)
	}
}

func TestNormalizeLDAPDN(t *testing.T) {
	for _, tc := range []struct{ a, b string }{
		{"cn=Admins,ou=Groups,dc=Test", "CN=admins, OU=groups , DC=test"},
		{`cn=a\,b,dc=x`, `CN=A\,B,DC=X`},
	} {
		if normalizeLDAPDN(tc.a) != normalizeLDAPDN(tc.b) {
			t.Errorf("%q and %q differ: %q, %q", tc.a, tc.b, normalizeLDAPDN(tc.a), normalizeLDAPDN(tc.b))
		}
	}
	if normalizeLDAPDN(`cn=a\,b,dc=x`) == normalizeLDAPDN(`cn=a,b,dc=x`) {
		t.Error("an escaped comma matched a separator")
	}
}

func TestBerIntegerBytes(t *testing.T) {
	for n, want := range map[int][]byte{0: {0}, 127: {0x7f}, 128: {0, 0x80}, 255: {0, 0xff}, 256: {1, 0}, 40000: {0, 0x9c, 0x40}} {
		if got := berIntegerBytes(n); !slices.Equal(got, want) {
			t.Errorf("%d: % x, want % x", n, got, want)
		}
		if back, err := berInt(berIntegerBytes(n)); err != nil || back != n {
			t.Errorf("%d round-trips to %d, %v", n, back, err)
		}
	}
}

// A hostile directory controls these bytes; truncation must be an error, not a panic.
func TestParseLDAPSearchEntry_TruncatedInputNeverPanics(t *testing.T) {
	vals := append(berEncodeOctetString(testAdminsDN), berEncodeOctetString(testStaffDN)...)
	body := append(berEncodeOctetString("uid=a"), berWrap(0x30, berWrap(0x30, append(berEncodeOctetString("memberOf"), berWrap(0x31, vals)...)))...)
	entry, err := parseLDAPSearchEntry(body)
	if err != nil || !slices.Equal(entry["memberof"], []string{testAdminsDN, testStaffDN}) {
		t.Fatalf("got %v, %v", entry, err)
	}
	msg := ldapReply(300, 0x64, body)
	for n := range len(msg) {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("panic on %d-byte prefix: %v", n, r)
				}
			}()
			if _, _, b, err := parseLDAPMessage(msg[:n]); err == nil {
				_, _ = parseLDAPSearchEntry(b)
			}
		}()
	}
}
