package service

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beevik/etree"
	"github.com/golang-jwt/jwt/v5"
	dsig "github.com/russellhaering/goxmldsig"
	"github.com/russellhaering/goxmldsig/etreeutils"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const (
	samlSuccess = "urn:oasis:names:tc:SAML:2.0:status:Success"
	samlACS     = "https://cz.test.invalid/acs"
)

type samlSigner struct {
	key     *rsa.PrivateKey
	certPEM string
	certDER []byte
}

// GetKeyPair makes the signer a dsig.X509KeyStore; goxmldsig's MemoryX509KeyStore
// can't be built from a key the tests already hold.
func (s *samlSigner) GetKeyPair() (*rsa.PrivateKey, []byte, error) { return s.key, s.certDER, nil }

func newSAMLSigner() *samlSigner {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "idp.test.invalid"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		panic(err)
	}
	return &samlSigner{key: key, certDER: der, certPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}
}

var (
	idpSigner   = sync.OnceValue(newSAMLSigner)
	otherSigner = sync.OnceValue(newSAMLSigner)
)

type samlSpec struct {
	ID, NameID, Audience, Recipient, Status string
	NotBefore, NotOnOrAfter                 string
	InResponseTo, ConfirmUntil              string
	Attrs                                   map[string]string
	Unsigned                                bool
	NoAssertion                             bool
}

func validSAMLSpec(id string) samlSpec {
	return samlSpec{
		ID:           id,
		NameID:       "ann@idp.test",
		Audience:     "cz",
		Recipient:    samlACS,
		Status:       samlSuccess,
		NotBefore:    time.Now().UTC().Add(-time.Minute).Format(time.RFC3339),
		NotOnOrAfter: time.Now().UTC().Add(5 * time.Minute).Format(time.RFC3339),
		Attrs:        map[string]string{"email": "ann@example.test", "uid": "ann"},
		InResponseTo: requestIDFor(time.Now().Add(SAMLRequestTTL)),
		ConfirmUntil: time.Now().UTC().Add(5 * time.Minute).Format(time.RFC3339),
	}
}

func requestIDFor(expires time.Time) string {
	id, err := newSAMLRequestID(ssoTestJWTSecret, expires)
	if err != nil {
		panic(err)
	}
	return id
}

const (
	samlNS         = "urn:oasis:names:tc:SAML:2.0:assertion"
	samlProtocolNS = "urn:oasis:names:tc:SAML:2.0:protocol"
)

// samlResponseRoot declares xmlns:saml on the Response, not the Assertion, the way
// Keycloak does: exclusive C14N must pull the declaration into the signed bytes.
func samlResponseRoot(status string) *etree.Element {
	root := etree.NewElement("samlp:Response")
	root.CreateAttr("xmlns:samlp", samlProtocolNS)
	root.CreateAttr("xmlns:saml", samlNS)
	root.CreateAttr("ID", "_resp")
	root.CreateAttr("Version", "2.0")
	root.CreateElement("samlp:Status").CreateElement("samlp:StatusCode").CreateAttr("Value", status)
	return root
}

// samlAssertionElement is the unsigned assertion for s, with no namespace declaration of its own.
func samlAssertionElement(t *testing.T, s samlSpec) *etree.Element {
	t.Helper()
	var b strings.Builder
	fmt.Fprintf(&b, `<saml:Assertion ID="%s" Version="2.0" IssueInstant="2026-01-01T00:00:00Z"><saml:Issuer>https://idp.test.invalid</saml:Issuer>`, s.ID)
	b.WriteString(`<saml:Subject><saml:NameID>` + s.NameID + `</saml:NameID>`)
	if s.Recipient != "" {
		fmt.Fprintf(&b, `<saml:SubjectConfirmation Method="urn:oasis:names:tc:SAML:2.0:cm:bearer"><saml:SubjectConfirmationData Recipient="%s" InResponseTo="%s" NotOnOrAfter="%s"/></saml:SubjectConfirmation>`, s.Recipient, s.InResponseTo, s.ConfirmUntil)
	}
	b.WriteString(`</saml:Subject>`)
	fmt.Fprintf(&b, `<saml:Conditions NotBefore="%s" NotOnOrAfter="%s">`, s.NotBefore, s.NotOnOrAfter)
	if s.Audience != "" {
		b.WriteString(`<saml:AudienceRestriction><saml:Audience>` + s.Audience + `</saml:Audience></saml:AudienceRestriction>`)
	}
	b.WriteString(`</saml:Conditions>`)
	names := make([]string, 0, len(s.Attrs))
	for n := range s.Attrs {
		names = append(names, n)
	}
	sort.Strings(names)
	b.WriteString(`<saml:AttributeStatement>`)
	for _, n := range names {
		fmt.Fprintf(&b, `<saml:Attribute Name="%s"><saml:AttributeValue>%s</saml:AttributeValue></saml:Attribute>`, n, s.Attrs[n])
	}
	b.WriteString(`</saml:AttributeStatement></saml:Assertion>`)

	doc := etree.NewDocument()
	if err := doc.ReadFromString(b.String()); err != nil {
		t.Fatal(err)
	}
	return doc.Root()
}

