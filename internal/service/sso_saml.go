package service

import (
	"bytes"
	"compress/flate"
	"context"
	"crypto/rsa"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/beevik/etree"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	dsig "github.com/russellhaering/goxmldsig"
	"github.com/russellhaering/goxmldsig/etreeutils"
)

const (
	samlAssertionNS = "urn:oasis:names:tc:SAML:2.0:assertion"
	samlBearer      = "urn:oasis:names:tc:SAML:2.0:cm:bearer"
	samlTransient   = "urn:oasis:names:tc:SAML:2.0:nameid-format:transient"
)

// What an AuthnRequest's NameIDPolicy asks for; unspecified sends no policy.
var samlNameIDFormatURIs = map[string]string{
	model.SAMLNameIDEmail:      "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress",
	model.SAMLNameIDPersistent: "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent",
}

// Only the parts we need to parse.
type samlResponse struct {
	XMLName xml.Name   `xml:"Response"`
	Issuer  string     `xml:"Issuer"`
	Status  samlStatus `xml:"Status"`
}

type samlStatus struct {
	StatusCode samlStatusCode `xml:"StatusCode"`
}

type samlStatusCode struct {
	Value string `xml:"Value,attr"`
}

type samlAssertion struct {
	ID         string         `xml:"ID,attr"`
	Issuer     string         `xml:"Issuer"`
	Subject    samlSubject    `xml:"Subject"`
	Conditions samlConditions `xml:"Conditions"`
	AttrStmts  []samlAttrStmt `xml:"AttributeStatement"`
}

type samlSubject struct {
	NameID               samlNameID                `xml:"NameID"`
	SubjectConfirmations []samlSubjectConfirmation `xml:"SubjectConfirmation"`
}

type samlNameID struct {
	Value  string `xml:",chardata"`
	Format string `xml:"Format,attr"`
}

type samlSubjectConfirmation struct {
	Method string                      `xml:"Method,attr"`
	Data   samlSubjectConfirmationData `xml:"SubjectConfirmationData"`
}

type samlSubjectConfirmationData struct {
	Recipient    string `xml:"Recipient,attr"`
	NotOnOrAfter string `xml:"NotOnOrAfter,attr"`
	InResponseTo string `xml:"InResponseTo,attr"`
}

type samlConditions struct {
	NotBefore           string                    `xml:"NotBefore,attr"`
	NotOnOrAfter        string                    `xml:"NotOnOrAfter,attr"`
	AudienceRestriction []samlAudienceRestriction `xml:"AudienceRestriction"`
}

type samlAudienceRestriction struct {
	Audiences []string `xml:"Audience"`
}

type samlAttrStmt struct {
	Attributes []samlAttribute `xml:"Attribute"`
}

type samlAttribute struct {
	Name   string   `xml:"Name,attr"`
	Values []string `xml:"AttributeValue"`
}

// How a response reached the assertion consumer service.
type SAMLCallback struct {
	// Whether the posting browser began the request; asked only when requests are bound to a browser (see
	// bindsBrowser).
	StartedHere func(requestID string) bool
	// Marks a confirmation, which must answer a request even when IdP-initiated sign-in is allowed.
	Reauth bool
}

