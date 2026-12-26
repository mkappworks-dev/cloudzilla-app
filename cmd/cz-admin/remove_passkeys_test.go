package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestRemovePasskeys(t *testing.T) {
	db := testutil.OpenTestDB(t)
	stores := store.New(db)
	suffix := testutil.UniqueSuffix(t)
	userID, _ := testutil.SeedUserWithPassword(t, db, suffix, "password1")
	username := "testpw_" + suffix
	testutil.EnableTOTP(t, db, userID)
	for _, n := range []string{"a", "b"} {
		testutil.Exec(t, db, `INSERT INTO passkeys (user_id, credential_id, public_key, aaguid, backup_eligible, backup_state, rp_id, name) VALUES ($1, $2, 'k', '', FALSE, FALSE, 'git.example.com', $3)`,
			userID, []byte(n+suffix), n)
	}
	t.Cleanup(func() {
		testutil.Exec(t, db, `DELETE FROM audit_log WHERE target_id = $1 AND action IN ($2, $3)`, userID, model.AuditActionAdminUserPasskeysRemove, model.AuditActionAdminUser2FAReset)
	})
	// Passkeys are off at this address; the way to clean up after them must not be.
	cfg := &config.Config{Server: config.ServerConfig{BaseURL: "http://192.0.2.7:8080"}}

	var out bytes.Buffer
	if err := reset2FA(t.Context(), stores, cfg, username, &out, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "2 passkeys that still work") || !strings.Contains(out.String(), "cz-admin remove-passkeys "+username) {
		t.Errorf("reset-2fa said %q", out.String())
	}

	out.Reset()
	if err := removePasskeys(t.Context(), stores, cfg, username, &out, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "Removed 2 passkeys of @"+username+".\n" {
		t.Errorf("output = %q", out.String())
	}
	var left, audited int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM passkeys WHERE user_id = $1),
		(SELECT COUNT(*) FROM audit_log WHERE target_id = $1 AND action = $2 AND actor_id IS NULL AND actor_name = 'cz-admin')`,
		userID, model.AuditActionAdminUserPasskeysRemove).Scan(&left, &audited); err != nil || left != 0 || audited != 1 {
		t.Errorf("%d passkeys left, %d audit rows, %v", left, audited, err)
	}

	out.Reset()
	if err := removePasskeys(t.Context(), stores, cfg, username, &out, &out); err != nil || !strings.Contains(out.String(), "nothing to remove") {
		t.Errorf("again: %q, %v", out.String(), err)
	}
	if err := removePasskeys(t.Context(), stores, cfg, "nobody_"+suffix, &out, &out); err == nil || !strings.Contains(err.Error(), "no user named") {
		t.Errorf("unknown user: %v", err)
	}
}