// signSAMLElement envelops a signature in el, which must declare its own namespaces,
// with exclusive C14N. tweak adjusts the signing context, for example to pick SHA-1
// or another ID attribute.
func signSAMLElement(t *testing.T, signer *samlSigner, el *etree.Element, tweak func(*dsig.SigningContext)) *etree.Element {
	t.Helper()
	ctx := dsig.NewDefaultSigningContext(signer)
	ctx.Canonicalizer = dsig.MakeC14N10ExclusiveCanonicalizerWithPrefixList("")
	if tweak != nil {
		tweak(ctx)
	}
	signed, err := ctx.SignEnveloped(el)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}

// signSAMLAssertion signs an assertion as it will sit under the Response: the library
// canonicalizes a detached copy that carries the in-scope declarations, which are then
// dropped again so only the Response declares them, as in the Keycloak capture.
func signSAMLAssertion(t *testing.T, signer *samlSigner, a *etree.Element, tweak func(*dsig.SigningContext)) *etree.Element {
	t.Helper()
	scratch := samlResponseRoot(samlSuccess)
	scratch.AddChild(a)
	self, err := etreeutils.NSSelectOne(scratch, samlNS, "Assertion")
	if err != nil || self == nil {
		t.Fatalf("detach assertion: %v", err)
	}
	signed := signSAMLElement(t, signer, self, tweak)
	signed.Attr = slices.DeleteFunc(signed.Attr, func(at etree.Attr) bool { return at.Space == "xmlns" })
	return signed
}

func serializeSAML(t *testing.T, root *etree.Element) string {
	t.Helper()
	doc := etree.NewDocument()
	doc.SetRoot(root)
	out, err := doc.WriteToString()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// samlResponseOf serializes a Response holding children, in order.
func samlResponseOf(t *testing.T, children ...*etree.Element) string {
	t.Helper()
	root := samlResponseRoot(samlSuccess)
	for _, c := range children {
		root.AddChild(c)
	}
	return serializeSAML(t, root)
}

func buildSAMLResponse(t *testing.T, signer *samlSigner, s samlSpec) string {
	t.Helper()
	root := samlResponseRoot(s.Status)
	if !s.NoAssertion {
		a := samlAssertionElement(t, s)
		if !s.Unsigned {
			a = signSAMLAssertion(t, signer, a, nil)
		}
		root.AddChild(a)
	}
	return serializeSAML(t, root)
}

func saveSAML(t *testing.T, svc *SSOService, signer *samlSigner, enabled bool) {
	t.Helper()
	err := svc.SetConfig(context.Background(), "saml", map[string]string{
		model.SAMLKeyEntityID: "cz", model.SAMLKeySSOURL: "https://idp.test.invalid/sso",
		model.SAMLKeyACSURL: samlACS, model.SAMLKeyCert: signer.certPEM,
	}, enabled)
	if err != nil {
		t.Fatal(err)
	}
}

func callback(svc *SSOService, xml string) (*model.User, string, error) {
	return svc.HandleSAMLCallback(context.Background(), base64.StdEncoding.EncodeToString([]byte(xml)), SAMLCallback{})
}

func TestHandleSAMLCallback_ProvisionsAndIssuesAToken(t *testing.T) {
	svc, db := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)

	u, token, err := callback(svc, buildSAMLResponse(t, idpSigner(), validSAMLSpec("_ok1")))
	if err != nil {
		t.Fatal(err)
	}
	if u.Username != "ann" || u.Email != "ann@example.test" {
		t.Errorf("provisioned %q <%s>, want ann <ann@example.test>", u.Username, u.Email)
	}
	claims := jwt.MapClaims{}
	if _, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return []byte(ssoTestJWTSecret), nil }, jwt.WithValidMethods([]string{"HS256"})); err != nil {
		t.Fatalf("token does not verify: %v", err)
	}
	if claims["sub"] != float64(u.ID) || claims["username"] != "ann" {
		t.Errorf("claims = %v, want sub %d", claims, u.ID)
	}

	again, _, err := callback(svc, buildSAMLResponse(t, idpSigner(), validSAMLSpec("_ok2")))
	if err != nil || again.ID != u.ID {
		t.Errorf("returning sign-in: user %v, err %v; want user %d", again, err, u.ID)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users WHERE sso_provider = 'saml'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("saml users = %d (err %v), want 1", n, err)
	}
}