func (s *SSOService) HandleSAMLCallback(ctx context.Context, samlResponseB64 string, cb SAMLCallback) (*model.User, string, error) {
	if !s.siteSetting.AllowLogin(ctx) {
		return nil, "", ErrLoginDisabled
	}

	cfg, err := s.store.GetByProvider(ctx, "saml")
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "", fmt.Errorf("saml sso not configured")
		}
		return nil, "", fmt.Errorf("saml sso config lookup: %w", err)
	}
	if !cfg.Enabled {
		return nil, "", fmt.Errorf("saml sso is disabled")
	}

	// Without signature verification, the assertion content cannot be trusted at all.
	idpCert, err := parseSAMLCert(cfg.Config[model.SAMLKeyCert])
	if err != nil {
		return nil, "", fmt.Errorf("saml: idp_cert required for signature verification: %w", err)
	}

	xmlBytes, err := base64.StdEncoding.DecodeString(samlResponseB64)
	if err != nil {
		return nil, "", fmt.Errorf("decode saml response: %w", err)
	}

	var resp samlResponse
	if err := xml.Unmarshal(xmlBytes, &resp); err != nil {
		return nil, "", fmt.Errorf("parse saml response: %w", err)
	}

	if !strings.HasSuffix(resp.Status.StatusCode.Value, ":Success") {
		return nil, "", fmt.Errorf("saml response status not success: %s", resp.Status.StatusCode.Value)
	}

	now := s.clock().UTC()
	assertion, err := verifySAMLResponse(xmlBytes, idpCert, now, samlDecryption{
		mode: model.SAMLEncryptionMode(cfg.Config),
		key:  func() (*rsa.PrivateKey, error) { return s.samlEncryptionKey(cfg.Config) },
	})
	if err != nil {
		return nil, "", fmt.Errorf("saml signature verification: %w", err)
	}

	var assertionExpiry time.Time
	if nb := assertion.Conditions.NotBefore; nb != "" {
		t, err := parseSAMLTime(nb)
		if err != nil {
			return nil, "", fmt.Errorf("saml assertion NotBefore unparseable: %w", err)
		}
		if now.Before(t.Add(-30 * time.Second)) {
			return nil, "", fmt.Errorf("saml assertion not yet valid (NotBefore=%s)", nb)
		}
	}
	if na := assertion.Conditions.NotOnOrAfter; na != "" {
		t, err := parseSAMLTime(na)
		if err != nil {
			return nil, "", fmt.Errorf("saml assertion NotOnOrAfter unparseable: %w", err)
		}
		if now.After(t.Add(30 * time.Second)) {
			return nil, "", fmt.Errorf("saml assertion expired (NotOnOrAfter=%s)", na)
		}
		assertionExpiry = t
	}
	if assertionExpiry.IsZero() {
		// No NotOnOrAfter: bound the replay window to 5 minutes from now.
		assertionExpiry = now.Add(5 * time.Minute)
	}

	expectedEntityID := cfg.Config[model.SAMLKeyEntityID]
	if expectedEntityID != "" {
		audienceOK := false
		for _, ar := range assertion.Conditions.AudienceRestriction {
			for _, aud := range ar.Audiences {
				if aud == expectedEntityID {
					audienceOK = true
				}
			}
		}
		// An assertion with no AudienceRestriction must fail too: the bearer profile requires one, and without it an
		// assertion meant for any SP would be accepted.
		if !audienceOK {
			return nil, "", fmt.Errorf("saml assertion audience does not match entity_id")
		}
	}

	unsolicitedOK := !cb.Reauth && cfg.Config[model.SAMLKeyAllowIdPInitiated] == "true"
	requestID, requestExpiry, err := s.confirmSubject(assertion, cfg.Config[model.SAMLKeyACSURL], now, unsolicitedOK)
	if err != nil {
		return nil, "", err
	}
	if requestID != "" && cb.StartedHere != nil && s.bindsBrowser(cfg.Config[model.SAMLKeyACSURL]) && !cb.StartedHere(requestID) {
		return nil, "", fmt.Errorf("saml response answers a request this browser did not start")
	}

	nameID := strings.TrimSpace(assertion.Subject.NameID.Value)
	if nameID == "" {
		return nil, "", fmt.Errorf("saml assertion missing NameID")
	}
	// A transient NameID changes every sign-in, so each one would create a new account.
	if assertion.Subject.NameID.Format == samlTransient {
		return nil, "", fmt.Errorf("saml NameID is transient")
	}

	type usedID struct {
		id      string
		expires time.Time
	}
	used := []usedID{{assertion.ID, assertionExpiry}}
	if requestID != "" {
		used = append(used, usedID{requestID, requestExpiry})
	}
	// Claimed last, so a response refused above doesn't use up the user's request.
	for _, c := range used {
		fresh, err := s.store.ClaimSAMLID(ctx, c.id, c.expires)
		if err != nil {
			return nil, "", fmt.Errorf("saml replay record: %w", err)
		}
		if !fresh {
			return nil, "", fmt.Errorf("saml response has already been used (replay detected)")
		}
	}

	email := extractSAMLAttribute(assertion.AttrStmts,
		"email", "mail", "emailAddress",
		"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress",
	)
	username := extractSAMLAttribute(assertion.AttrStmts,
		"uid", "username", "sAMAccountName",
		"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/name",
	)
	if username == "" {
		username = nameID
	}
	if email == "" {
		email = nameID
	}

	allowReg := s.siteSetting.AllowRegistration(ctx)
	return s.findOrProvisionUser(ctx, "saml", nameID, username, email, allowReg)
}

