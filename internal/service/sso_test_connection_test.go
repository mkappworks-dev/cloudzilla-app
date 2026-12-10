package service

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func checkTexts(checks []model.SSOCheck) string {
	var b strings.Builder
	for _, c := range checks {
		mark := "FAIL "
		if c.OK {
			mark = "ok   "
		}
		b.WriteString(mark + c.Text + "\n")
	}
	return b.String()
}

func hasCheck(checks []model.SSOCheck, ok bool, text string) bool {
	return slices.ContainsFunc(checks, func(c model.SSOCheck) bool { return c.OK == ok && strings.Contains(c.Text, text) })
}

func TestTestLDAP_SavedPasswordGoesOnlyWhereItWasSaved(t *testing.T) {
	svc, _, dir := newGroupTestService(t)
	ctx := context.Background()
	dir.add(testSyncDN, testSyncPW, "")
	dir.add(testUserDN("ann"), "pw", "", testAdminsDN)
	saveDirLDAP(t, svc, dir, withSync(adminsMap))

	form := func(host, port string) map[string]string {
		return map[string]string{
			model.LDAPKeyHost: host, model.LDAPKeyPort: port, model.LDAPKeyBindDNTmpl: "uid=%s,ou=people,dc=test",
			model.LDAPKeyGroupMap: adminsMap[model.LDAPKeyGroupMap], model.LDAPKeySyncBindDN: testSyncDN,
		}
	}

	checks := svc.TestLDAP(ctx, LDAPTest{Config: form(dir.host, dir.port), Username: "ann", Password: "pw"})
	if !hasCheck(checks, true, "Bound as sync account") || !hasCheck(checks, true, "would be a superadmin") {
		t.Errorf("same endpoint:\n%s", checkTexts(checks))
	}

	other := newFakeDir(t)
	other.add(testSyncDN, testSyncPW, "")
	for _, cfg := range []map[string]string{
		form(other.host, other.port),
		form("localhost", dir.port),
		func() map[string]string { c := form(dir.host, dir.port); c[model.LDAPKeyUseTLS] = "true"; return c }(),
	} {
		checks := svc.TestLDAP(ctx, LDAPTest{Config: cfg})
		if !hasCheck(checks, false, "saved sync password was not sent") {
			t.Errorf("%s:%s tls=%s:\n%s", cfg[model.LDAPKeyHost], cfg[model.LDAPKeyPort], cfg[model.LDAPKeyUseTLS], checkTexts(checks))
		}
	}
	if binds, _ := other.seen(); len(binds) != 0 {
		t.Errorf("the other server received binds %v", binds)
	}

	// A typed password goes wherever the form says, and nothing is saved.
	cfg := form(other.host, other.port)
	cfg[model.LDAPKeySyncPassword] = testSyncPW
	if checks := svc.TestLDAP(ctx, LDAPTest{Config: cfg}); !hasCheck(checks, true, "Bound as sync account") {
		t.Errorf("typed password:\n%s", checkTexts(checks))
	}
	if saved, _ := svc.GetConfig(ctx, "ldap"); saved.Config[model.LDAPKeyPort] != dir.port {
		t.Error("a test changed the saved settings")
	}
}

func TestTestLDAP_Failures(t *testing.T) {
	svc, _, dir := newGroupTestService(t)
	ctx := context.Background()
	dir.add(testUserDN("ann"), "pw", "", testStaffDN)
	cfg := map[string]string{
		model.LDAPKeyHost: dir.host, model.LDAPKeyPort: dir.port, model.LDAPKeyBindDNTmpl: "uid=%s,ou=people,dc=test",
		model.LDAPKeyGroupMap: adminsMap[model.LDAPKeyGroupMap],
	}
	if checks := svc.TestLDAP(ctx, LDAPTest{Config: cfg, Username: "ann", Password: "pw"}); !hasCheck(checks, true, "so would be a user") {
		t.Errorf("non-member:\n%s", checkTexts(checks))
	}
	if checks := svc.TestLDAP(ctx, LDAPTest{Config: cfg, Username: "ann", Password: "bad"}); !hasCheck(checks, false, "did not sign in") {
		t.Errorf("wrong password:\n%s", checkTexts(checks))
	}
	closed := map[string]string{model.LDAPKeyHost: "127.0.0.1", model.LDAPKeyPort: "1"}
	if checks := svc.TestLDAP(ctx, LDAPTest{Config: closed}); !hasCheck(checks, false, "Could not connect") {
		t.Errorf("closed port:\n%s", checkTexts(checks))
	}
}

