package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func newSCIMAndSSO(t *testing.T) (*SCIMService, *SSOService, *sql.DB) {
	t.Helper()
	sso, db := newSSOTestService(t)
	saveSAML(t, sso, idpSigner(), true)
	users := store.NewUserStore(db)
	user := NewUserService(users, config.AuthConfig{JWTSecret: ssoTestJWTSecret, JWTExpiry: time.Hour})
	scim := NewSCIMService(store.NewSCIMStore(db), store.NewSSOStore(db), users, user, NewAuditService(store.NewAuditLogStore(db)), "https://cz.test.invalid")
	if err := scim.SetEnabled(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	return scim, sso, db
}

func scimProvision(t *testing.T, s *SCIMService, userName, externalID string) *SCIMUserResource {
	t.Helper()
	u, err := s.CreateUser(context.Background(), fmt.Appendf(nil, `{"userName":%q,"externalId":%q,"emails":[{"value":%q}]}`, userName, externalID, "mail-"+userName))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

var samlSignIns int

func samlSignIn(t *testing.T, sso *SSOService, nameID string) (*model.User, error) {
	t.Helper()
	samlSignIns++
	spec := validSAMLSpec(fmt.Sprintf("_scim%d", samlSignIns))
	spec.NameID = nameID
	u, _, err := callback(sso, buildSAMLResponse(t, idpSigner(), spec))
	return u, err
}

func TestSAMLSignIn_WhileSCIMIsOn(t *testing.T) {
	scim, sso, db := newSCIMAndSSO(t)
	scimProvision(t, scim, "Jo@corp.test.invalid", "ext-jo")

	for _, nameID := range []string{"Jo@corp.test.invalid", "jo@CORP.test.invalid"} {
		if u, err := samlSignIn(t, sso, nameID); err != nil || u.Username != "jo" {
			t.Errorf("sign-in as %s = %v, %v; want jo", nameID, u, err)
		}
	}
	for _, nameID := range []string{"new@corp.test.invalid", "ext-jo", "mail-Jo@corp.test.invalid"} {
		if _, err := samlSignIn(t, sso, nameID); !errors.Is(err, ErrSSONotProvisioned) {
			t.Errorf("sign-in as %s = %v, want ErrSSONotProvisioned", nameID, err)
		}
	}
	if _, _, err := sso.findOrProvisionUser(context.Background(), "ldap", "uid=li", "li", "li@corp.test.invalid", true); err != nil {
		t.Errorf("LDAP registration = %v, want it unaffected", err)
	}

	hand := testutil.SeedUser(t, db, "hand")
	testutil.Exec(t, db, `UPDATE users SET sso_provider = 'saml', sso_id = 'Al@corp.test.invalid' WHERE id = $1`, hand)
	if u, err := samlSignIn(t, sso, "Al@corp.test.invalid"); err != nil || u.ID != hand {
		t.Errorf("exact NameID of an account that isn't provisioned = %v, %v", u, err)
	}
	if _, err := samlSignIn(t, sso, "al@corp.test.invalid"); !errors.Is(err, ErrSSONotProvisioned) {
		t.Errorf("another case of it = %v, want a refusal", err)
	}
	scimProvision(t, scim, "kim@corp.test.invalid", "ext-kim")
	if _, err := samlSignIn(t, sso, "\u212aim@corp.test.invalid"); !errors.Is(err, ErrSSONotProvisioned) {
		t.Errorf("the Kelvin sign for k = %v, want a refusal", err)
	}

	if err := scim.SetEnabled(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if _, err := samlSignIn(t, sso, "new@corp.test.invalid"); err != nil {
		t.Errorf("with SCIM off = %v, want an account as before", err)
	}
}

func TestSCIM_NameIDFieldRelinksEveryoneOrNobody(t *testing.T) {
	scim, sso, db := newSCIMAndSSO(t)
	ctx := context.Background()
	// Each one's externalId is the other's userName, so a one-by-one update would hit the unique index.
	scimProvision(t, scim, "a@corp.test.invalid", "b@corp.test.invalid")
	scimProvision(t, scim, "b@corp.test.invalid", "a@corp.test.invalid")

	if err := scim.SetNameIDField(ctx, model.SCIMNameIDExternalID, model.SCIMIdentitiesSeen(nil)); err != nil {
		t.Fatal(err)
	}
	if u, err := samlSignIn(t, sso, "b@corp.test.invalid"); err != nil || u.Username != "a" {
		t.Errorf("sign-in by externalId = %v, %v; want a", u, err)
	}
	if _, err := samlSignIn(t, sso, "B@corp.test.invalid"); !errors.Is(err, ErrSSONotProvisioned) {
		t.Errorf("externalId in another case = %v, want a refusal", err)
	}
	if on, err := scim.Enabled(ctx); err != nil || !on {
		t.Errorf("enabled = %v, %v; want the switch untouched", on, err)
	}
	if err := scim.SetNameIDField(ctx, model.SCIMNameIDUserName, model.SCIMIdentitiesSeen(nil)); err != nil {
		t.Fatal(err)
	}

	links := func() (s string) {
		if err := db.QueryRow(`SELECT string_agg(username || '=' || sso_id, ',' ORDER BY username) FROM users WHERE sso_provider = 'saml'`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	c := scimProvision(t, scim, "c@corp.test.invalid", "")
	before := links()
	if err := scim.SetNameIDField(ctx, model.SCIMNameIDExternalID, model.SCIMIdentitiesSeen(nil)); !errors.Is(err, ErrSCIMNoNameID) {
		t.Errorf("with a missing externalId = %v, want ErrSCIMNoNameID", err)
	}
	hand := testutil.SeedUser(t, db, "hand")
	testutil.Exec(t, db, `UPDATE users SET sso_provider = 'saml', sso_id = 'ext-c' WHERE id = $1`, hand)
	testutil.Exec(t, db, `UPDATE scim_users SET external_id = 'ext-c' WHERE id = $1`, c.ID)
	if err := scim.SetNameIDField(ctx, model.SCIMNameIDExternalID, model.SCIMIdentitiesSeen(nil)); !errors.Is(err, ErrSCIMIdentityTaken) {
		t.Errorf("with a value another account holds = %v, want ErrSCIMIdentityTaken", err)
	}
	testutil.Exec(t, db, `UPDATE users SET sso_provider = NULL, sso_id = NULL WHERE id = $1`, hand)
	if after := links(); after != before {
		t.Errorf("a refused change moved links: %s, want %s", after, before)
	}
	if s, err := scim.Settings(ctx); err != nil || s.NameIDField != model.SCIMNameIDUserName {
		t.Errorf("field = %+v, %v; want userName still", s, err)
	}
	if err := scim.SetNameIDField(ctx, "email", model.SCIMIdentitiesSeen(nil)); !errors.Is(err, ErrSCIMInvalidField) {
		t.Errorf("unknown field = %v", err)
	}
}

func TestSCIM_DeletedPersonsIdentityOpensNothing(t *testing.T) {
	scim, sso, _ := newSCIMAndSSO(t)
	u := scimProvision(t, scim, "jo@corp.test.invalid", "ext-jo")
	if err := scim.DeleteUser(context.Background(), u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := samlSignIn(t, sso, "jo@corp.test.invalid"); !errors.Is(err, ErrSSONotProvisioned) {
		t.Errorf("sign-in after DELETE = %v, want a refusal", err)
	}
}