// A cookie comes back on the IdP's cross-site POST only when it is Secure, which needs HTTPS.
func (s *SSOService) bindsBrowser(acsURL string) bool {
	return s.cfg.CookieSecure || strings.HasPrefix(acsURL, "https://")
}

// Finds the bearer confirmation addressed to acsURL and still open, and returns the request it answers. Only this
// InResponseTo is signed. With unsolicitedOK, a confirmation answering no request returns an empty ID.
func (s *SSOService) confirmSubject(a *samlAssertion, acsURL string, now time.Time, unsolicitedOK bool) (string, time.Time, error) {
	reason := errors.New("saml assertion has no bearer subject confirmation")
	for _, sc := range a.Subject.SubjectConfirmations {
		if sc.Method != samlBearer {
			continue
		}
		if sc.Data.Recipient != acsURL {
			reason = fmt.Errorf("saml assertion recipient mismatch: got %q, want %q", sc.Data.Recipient, acsURL)
			continue
		}
		until, err := parseSAMLTime(sc.Data.NotOnOrAfter)
		if err != nil || now.After(until.Add(30*time.Second)) {
			reason = errors.New("saml subject confirmation expired or without NotOnOrAfter")
			continue
		}
		if sc.Data.InResponseTo == "" && unsolicitedOK {
			return "", time.Time{}, nil
		}
		parse := s.requestID
		if parse == nil {
			parse = func(id string) (time.Time, error) { return parseSAMLRequestID(s.cfg.JWTSecret, id, now) }
		}
		expires, err := parse(sc.Data.InResponseTo)
		if err != nil {
			reason = err
			continue
		}
		return sc.Data.InResponseTo, expires, nil
	}
	return "", time.Time{}, reason
}

// The first non-empty value of any named attribute, ignoring case.
func extractSAMLAttribute(stmts []samlAttrStmt, names ...string) string {
	for _, stmt := range stmts {
		for _, attr := range stmt.Attributes {
			attrLower := strings.ToLower(attr.Name)
			for _, name := range names {
				if attrLower == strings.ToLower(name) {
					for _, v := range attr.Values {
						if v = strings.TrimSpace(v); v != "" {
							return v
						}
					}
				}
			}
		}
	}
	return ""
}

// Azure AD, Okta and Google all emit fractional seconds.
func parseSAMLTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, s)
}

func parseSAMLCert(certStr string) (*x509.Certificate, error) {
	certStr = strings.TrimSpace(certStr)
	if certStr == "" {
		return nil, fmt.Errorf("idp_cert is not configured")
	}
	// Raw base64 DER (no PEM headers) is accepted as well as full PEM.
	if !strings.Contains(certStr, "-----BEGIN") {
		certStr = "-----BEGIN CERTIFICATE-----\n" + certStr + "\n-----END CERTIFICATE-----"
	}
	block, _ := pem.Decode([]byte(certStr))
	if block == nil {
		return nil, fmt.Errorf("failed to decode idp_cert PEM block")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse idp_cert: %w", err)
	}
	return cert, nil
}

type samlDecryption struct {
	mode string
	// Called only for an encrypted assertion, so a plain one still verifies when the sealed key can't be opened.
	key func() (*rsa.PrivateKey, error)
}