func TestHandleSAMLCallback_FallsBackToNameIDWithoutAttributes(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)
	spec := validSAMLSpec("_bare")
	spec.Attrs = nil
	spec.NameID = "  bob@idp.test  "

	u, _, err := callback(svc, buildSAMLResponse(t, idpSigner(), spec))
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "bob@idp.test" || u.Username != "bob_idp_test" {
		t.Errorf("provisioned %q <%s>", u.Username, u.Email)
	}
}

func TestHandleSAMLCallback_AcceptsFractionalSecondsAndSmallClockSkew(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)

	frac := validSAMLSpec("_frac")
	frac.NotBefore = time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano)
	frac.NotOnOrAfter = time.Now().UTC().Add(time.Minute).Format(time.RFC3339Nano)
	if _, _, err := callback(svc, buildSAMLResponse(t, idpSigner(), frac)); err != nil {
		t.Errorf("fractional seconds: %v", err)
	}

	skew := validSAMLSpec("_skew")
	skew.NotOnOrAfter = time.Now().UTC().Add(-10 * time.Second).Format(time.RFC3339)
	if _, _, err := callback(svc, buildSAMLResponse(t, idpSigner(), skew)); err != nil {
		t.Errorf("expired 10s ago, inside the 30s allowance: %v", err)
	}
}

