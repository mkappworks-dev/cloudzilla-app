package db_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const forgetActionsBotMigration = `DELETE FROM schema_migrations WHERE version = '186_actions_bot_user'`

func TestActionsBotMigration_SeedsAUserThatCannotSignInOrBeDeleted(t *testing.T) {
	conn := testutil.OpenFreshTestDB(t)

	var username, passwordHash, oauthProvider string
	var ssoProvider *string
	var emailNotifications, superadmin, verified bool
	if err := conn.QueryRow(
		`SELECT username, password_hash, oauth_provider, sso_provider, email_notifications, is_superadmin, email_verified_at IS NOT NULL
		 FROM users WHERE id = actions_bot_user_id()`,
	).Scan(&username, &passwordHash, &oauthProvider, &ssoProvider, &emailNotifications, &superadmin, &verified); err != nil {
		t.Fatalf("load the bot: %v", err)
	}
	if username != "cloudzilla-actions" {
		t.Errorf("username = %q", username)
	}
	if passwordHash != "" || oauthProvider != "" || ssoProvider != nil || superadmin || verified || emailNotifications {
		t.Errorf("password %q, oauth %q, sso %v, superadmin %v, verified %v, email %v",
			passwordHash, oauthProvider, ssoProvider, superadmin, verified, emailNotifications)
	}
	if _, err := conn.Exec(`DELETE FROM users WHERE id = actions_bot_user_id()`); err == nil {
		t.Error("the bot was deleted")
	}
}

func TestActionsBotMigration_TakesAFreeNameAndRunsTwice(t *testing.T) {
	conn := testutil.OpenFreshTestDB(t)
	testutil.Exec(t, conn, `DROP TRIGGER users_keep_actions_bot ON users`)
	testutil.Exec(t, conn, `DELETE FROM users WHERE id = actions_bot_user_id()`)
	testutil.Exec(t, conn, `DROP FUNCTION actions_bot_user_id()`)
	testutil.Exec(t, conn, `INSERT INTO users (username, email, password_hash) VALUES ('Cloudzilla-Actions', 'held@test.invalid', 'x')`)

	for range 2 {
		testutil.Exec(t, conn, forgetActionsBotMigration)
		if err := db.Migrate(conn); err != nil {
			t.Fatalf("migrate: %v", err)
		}
		var username string
		if err := conn.QueryRow(`SELECT username FROM users WHERE id = actions_bot_user_id()`).Scan(&username); err != nil || username != "cloudzilla-actions2" {
			t.Fatalf("bot = %q, %v; want cloudzilla-actions2", username, err)
		}
	}
}