// Returns the assertion, decrypted if need be, only if the IdP signed it.
//
// Claims must be read from the returned value alone: goxmldsig hands back the bytes it digested, so a second parse of
// the raw response (encoding/xml keeps the last of several assertions) can't substitute other content.
func verifySAMLResponse(xmlBytes []byte, cert *x509.Certificate, now time.Time, dec samlDecryption) (*samlAssertion, error) {
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(xmlBytes); err != nil {
		return nil, fmt.Errorf("parse saml response: %w", err)
	}
	root := doc.Root()
	if root == nil {
		return nil, errors.New("parse saml response: no root element")
	}
	vctx := dsig.NewDefaultValidationContext(&dsig.MemoryX509CertificateStore{Roots: []*x509.Certificate{cert}})
	vctx.Clock = dsig.NewFakeClockAt(now)

	encrypted, err := checkSAMLAssertionCount(root)
	if err != nil {
		return nil, err
	}
	if encrypted {
		if root, err = decryptSAMLResponse(root, vctx, dec); err != nil {
			return nil, err
		}
		// The plaintext could nest more assertions, in Advice for one.
		if _, err := checkSAMLAssertionCount(root); err != nil {
			return nil, err
		}
	} else if dec.mode == model.SAMLEncryptionRequired {
		return nil, errors.New("saml assertion is not encrypted")
	}

	assertionEl, err := etreeutils.NSSelectOne(root, samlAssertionNS, "Assertion")
	if err != nil {
		return nil, err
	}
	if assertionEl == nil {
		return nil, errors.New("saml response missing assertion")
	}
	if err := checkSAMLSignaturePolicy(assertionEl); err != nil {
		return nil, err
	}
	// NSSelectOne hands back a detached copy carrying the declarations the Response made for the assertion's prefix; a
	// plain FindElement would fail with "undeclared namespace prefix".
	verified, err := vctx.Validate(assertionEl)
	if err != nil {
		return nil, err
	}

	out := etree.NewDocument()
	out.SetRoot(verified)
	verifiedBytes, err := out.WriteToBytes()
	if err != nil {
		return nil, err
	}
	var assertion samlAssertion
	if err := xml.Unmarshal(verifiedBytes, &assertion); err != nil {
		return nil, fmt.Errorf("parse saml assertion: %w", err)
	}
	return &assertion, nil
}

// Refuses a response that doesn't hold exactly one assertion, as a direct child. Policy rather than the security
// boundary: Validate only checks the element it is handed, so this refuses responses that would be ambiguous about
// which one that is. An EncryptedAssertion counts, so a plain assertion can't ride beside an encrypted one.
func checkSAMLAssertionCount(root *etree.Element) (encrypted bool, err error) {
	found := root.FindElements(".//Assertion")
	enc := root.FindElements(".//EncryptedAssertion")
	found = append(found, enc...)
	switch {
	case len(found) == 0:
		return false, errors.New("saml response missing assertion")
	case len(found) > 1:
		return false, errors.New("saml response must carry exactly one assertion")
	case found[0].Parent() != root:
		return false, errors.New("saml assertion must be a direct child of the response")
	}
	return len(enc) == 1, nil
}

// Returns root with its EncryptedAssertion replaced by the assertion it holds, which still has to pass the assertion's
// signature check. CBC is decrypted only from a Response whose own signature verifies (ADR 7), and then from the bytes
// that signature covered.
func decryptSAMLResponse(root *etree.Element, vctx *dsig.ValidationContext, dec samlDecryption) (*etree.Element, error) {
	if dec.mode != model.SAMLEncryptionOptional && dec.mode != model.SAMLEncryptionRequired {
		return nil, errors.New("saml assertion is encrypted but encryption is off")
	}
	key, err := dec.key()
	if err != nil {
		return nil, fmt.Errorf("saml encryption key: %w", err)
	}
	cbc, err := samlEncryptedDataCipher(root.SelectElement("EncryptedAssertion"))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errSAMLDecrypt, err)
	}
	if cbc {
		if err := checkSAMLSignaturePolicy(root); err != nil {
			return nil, fmt.Errorf("%w: CBC needs a signed Response: %v", errSAMLDecrypt, err)
		}
		if n := len(root.FindElements(".//Signature")); n != 1 {
			return nil, fmt.Errorf("%w: CBC response carries %d signatures", errSAMLDecrypt, n)
		}
		if root, err = vctx.Validate(root); err != nil {
			return nil, fmt.Errorf("%w: CBC response signature: %v", errSAMLDecrypt, err)
		}
	}
	ea := root.SelectElement("EncryptedAssertion")
	if ea == nil || ea.NamespaceURI() != samlAssertionNS {
		return nil, fmt.Errorf("%w: no EncryptedAssertion", errSAMLDecrypt)
	}
	assertion, err := decryptSAMLAssertion(ea, key)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errSAMLDecrypt, err)
	}
	inheritSAMLNamespaces(assertion, ea)
	root.InsertChildAt(ea.Index(), assertion)
	root.RemoveChild(ea)
	if assertion.Tag != "Assertion" || assertion.NamespaceURI() != samlAssertionNS {
		return nil, fmt.Errorf("%w: decrypted element is not an Assertion", errSAMLDecrypt)
	}
	return root, nil
}