func TestHandleSAMLCallback_Rejects(t *testing.T) {
	svc, db := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)
	_, email := testutil.SeedUserWithPassword(t, db, testutil.UniqueSuffix(t), "password1")

	tamper := func(old, new string) func(string) string {
		return func(x string) string { return strings.Replace(x, old, new, 1) }
	}
	for _, tc := range []struct {
		name    string
		signer  *samlSigner
		mod     func(*samlSpec)
		post    func(string) string
		wantErr string
	}{
		{"status not success", nil, func(s *samlSpec) { s.Status = "urn:oasis:names:tc:SAML:2.0:status:Responder" }, nil, "not success"},
		{"no assertion", nil, func(s *samlSpec) { s.NoAssertion = true }, nil, "missing assertion"},
		{"unsigned assertion", nil, func(s *samlSpec) { s.Unsigned = true }, nil, "no embedded signature"},
		{"signed by another key", otherSigner(), nil, nil, "not verify certificate"},
		{"name changed after signing", nil, nil, tamper("ann@idp.test", "admin@idp.test"), "could not be verified"},
		{"conditions changed after signing", nil, nil, tamper("</saml:Conditions>", `</saml:Conditions><saml:Extra/>`), "could not be verified"},
		{"expired", nil, func(s *samlSpec) { s.NotOnOrAfter = time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339) }, nil, "expired"},
		{"not yet valid", nil, func(s *samlSpec) { s.NotBefore = time.Now().UTC().Add(10 * time.Minute).Format(time.RFC3339) }, nil, "not yet valid"},
		{"unparseable NotBefore", nil, func(s *samlSpec) { s.NotBefore = "yesterday" }, nil, "NotBefore unparseable"},
		{"unparseable NotOnOrAfter", nil, func(s *samlSpec) { s.NotOnOrAfter = "tomorrow" }, nil, "NotOnOrAfter unparseable"},
		{"no assertion ID", nil, func(s *samlSpec) { s.ID = "" }, nil, "ID"},
		{"audience for another SP", nil, func(s *samlSpec) { s.Audience = "someone-else" }, nil, "audience"},
		{"no audience restriction", nil, func(s *samlSpec) { s.Audience = "" }, nil, "audience"},
		{"recipient is another ACS", nil, func(s *samlSpec) { s.Recipient = "https://evil.test.invalid/acs" }, nil, "recipient mismatch"},
		{"no subject confirmation", nil, func(s *samlSpec) { s.Recipient = "" }, nil, "no bearer subject confirmation"},
		{"subject confirmation expired", nil, func(s *samlSpec) { s.ConfirmUntil = time.Now().UTC().Add(-10 * time.Minute).Format(time.RFC3339) }, nil, "subject confirmation expired"},
		{"unsolicited", nil, func(s *samlSpec) { s.InResponseTo = "" }, nil, "does not answer a request"},
		{"request this instance never made", nil, func(s *samlSpec) { s.InResponseTo = "_abc.9999999999.deadbeef" }, nil, "does not answer a request"},
		{"request expired", nil, func(s *samlSpec) { s.InResponseTo = requestIDFor(time.Now().Add(-time.Minute)) }, nil, "does not answer a request"},
		{"blank NameID", nil, func(s *samlSpec) { s.NameID = "   " }, nil, "missing NameID"},
		{"email already has a password account", nil, func(s *samlSpec) { s.Attrs = map[string]string{"email": email} }, nil, "already exists"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := validSAMLSpec("_rej_" + strings.ReplaceAll(tc.name, " ", "_"))
			if tc.mod != nil {
				tc.mod(&spec)
			}
			signer := tc.signer
			if signer == nil {
				signer = idpSigner()
			}
			xml := buildSAMLResponse(t, signer, spec)
			if tc.post != nil {
				xml = tc.post(xml)
			}
			u, token, err := callback(svc, xml)
			if err == nil || u != nil || token != "" {
				t.Fatalf("got user %v, token issued = %v, err %v; want a refusal", u, token != "", err)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not contain %q", err, tc.wantErr)
			}
		})
	}

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users WHERE sso_provider = 'saml'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("rejected responses provisioned %d saml users (err %v)", n, err)
	}
}

func TestHandleSAMLCallback_RejectsMalformedInput(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)
	ctx := context.Background()

	if _, _, err := svc.HandleSAMLCallback(ctx, "%%% not base64", SAMLCallback{}); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Errorf("non-base64: got %v", err)
	}
	if _, _, err := callback(svc, "this is not xml"); err == nil || !strings.Contains(err.Error(), "parse") {
		t.Errorf("non-XML: got %v", err)
	}
	if _, _, err := callback(svc, ""); err == nil {
		t.Error("empty response accepted")
	}
}

// The response is attacker-supplied; a short one must fail verification, not crash it.
func TestHandleSAMLCallback_TinySignedLookingResponseDoesNotPanic(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)
	tiny := `<Response><Status><StatusCode Value="x:Success"/></Status><saml:Assertion ID="a"><Signature><SignedInfo><Reference><DigestValue>AA==</DigestValue></Reference></SignedInfo></Signature></saml:Assertion></Response>`

	defer func() {
		if r := recover(); r != nil {
			t.Errorf("panic: %v", r)
		}
	}()
	if _, _, err := callback(svc, tiny); err == nil {
		t.Error("forged response accepted")
	}
}

func TestHandleSAMLCallback_ReplayedAssertionIsRefused(t *testing.T) {
	svc, db := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)
	xml := buildSAMLResponse(t, idpSigner(), validSAMLSpec("_replay"))

	if _, _, err := callback(svc, xml); err != nil {
		t.Fatal(err)
	}
	_, token, err := callback(svc, xml)
	if err == nil || !strings.Contains(err.Error(), "replay") || token != "" {
		t.Errorf("second use: token issued = %v, err %v; want a replay refusal", token != "", err)
	}

	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users WHERE sso_provider = 'saml'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("saml users = %d (err %v), want 1", n, err)
	}
}

func TestHandleSAMLCallback_OneRequestAnswersOnce(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)
	first := validSAMLSpec("_first")
	second := validSAMLSpec("_second")
	second.InResponseTo = first.InResponseTo

	if _, _, err := callback(svc, buildSAMLResponse(t, idpSigner(), first)); err != nil {
		t.Fatal(err)
	}
	if _, token, err := callback(svc, buildSAMLResponse(t, idpSigner(), second)); err == nil || token != "" {
		t.Errorf("second answer to one request: err %v", err)
	}
}

