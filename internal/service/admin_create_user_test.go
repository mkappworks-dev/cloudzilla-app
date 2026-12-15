package service_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var adminResetLinkRe = regexp.MustCompile(`/auth/password/reset/([A-Za-z0-9_-]+)$`)

func TestAdminUserService_CreateUser_PasswordOnlyThroughTheLink(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	svc := newAdminUserServices(t, db)
	sfx := testutil.UniqueSuffix(t)
	username, email := "made_"+sfx, "made_"+sfx+"@test.invalid"

	u, link, err := svc.AdminUser.CreateUser(ctx, username, email, "  Made Person ")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.DeleteUsers(t, db, u.ID) })
	if !u.IsInvited || u.Name != "Made Person" || u.EmailVerified() || u.IsSuperadmin {
		t.Errorf("created %+v; want invited, named, unverified, not superadmin", u)
	}
	var hash string
	if err := db.QueryRow(`SELECT password_hash FROM users WHERE id = $1`, u.ID).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$2") {
		t.Fatalf("password_hash = %q, want a bcrypt hash: an empty one means single sign-on", hash)
	}
	for _, guess := range []string{"", username, email, hash, "password"} {
		if _, _, err := svc.User.Authenticate(ctx, email, guess); err == nil {
			t.Errorf("signed in with %q before the link was used", guess)
		}
	}

	m := adminResetLinkRe.FindStringSubmatch(link)
	if m == nil {
		t.Fatalf("link = %q, want a password reset link", link)
	}
	var clear int
	if err := db.QueryRow(`SELECT COUNT(*) FROM password_reset_tokens WHERE user_id = $1 AND token_hash = $2`, u.ID, m[1]).Scan(&clear); err != nil || clear != 0 {
		t.Errorf("the link's token is stored in clear (%d rows, %v)", clear, err)
	}
	if _, issuedBy, err := svc.PasswordReset.Reset(ctx, m[1], "chosen-password", ""); err != nil || issuedBy != model.PasswordResetByAdmin {
		t.Fatalf("Reset = %q, %v", issuedBy, err)
	}
	if _, _, err := svc.User.Authenticate(ctx, email, "chosen-password"); err != nil {
		t.Errorf("the password set through the link doesn't sign in: %v", err)
	}
}

func TestUserService_CreateByAdmin_Refusals(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	users := newAdminUserServices(t, db).User
	sfx := testutil.UniqueSuffix(t)
	testutil.SeedUser(t, db, "taken_"+sfx)
	fresh := "fresh_" + sfx + "@test.invalid"

	for name, c := range map[string]struct {
		username, email string
		want            error
	}{
		"taken username":         {"testuser_taken_" + sfx, fresh, service.ErrUsernameTaken},
		"taken username, case":   {"TestUser_Taken_" + sfx, fresh, service.ErrUsernameTaken},
		"taken email, case":      {"fresh_" + sfx, strings.ToUpper("testuser_taken_" + sfx + "@test.invalid"), service.ErrEmailTaken},
		"invalid username":       {"has space", fresh, service.ErrInvalidOwnerName},
		"reserved username":      {"admin", fresh, service.ErrInvalidOwnerName},
		"invalid email":          {"fresh_" + sfx, "not an address", service.ErrInvalidEmail},
		"taken username + email": {"testuser_taken_" + sfx, "testuser_taken_" + sfx + "@test.invalid", service.ErrUsernameTaken},
	} {
		if _, err := users.CreateByAdmin(ctx, c.username, c.email, ""); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users WHERE lower(email) = lower($1) OR lower(username) = lower($2)`, fresh, "fresh_"+sfx).Scan(&n); err != nil || n != 0 {
		t.Errorf("refusals created %d users (%v)", n, err)
	}
}

func TestUserService_CreateByAdmin_MailsVerification(t *testing.T) {
	smtp, box := testutil.FakeSMTP(t)
	svc, db := newVerificationServices(t, smtp)
	ctx := context.Background()
	sfx := testutil.UniqueSuffix(t)
	email := "mailed_" + sfx + "@test.invalid"

	u, err := svc.User.CreateByAdmin(ctx, "mailed_"+sfx, email, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.DeleteUsers(t, db, u.ID) })
	if u.EmailVerified() {
		t.Error("an admin-created account starts verified")
	}
	mail := box.Next(t)
	if len(mail.To) != 1 || mail.To[0] != email {
		t.Fatalf("verification sent to %v, want %s", mail.To, email)
	}
	if state, _, err := svc.EmailVerifier.Verify(ctx, mail.VerificationToken(t)); err != nil || state != model.EmailVerificationVerified {
		t.Errorf("Verify = %q, %v; want verified", state, err)
	}
}