// Declares on el what is in scope at ea, which it replaces, as XML-Enc parses the plaintext in ea's context. el's own
// declarations win. It can't rely on ea's ancestors: goxmldsig's canonical copy of a signed Response moves a
// declaration down to where it is used, so xmlns:saml may sit on ea itself.
func inheritSAMLNamespaces(el, ea *etree.Element) {
	for anc := ea; anc != nil; anc = anc.Parent() {
		for _, a := range anc.Attr {
			if (a.Space == "xmlns" || a.Space == "" && a.Key == "xmlns") && el.SelectAttr(a.FullKey()) == nil {
				el.CreateAttr(a.FullKey(), a.Value)
			}
		}
	}
}

// Refuses what goxmldsig accepts but a SAML assertion or response shouldn't use: a Reference to the whole document (URI
// ""), one to anything but this element's ID, several of either, and SHA-1.
func checkSAMLSignaturePolicy(signed *etree.Element) error {
	what := "saml " + strings.ToLower(signed.Tag)
	id := signed.SelectAttrValue("ID", "")
	if id == "" {
		return errors.New(what + " missing ID attribute")
	}
	sigs := signed.SelectElements("Signature")
	switch {
	case len(sigs) == 0:
		return errors.New(what + " has no embedded signature")
	case len(sigs) > 1:
		return errors.New(what + " must carry exactly one signature")
	}
	signedInfo := sigs[0].SelectElement("SignedInfo")
	if signedInfo == nil {
		return errors.New("saml signature has no SignedInfo")
	}
	refs := signedInfo.SelectElements("Reference")
	if len(refs) != 1 {
		return errors.New("saml signature must have exactly one reference")
	}
	if uri := refs[0].SelectAttrValue("URI", ""); uri != "#"+id {
		return fmt.Errorf("saml signature reference %q is not the %s %q", uri, strings.ToLower(signed.Tag), "#"+id)
	}
	for _, method := range []*etree.Element{signedInfo.SelectElement("SignatureMethod"), refs[0].SelectElement("DigestMethod")} {
		if method != nil && strings.HasSuffix(strings.ToLower(method.SelectAttrValue("Algorithm", "")), "sha1") {
			return errors.New("saml signature uses SHA-1")
		}
	}
	return nil
}