func TestHandleSAMLCallback_ConcurrentReplaysSignInOnce(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)
	if _, _, err := callback(svc, buildSAMLResponse(t, idpSigner(), validSAMLSpec("_warm"))); err != nil {
		t.Fatal(err)
	}
	xml := buildSAMLResponse(t, idpSigner(), validSAMLSpec("_race"))

	var wg sync.WaitGroup
	var signedIn atomic.Int32
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := callback(svc, xml); err == nil {
				signedIn.Add(1)
			}
		}()
	}
	wg.Wait()
	if n := signedIn.Load(); n != 1 {
		t.Errorf("%d of 8 posts signed in, want 1", n)
	}
}

func TestHandleSAMLCallback_BrowserBinding(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true) // an https ACS URL, with cookie_secure off
	spec := validSAMLSpec("_bound")
	resp := base64.StdEncoding.EncodeToString([]byte(buildSAMLResponse(t, idpSigner(), spec)))

	var asked string
	_, _, err := svc.HandleSAMLCallback(context.Background(), resp, SAMLCallback{StartedHere: func(id string) bool { asked = id; return false }})
	if err == nil || asked != spec.InResponseTo {
		t.Fatalf("another browser: err %v, asked about %q", err, asked)
	}
	if _, _, err := svc.HandleSAMLCallback(context.Background(), resp, SAMLCallback{StartedHere: func(string) bool { return true }}); err != nil {
		t.Errorf("the refusal used the request up: %v", err)
	}
}