func idpMetadataXML(certDER []byte, ssoURL string) string {
	return `<?xml version="1.0"?>
<md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" xmlns:ds="http://www.w3.org/2000/09/xmldsig#" entityID="https://idp.test.invalid">
  <md:IDPSSODescriptor protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">
    <md:KeyDescriptor use="encryption"><ds:KeyInfo><ds:X509Data><ds:X509Certificate>AAAA</ds:X509Certificate></ds:X509Data></ds:KeyInfo></md:KeyDescriptor>
    <md:KeyDescriptor use="signing"><ds:KeyInfo><ds:X509Data><ds:X509Certificate>
` + base64.StdEncoding.EncodeToString(certDER) + `
    </ds:X509Certificate></ds:X509Data></ds:KeyInfo></md:KeyDescriptor>
    <md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="https://idp.test.invalid/post"/>
    <md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="` + ssoURL + `"/>
  </md:IDPSSODescriptor>
</md:EntityDescriptor>`
}

func TestTestSAML(t *testing.T) {
	signer := idpSigner()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(idpMetadataXML(signer.certDER, "https://idp.test.invalid/sso")))
	}))
	t.Cleanup(srv.Close)
	cfg := map[string]string{
		model.SAMLKeyEntityID: "cz", model.SAMLKeySSOURL: "https://idp.test.invalid/sso",
		model.SAMLKeyACSURL: "https://cz.test.invalid/auth/saml/callback", model.SAMLKeyCert: base64.StdEncoding.EncodeToString(signer.certDER),
	}
	ctx := context.Background()

	svc := &SSOService{}
	checks := svc.TestSAML(ctx, cfg, "")
	if len(checks) != 4 || slices.ContainsFunc(checks, func(c model.SSOCheck) bool { return !c.OK }) {
		t.Errorf("valid settings:\n%s", checkTexts(checks))
	}

	// The test server is on loopback, which repository import refuses by default.
	checks = svc.TestSAML(ctx, cfg, srv.URL+"/metadata")
	if !hasCheck(checks, false, "private network address") {
		t.Errorf("loopback metadata URL:\n%s", checkTexts(checks))
	}

	svc.importCfg = config.ImportConfig{AllowLocalNetworks: true}
	checks = svc.TestSAML(ctx, cfg, srv.URL+"/metadata")
	if !hasCheck(checks, true, "matches the metadata's signing certificate") || !hasCheck(checks, true, "IdP SSO URL matches") {
		t.Errorf("matching metadata:\n%s", checkTexts(checks))
	}

	other := otherSigner()
	cfg[model.SAMLKeyCert] = base64.StdEncoding.EncodeToString(other.certDER)
	cfg[model.SAMLKeySSOURL] = "https://idp.test.invalid/elsewhere"
	checks = svc.TestSAML(ctx, cfg, srv.URL+"/metadata")
	if !hasCheck(checks, false, "differs from the signing certificate") || !hasCheck(checks, false, "HTTP-Redirect SSO URL is https://idp.test.invalid/sso") {
		t.Errorf("mismatched metadata:\n%s", checkTexts(checks))
	}

	checks = svc.TestSAML(ctx, map[string]string{model.SAMLKeySSOURL: "/relative", model.SAMLKeyCert: "bm90IGEgY2VydA=="}, "file:///etc/passwd")
	for _, want := range []string{"Entity ID", "IdP SSO URL must be", "ACS URL must be", "does not parse", "absolute http or https"} {
		if !hasCheck(checks, false, want) {
			t.Errorf("want a failed %q check:\n%s", want, checkTexts(checks))
		}
	}
}

func TestFetchSAMLMetadata_CapsTheBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", samlMetadataMaxBytes+1)))
	}))
	t.Cleanup(srv.Close)
	svc := &SSOService{importCfg: config.ImportConfig{AllowLocalNetworks: true}}
	if _, err := svc.fetchSAMLMetadata(context.Background(), srv.URL); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("got %v", err)
	}
}