func (s *SSOService) SAMLMetadataXML(ctx context.Context) (string, error) {
	cfg, err := s.store.GetByProvider(ctx, "saml")
	if err != nil {
		return "", fmt.Errorf("no saml config: %w", err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<?xml version="1.0"?>
<md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" entityID="%s">
  <md:SPSSODescriptor AuthnRequestsSigned="false" WantAssertionsSigned="true"
      protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol">
`, xmlEscape(cfg.Config[model.SAMLKeyEntityID]))
	if cert := cfg.Config[model.SAMLKeyEncCert]; cert != "" && model.SAMLEncryptionMode(cfg.Config) != model.SAMLEncryptionOff {
		fmt.Fprintf(&b, `    <md:KeyDescriptor use="encryption">
      <ds:KeyInfo xmlns:ds="%s"><ds:X509Data><ds:X509Certificate>%s</ds:X509Certificate></ds:X509Data></ds:KeyInfo>
`, xmldsigNS, xmlEscape(cert))
		for _, c := range samlDataCiphers {
			fmt.Fprintf(&b, "      <md:EncryptionMethod Algorithm=\"%s\"/>\n", c.alg)
		}
		for _, alg := range samlKeyTransports {
			fmt.Fprintf(&b, "      <md:EncryptionMethod Algorithm=\"%s\"/>\n", alg)
		}
		b.WriteString("    </md:KeyDescriptor>\n")
	}
	if uri, ok := samlNameIDFormatURIs[model.SAMLNameIDFormat(cfg.Config)]; ok {
		fmt.Fprintf(&b, "    <md:NameIDFormat>%s</md:NameIDFormat>\n", uri)
	}
	fmt.Fprintf(&b, `    <md:AssertionConsumerService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST"
        Location="%s" index="1"/>
  </md:SPSSODescriptor>
</md:EntityDescriptor>`, xmlEscape(cfg.Config[model.SAMLKeyACSURL]))
	return b.String(), nil
}

// forceAuthn asks the IdP to authenticate the user again rather than reuse its own session.
func (s *SSOService) SAMLAuthnRequestURL(ctx context.Context, relayState string, forceAuthn bool) (authnURL, bindID string, err error) {
	cfg, err := s.store.GetByProvider(ctx, "saml")
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", fmt.Errorf("saml sso not configured")
		}
		return "", "", fmt.Errorf("saml sso config lookup: %w", err)
	}
	if !cfg.Enabled {
		return "", "", fmt.Errorf("saml sso is disabled")
	}

	idpSSOURL := cfg.Config[model.SAMLKeySSOURL]
	acsURL := cfg.Config[model.SAMLKeyACSURL]
	entityID := cfg.Config[model.SAMLKeyEntityID]
	if idpSSOURL == "" || acsURL == "" || entityID == "" {
		return "", "", fmt.Errorf("saml config incomplete: sso_url, acs_url, and entity_id required")
	}

	id, err := newSAMLRequestID(s.cfg.JWTSecret, s.clock().Add(SAMLRequestTTL))
	if err != nil {
		return "", "", fmt.Errorf("saml authn request id: %w", err)
	}
	issueInstant := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	force := ""
	if forceAuthn {
		force = `ForceAuthn="true" `
	}
	nameIDPolicy := ""
	if uri, ok := samlNameIDFormatURIs[model.SAMLNameIDFormat(cfg.Config)]; ok {
		nameIDPolicy = `<samlp:NameIDPolicy Format="` + uri + `" AllowCreate="true"/>`
	}
	xmlStr := fmt.Sprintf(
		`<samlp:AuthnRequest xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol" `+
			`ID="%s" Version="2.0" IssueInstant="%s" %s`+
			`AssertionConsumerServiceURL="%s" `+
			`Destination="%s">`+
			`<saml:Issuer xmlns:saml="urn:oasis:names:tc:SAML:2.0:assertion">%s</saml:Issuer>%s`+
			`</samlp:AuthnRequest>`,
		id, issueInstant, force, xmlEscape(acsURL), xmlEscape(idpSSOURL), xmlEscape(entityID), nameIDPolicy,
	)

	// HTTP-Redirect binding: raw DEFLATE + Base64 + URL-encode (SAML spec section 3.4.4.1)
	var buf bytes.Buffer
	fw, err := flate.NewWriter(&buf, flate.BestCompression)
	if err != nil {
		return "", "", fmt.Errorf("saml authn request deflate init: %w", err)
	}
	if _, err := fw.Write([]byte(xmlStr)); err != nil {
		_ = fw.Close()
		return "", "", fmt.Errorf("saml authn request deflate write: %w", err)
	}
	if err := fw.Close(); err != nil {
		return "", "", fmt.Errorf("saml authn request deflate close: %w", err)
	}

	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	sep := "?"
	if strings.Contains(idpSSOURL, "?") {
		sep = "&"
	}
	authnURL = idpSSOURL + sep + "SAMLRequest=" + url.QueryEscape(encoded)
	// The HTTP-Redirect binding caps RelayState at 80 bytes (SAML bindings 3.4.3); a longer one is dropped so strict
	// IdPs don't reject the whole sign-in.
	if relayState != "" && len(relayState) <= 80 {
		authnURL += "&RelayState=" + url.QueryEscape(relayState)
	}
	if !s.bindsBrowser(acsURL) {
		return authnURL, "", nil
	}
	return authnURL, id, nil
}

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