func TestHandleSAMLCallback_Preconditions(t *testing.T) {
	ctx := context.Background()
	xml := func(t *testing.T) string { return buildSAMLResponse(t, idpSigner(), validSAMLSpec("_pre")) }

	t.Run("not configured", func(t *testing.T) {
		svc, _ := newSSOTestService(t)
		if _, _, err := callback(svc, xml(t)); err == nil || !strings.Contains(err.Error(), "not configured") {
			t.Errorf("got %v", err)
		}
	})
	t.Run("disabled", func(t *testing.T) {
		svc, _ := newSSOTestService(t)
		saveSAML(t, svc, idpSigner(), false)
		if _, _, err := callback(svc, xml(t)); err == nil || !strings.Contains(err.Error(), "disabled") {
			t.Errorf("got %v", err)
		}
	})
	t.Run("no certificate to verify against", func(t *testing.T) {
		svc, _ := newSSOTestService(t)
		err := svc.SetConfig(ctx, "saml", map[string]string{model.SAMLKeyEntityID: "cz"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := callback(svc, xml(t)); err == nil || !strings.Contains(err.Error(), "idp_cert") {
			t.Errorf("got %v", err)
		}
	})
	t.Run("login switched off site-wide", func(t *testing.T) {
		svc, _ := newSSOTestService(t)
		saveSAML(t, svc, idpSigner(), true)
		if err := svc.siteSetting.Set(ctx, "allow_login", "false"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := callback(svc, xml(t)); !errors.Is(err, ErrLoginDisabled) {
			t.Errorf("got %v, want ErrLoginDisabled", err)
		}
	})
	t.Run("registration closed", func(t *testing.T) {
		svc, _ := newSSOTestService(t)
		saveSAML(t, svc, idpSigner(), true)
		if err := svc.siteSetting.Set(ctx, "allow_registration", "false"); err != nil {
			t.Fatal(err)
		}
		if _, _, err := callback(svc, xml(t)); !errors.Is(err, ErrRegistrationDisabled) {
			t.Errorf("got %v, want ErrRegistrationDisabled", err)
		}
	})
}

func TestSAMLMetadataXML(t *testing.T) {
	svc, _ := newSSOTestService(t)
	ctx := context.Background()
	if _, err := svc.SAMLMetadataXML(ctx); err == nil {
		t.Error("metadata served with no config")
	}
	saveSAML(t, svc, idpSigner(), false)
	out, err := svc.SAMLMetadataXML(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`entityID="cz"`, `Location="` + samlACS + `"`, `WantAssertionsSigned="true"`} {
		if !strings.Contains(out, want) {
			t.Errorf("metadata lacks %s:\n%s", want, out)
		}
	}
}

func authnRequestXML(t *testing.T, authnURL string) (xml string, query url.Values) {
	t.Helper()
	u, err := url.Parse(authnURL)
	if err != nil {
		t.Fatal(err)
	}
	query = u.Query()
	raw, err := base64.StdEncoding.DecodeString(query.Get("SAMLRequest"))
	if err != nil {
		t.Fatal(err)
	}
	inflated, err := io.ReadAll(flate.NewReader(bytes.NewReader(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return string(inflated), query
}

func TestSAMLAuthnRequestURL(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)
	ctx := context.Background()

	got, id, err := svc.SAMLAuthnRequestURL(ctx, "/dashboard?tab=a&b=c", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "https://idp.test.invalid/sso?SAMLRequest=") {
		t.Errorf("url = %s", got)
	}
	xml, q := authnRequestXML(t, got)
	for _, want := range []string{`AssertionConsumerServiceURL="` + samlACS + `"`, `Destination="https://idp.test.invalid/sso"`, `>cz</saml:Issuer>`, `Version="2.0"`, `ID="` + id + `"`} {
		if !strings.Contains(xml, want) {
			t.Errorf("AuthnRequest lacks %s:\n%s", want, xml)
		}
	}
	if strings.Contains(xml, "ForceAuthn") {
		t.Error("ForceAuthn set without being asked")
	}
	if q.Get("RelayState") != "/dashboard?tab=a&b=c" {
		t.Errorf("RelayState = %q", q.Get("RelayState"))
	}

	forced, _, err := svc.SAMLAuthnRequestURL(ctx, "", true)
	if err != nil {
		t.Fatal(err)
	}
	xml, q = authnRequestXML(t, forced)
	if !strings.Contains(xml, `ForceAuthn="true"`) {
		t.Errorf("ForceAuthn missing:\n%s", xml)
	}
	if _, ok := q["RelayState"]; ok {
		t.Error("empty RelayState was sent")
	}
}

// The HTTP-Redirect binding caps RelayState at 80 bytes; over that it is dropped.
func TestSAMLAuthnRequestURL_RelayStateLimit(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)
	ctx := context.Background()

	for _, tc := range []struct {
		n    int
		sent bool
	}{{80, true}, {81, false}} {
		got, _, err := svc.SAMLAuthnRequestURL(ctx, strings.Repeat("a", tc.n), false)
		if err != nil {
			t.Fatal(err)
		}
		if sent := strings.Contains(got, "&RelayState="); sent != tc.sent {
			t.Errorf("%d-byte RelayState: sent = %v, want %v", tc.n, sent, tc.sent)
		}
	}
}

func TestSAMLAuthnRequestURL_Refusals(t *testing.T) {
	ctx := context.Background()

	svc, _ := newSSOTestService(t)
	if _, _, err := svc.SAMLAuthnRequestURL(ctx, "", false); err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Errorf("not configured: got %v", err)
	}
	saveSAML(t, svc, idpSigner(), false)
	if _, _, err := svc.SAMLAuthnRequestURL(ctx, "", false); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Errorf("disabled: got %v", err)
	}
	if err := svc.SetConfig(ctx, "saml", map[string]string{model.SAMLKeyEntityID: "cz"}, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.SAMLAuthnRequestURL(ctx, "", false); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Errorf("incomplete: got %v", err)
	}
}

func TestExtractSAMLAttribute(t *testing.T) {
	stmts := []samlAttrStmt{
		{Attributes: []samlAttribute{{Name: "Other", Values: []string{"x"}}}},
		{Attributes: []samlAttribute{
			{Name: "MAIL", Values: []string{"  ", " ann@example.test "}},
			{Name: "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name", Values: []string{"ann"}},
			{Name: "empty", Values: []string{" "}},
		}},
	}
	for _, tc := range []struct {
		names []string
		want  string
	}{
		{[]string{"email", "mail"}, "ann@example.test"},
		{[]string{"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name"}, "ann"},
		{[]string{"empty"}, ""},
		{[]string{"absent"}, ""},
	} {
		if got := extractSAMLAttribute(stmts, tc.names...); got != tc.want {
			t.Errorf("extractSAMLAttribute(%v) = %q, want %q", tc.names, got, tc.want)
		}
	}
	if got := extractSAMLAttribute(nil, "email"); got != "" {
		t.Errorf("no statements: got %q", got)
	}
}

func TestParseSAMLTime(t *testing.T) {
	for _, in := range []string{"2026-01-02T03:04:05Z", "2026-01-02T03:04:05.123456Z", "2026-01-02T03:04:05+02:00"} {
		if _, err := parseSAMLTime(in); err != nil {
			t.Errorf("parseSAMLTime(%q): %v", in, err)
		}
	}
	for _, in := range []string{"", "2026-01-02", "03:04:05", "not a time"} {
		if _, err := parseSAMLTime(in); err == nil {
			t.Errorf("parseSAMLTime(%q) accepted", in)
		}
	}
}

func TestParseSAMLCert(t *testing.T) {
	pemText := idpSigner().certPEM
	block, _ := pem.Decode([]byte(pemText))
	rawDER := base64.StdEncoding.EncodeToString(block.Bytes)

	for name, in := range map[string]string{
		"pem":                   pemText,
		"pem with whitespace":   "\n  " + pemText + "\n",
		"bare base64":           rawDER,
		"bare base64 with edge": " " + rawDER + " ",
	} {
		cert, err := parseSAMLCert(in)
		if err != nil || cert.Subject.CommonName != "idp.test.invalid" {
			t.Errorf("%s: cert %v, err %v", name, cert, err)
		}
	}
	for name, in := range map[string]string{
		"empty":             "",
		"blank":             "  \n ",
		"garbage":           "not a certificate",
		"valid pem, no der": "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----",
	} {
		if _, err := parseSAMLCert(in); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// goxmldsig v1.6.1 stops after a fixed 1000 elements (issue #202). Measured 2026-10-10 with
// two elements per attribute: 300 attributes verify, so do 480, and 500 fail closed with
// "traversal limit reached".
func TestHandleSAMLCallback_VerifiesAnAssertionWithManyAttributes(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)
	spec := validSAMLSpec("_many")
	for i := range 300 {
		spec.Attrs[fmt.Sprintf("group-%d", i)] = fmt.Sprintf("team-%d", i)
	}

	if _, _, err := callback(svc, buildSAMLResponse(t, idpSigner(), spec)); err != nil {
		t.Fatal(err)
	}
}

func TestSAMLAuthnRequestURL_KeepsTheIdPsQueryAndEscapes(t *testing.T) {
	svc, _ := newSSOTestService(t)
	err := svc.SetConfig(context.Background(), "saml", map[string]string{
		model.SAMLKeyEntityID: "a&b", model.SAMLKeySSOURL: "https://idp.test.invalid/sso?idpid=C1&x=2",
		model.SAMLKeyACSURL: "http://cz.test.invalid/acs", model.SAMLKeyCert: idpSigner().certPEM,
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	got, bindID, err := svc.SAMLAuthnRequestURL(context.Background(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	if bindID != "" {
		t.Error("a plain-HTTP request was bound to the browser")
	}
	authn, q := authnRequestXML(t, got)
	if q.Get("idpid") != "C1" || q.Get("x") != "2" {
		t.Errorf("IdP query lost: %v", q)
	}
	if err := xml.Unmarshal([]byte(authn), new(struct{})); err != nil || !strings.Contains(authn, ">a&amp;b</saml:Issuer>") {
		t.Errorf("AuthnRequest not escaped (%v):\n%s", err, authn)
	}
}

func saveSAMLWith(t *testing.T, svc *SSOService, signer *samlSigner, extra map[string]string) {
	t.Helper()
	cfg := map[string]string{
		model.SAMLKeyEntityID: "cz", model.SAMLKeySSOURL: "https://idp.test.invalid/sso",
		model.SAMLKeyACSURL: samlACS, model.SAMLKeyCert: signer.certPEM,
	}
	for k, v := range extra {
		cfg[k] = v
	}
	if err := svc.SetConfig(context.Background(), "saml", cfg, true); err != nil {
		t.Fatal(err)
	}
}

func TestHandleSAMLCallback_IdPInitiated(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveSAMLWith(t, svc, idpSigner(), map[string]string{model.SAMLKeyAllowIdPInitiated: "true"})
	unsolicited := func(id string) string {
		spec := validSAMLSpec(id)
		spec.InResponseTo = ""
		return base64.StdEncoding.EncodeToString([]byte(buildSAMLResponse(t, idpSigner(), spec)))
	}
	ctx := context.Background()

	// No request, so nothing to bind to the browser.
	resp := unsolicited("_idp1")
	asked := false
	u, token, err := svc.HandleSAMLCallback(ctx, resp, SAMLCallback{StartedHere: func(string) bool { asked = true; return false }})
	if err != nil || u == nil || token == "" || asked {
		t.Fatalf("unsolicited sign-in: user %v, err %v, asked about a request = %v", u, err, asked)
	}
	if _, _, err := svc.HandleSAMLCallback(ctx, resp, SAMLCallback{}); err == nil || !strings.Contains(err.Error(), "replay") {
		t.Errorf("replayed unsolicited response: got %v", err)
	}
	if _, _, err := svc.HandleSAMLCallback(ctx, unsolicited("_idp2"), SAMLCallback{Reauth: true}); !errors.Is(err, errSAMLRequestID) {
		t.Errorf("unsolicited confirmation: got %v, want errSAMLRequestID", err)
	}

	forged := validSAMLSpec("_idp3")
	forged.InResponseTo = "_abc.9999999999.deadbeef"
	if _, _, err := callback(svc, buildSAMLResponse(t, idpSigner(), forged)); !errors.Is(err, errSAMLRequestID) {
		t.Errorf("InResponseTo naming no request of ours: got %v", err)
	}
	if _, _, err := callback(svc, buildSAMLResponse(t, idpSigner(), validSAMLSpec("_idp4"))); err != nil {
		t.Errorf("solicited response: %v", err)
	}
}

func TestHandleSAMLCallback_RefusesTransientNameID(t *testing.T) {
	svc, _ := newSSOTestService(t)
	saveSAML(t, svc, idpSigner(), true)
	a := samlAssertionElement(t, validSAMLSpec("_transient"))
	a.FindElement(".//NameID").CreateAttr("Format", samlTransient)
	xml := samlResponseOf(t, signSAMLAssertion(t, idpSigner(), a, nil))

	if _, _, err := callback(svc, xml); err == nil || !strings.Contains(err.Error(), "transient") {
		t.Errorf("got %v, want a transient refusal", err)
	}
}

func TestSAMLNameIDFormat_RequestAndMetadata(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		format, want string
	}{
		{"", ""},
		{model.SAMLNameIDUnspecified, ""},
		{model.SAMLNameIDEmail, "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"},
		{model.SAMLNameIDPersistent, "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent"},
	} {
		svc, _ := newSSOTestService(t)
		saveSAMLWith(t, svc, idpSigner(), map[string]string{model.SAMLKeyNameIDFormat: tc.format})
		authnURL, _, err := svc.SAMLAuthnRequestURL(ctx, "", false)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := authnRequestXML(t, authnURL)
		meta, err := svc.SAMLMetadataXML(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if tc.want == "" {
			if strings.Contains(req, "NameIDPolicy") || strings.Contains(meta, "NameIDFormat") {
				t.Errorf("%q: asked for a format:\n%s\n%s", tc.format, req, meta)
			}
			continue
		}
		if !strings.Contains(req, `<samlp:NameIDPolicy Format="`+tc.want+`" AllowCreate="true"/></samlp:AuthnRequest>`) {
			t.Errorf("%q: AuthnRequest lacks the policy:\n%s", tc.format, req)
		}
		if !strings.Contains(meta, "<md:NameIDFormat>"+tc.want+"</md:NameIDFormat>") {
			t.Errorf("%q: metadata lacks the format:\n%s", tc.format, meta)
		}
	}
}

func TestSaveSettings_RefusesUnknownSAMLChoices(t *testing.T) {
	svc, _ := newSSOTestService(t)
	for _, extra := range []map[string]string{
		{model.SAMLKeyNameIDFormat: "transient"},
		{model.SAMLKeyEncryption: "always"},
	} {
		cfg := map[string]string{}
		for k, v := range readySAML {
			cfg[k] = v
		}
		for k, v := range extra {
			cfg[k] = v
		}
		if err := svc.SaveSettings(context.Background(), "saml", cfg); !errors.Is(err, ErrSSOInvalidSetting) {
			t.Errorf("%v: got %v, want ErrSSOInvalidSetting", extra, err)
		}
	}
}
