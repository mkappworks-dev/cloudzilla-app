package router_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type idpKey struct {
	key *rsa.PrivateKey
	der []byte
}

func (k idpKey) GetKeyPair() (*rsa.PrivateKey, []byte, error) { return k.key, k.der, nil }

func newIdPKey(t *testing.T) (idpKey, string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "idp"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return idpKey{key, der}, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// unsolicitedResponse is a signed response that answers no AuthnRequest, as an
// IdP dashboard sends.
func unsolicitedResponse(t *testing.T, k idpKey, nameID string) string {
	t.Helper()
	now := time.Now().UTC()
	a := fmt.Sprintf(`<saml:Assertion xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion" ID="_%s" Version="2.0" IssueInstant="%s">`+
		`<saml:Issuer>https://idp.invalid</saml:Issuer><saml:Subject><saml:NameID>%s</saml:NameID>`+
		`<saml:SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer"><saml:SubjectConfirmationData Recipient="%s" NotOnOrAfter="%s"/></saml:SubjectConfirmation></saml:Subject>`+
		`<saml:Conditions NotBefore="%s" NotOnOrAfter="%s"><saml:AudienceRestriction><saml:Audience>%s</saml:Audience></saml:AudienceRestriction></saml:Conditions>`+
		`<saml:AttributeStatement><saml:Attribute Name="uid"><saml:AttributeValue>%s</saml:AttributeValue></saml:Attribute></saml:AttributeStatement></saml:Assertion>`,
		nameID, now.Format(time.RFC3339), nameID, readySAML[model.SAMLKeyACSURL], now.Add(5*time.Minute).Format(time.RFC3339),
		now.Add(-time.Minute).Format(time.RFC3339), now.Add(5*time.Minute).Format(time.RFC3339), readySAML[model.SAMLKeyEntityID], nameID)
	doc := etree.NewDocument()
	if err := doc.ReadFromString(a); err != nil {
		t.Fatal(err)
	}
	ctx := dsig.NewDefaultSigningContext(k)
	ctx.Canonicalizer = dsig.MakeC14N10ExclusiveCanonicalizerWithPrefixList("")
	signed, err := ctx.SignEnveloped(doc.Root())
	if err != nil {
		t.Fatal(err)
	}
	root := etree.NewElement("samlp:Response")
	root.CreateAttr("xmlns:samlp", "urn:oasis:names:tc:SAML:2.0:protocol")
	root.CreateAttr("ID", "_resp")
	root.CreateAttr("Version", "2.0")
	root.CreateElement("samlp:Status").CreateElement("samlp:StatusCode").CreateAttr("Value", "urn:oasis:names:tc:SAML:2.0:status:Success")
	root.AddChild(signed)
	out := etree.NewDocument()
	out.SetRoot(root)
	s, err := out.WriteToString()
	if err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString([]byte(s))
}

func TestSAMLCallback_IdPInitiated(t *testing.T) {
	e := newSSOEnv(t)
	k, certPEM := newIdPKey(t)
	cfg := map[string]string{model.SAMLKeyCert: certPEM}
	for key, v := range readySAML {
		if key != model.SAMLKeyCert {
			cfg[key] = v
		}
	}
	post := func(form url.Values) *http.Response {
		return e.send(browserRequest("POST", "/auth/saml/callback", "", form), false).Result()
	}

	e.setConfig(t, "saml", cfg, true)
	rr := post(url.Values{"SAMLResponse": {unsolicitedResponse(t, k, "idp1_"+testutil.UniqueSuffix(t))}})
	if rr.StatusCode != http.StatusOK || hasCookie(rr, "cz_token") {
		t.Errorf("unsolicited response with IdP-initiated sign-in off: %d, session = %v", rr.StatusCode, hasCookie(rr, "cz_token"))
	}

	cfg[model.SAMLKeyAllowIdPInitiated] = "true"
	e.setConfig(t, "saml", cfg, true)
	for _, relay := range []string{"https://evil.invalid/", "//evil.invalid/x", "/\\evil.invalid", ""} {
		rr = post(url.Values{"SAMLResponse": {unsolicitedResponse(t, k, "idp2_"+testutil.UniqueSuffix(t))}, "RelayState": {relay}})
		if rr.StatusCode != http.StatusSeeOther || !hasCookie(rr, "cz_token") || rr.Header.Get("Location") != "/" {
			t.Errorf("RelayState %q: %d to %q, session = %v; want a session and /", relay, rr.StatusCode, rr.Header.Get("Location"), hasCookie(rr, "cz_token"))
		}
	}
	rr = post(url.Values{"SAMLResponse": {unsolicitedResponse(t, k, "idp3_"+testutil.UniqueSuffix(t))}, "RelayState": {"/explore?tab=repos"}})
	if got := rr.Header.Get("Location"); got != "/explore?tab=repos" {
		t.Errorf("local RelayState: Location = %q", got)
	}

	// A confirmation always needs a request of ours, whatever the setting.
	rr = post(url.Values{"SAMLResponse": {unsolicitedResponse(t, k, "idp4_"+testutil.UniqueSuffix(t))}, "RelayState": {"reauth:state"}})
	if rr.StatusCode != http.StatusSeeOther || hasCookie(rr, "cz_token") || rr.Header.Get("Location") != "/auth/saml/return" {
		t.Errorf("unsolicited confirmation: %d to %q", rr.StatusCode, rr.Header.Get("Location"))
	}
}

func hasCookie(r *http.Response, name string) bool {
	for _, c := range r.Cookies() {
		if c.Name == name && c.Value != "" && c.MaxAge >= 0 {
			return true
		}
	}
	return false
}

func TestSSOSave_SAMLOptions(t *testing.T) {
	e := newSSOEnv(t)
	form := func(extra url.Values) url.Values {
		f := url.Values{
			"provider": {"saml"}, "password": {ssoAdminPassword},
			"saml_entity_id": {readySAML[model.SAMLKeyEntityID]}, "saml_sso_url": {readySAML[model.SAMLKeySSOURL]},
			"saml_acs_url": {readySAML[model.SAMLKeyACSURL]}, "saml_idp_cert": {"CERT"},
		}
		for k, v := range extra {
			f[k] = v
		}
		return f
	}

	rr := e.send(browserRequest("POST", "/admin/sso", e.adminTok(t), form(url.Values{
		"saml_nameid_format": {model.SAMLNameIDPersistent}, "saml_allow_idp_initiated": {"true"}, "saml_encryption": {model.SAMLEncryptionOff},
	})), false)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "SSO configuration saved.")
	bodyHas(t, rr, "login CSRF")
	cfg := e.config(t, "saml").Config
	if cfg[model.SAMLKeyNameIDFormat] != model.SAMLNameIDPersistent || cfg[model.SAMLKeyAllowIdPInitiated] != "true" {
		t.Errorf("stored %v", cfg)
	}

	// The test server has no security.secret_key.
	rr = e.send(browserRequest("POST", "/admin/sso", e.adminTok(t), form(url.Values{"saml_encryption": {model.SAMLEncryptionRequired}})), true)
	if got := rr.Header().Get("HX-Retarget"); got != "#sso-saml-form-error" {
		t.Errorf("HX-Retarget = %q", got)
	}
	bodyHas(t, rr, "security.secret_key")
	rr = e.send(browserRequest("POST", "/admin/sso", e.adminTok(t), form(url.Values{"saml_nameid_format": {"transient"}})), true)
	bodyHas(t, rr, "Choose a NameID format")
	if e.config(t, "saml").Config[model.SAMLKeyNameIDFormat] != model.SAMLNameIDPersistent {
		t.Error("a refused save changed the settings")
	}

	page := e.send(browserRequest("GET", "/admin/sso", e.adminTok(t), nil), false)
	bodyHas(t, page, `<option value="persistent" selected>`)
	bodyHas(t, page, `id="saml_encryption" name="saml_encryption"`)
	bodyHas(t, page, "Set <code")
}
