package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/beevik/etree"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const (
	samlMetadataMaxBytes = 1 << 20
	samlMetadataTimeout  = 15 * time.Second
	samlRedirectBinding  = "urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect"
)

// LDAPTest is what a superadmin tests: the LDAP settings as typed, unsaved,
// and a Directory account's credentials typed for this test alone.
type LDAPTest struct {
	// Config holds the form's settings; its sync_password is the password as typed.
	Config             map[string]string
	Username, Password string
}

// TestLDAP tries t.Config without saving it. A saved sync password goes only
// to the host, port and TLS setting it was saved for, so a typed host can't
// collect it.
func (s *SSOService) TestLDAP(ctx context.Context, t LDAPTest) []model.SSOCheck {
	var checks []model.SSOCheck
	pass := func(format string, a ...any) {
		checks = append(checks, model.SSOCheck{OK: true, Text: fmt.Sprintf(format, a...)})
	}
	fail := func(format string, a ...any) {
		checks = append(checks, model.SSOCheck{Text: fmt.Sprintf(format, a...)})
	}

	cfg := t.Config
	if strings.TrimSpace(cfg[model.LDAPKeyHost]) == "" {
		fail("Fill in Host to test the connection.")
		return checks
	}
	rules, err := parseLDAPGroupMap(cfg[model.LDAPKeyGroupMap])
	if err != nil {
		fail("%s", err.Error())
		return checks
	}

	syncDN := strings.TrimSpace(cfg[model.LDAPKeySyncBindDN])
	syncPW := cfg[model.LDAPKeySyncPassword]
	if syncDN != "" && syncPW == "" {
		saved, err := s.GetConfig(ctx, "ldap")
		switch {
		case err != nil:
			return append(checks, model.SSOCheck{Text: "Could not read the saved settings. Check the server logs."})
		case saved == nil || saved.Config[model.LDAPKeySyncPassword] == "":
			fail("No sync password is saved. Type it to test the sync account.")
			syncDN = ""
		case !sameLDAPEndpoint(cfg, saved.Config):
			fail("The saved sync password was not sent: host, port or TLS differ from the saved settings. Type it to test them.")
			syncDN = ""
		default:
			if syncPW, err = s.openLDAPSyncPassword(saved.Config); err != nil {
				fail("The saved sync password can't be opened with this instance's security.secret_key.")
				syncDN = ""
			}
		}
	}

	addr, mode := ldapAddr(cfg), "plain LDAP"
	if ldapUseTLS(cfg) {
		mode = "TLS"
	}
	conn, err := dialLDAP(addr, ldapUseTLS(cfg))
	if err != nil {
		fail("Could not connect to %s over %s: %v", addr, mode, errors.Unwrap(err))
		return checks
	}
	defer conn.Close()
	pass("Connected to %s over %s.", addr, mode)

	var lookup *ldapConn
	if syncDN != "" {
		if err := conn.bind(syncDN, syncPW); err != nil {
			fail("Sync account %s did not bind: %v", syncDN, err)
		} else {
			pass("Bound as sync account %s.", syncDN)
			lookup = conn
		}
	}

	if t.Username == "" {
		if strings.TrimSpace(cfg[model.LDAPKeySyncBindDN]) == "" {
			pass("Type a test username and password, or a sync account, to test a bind.")
		}
		return checks
	}
	tmpl := cfg[model.LDAPKeyBindDNTmpl]
	if strings.Count(tmpl, "%s") != 1 {
		fail("Bind DN Template needs exactly one %%s to test a sign-in.")
		return checks
	}
	if t.Password == "" {
		fail("Type the test user's password too.")
		return checks
	}
	userDN := fmt.Sprintf(tmpl, escapeLDAPDN(t.Username))
	uc, err := dialLDAP(addr, ldapUseTLS(cfg))
	if err != nil {
		fail("Could not connect again for the test sign-in: %v", errors.Unwrap(err))
		return checks
	}
	defer uc.Close()
	if err := uc.bind(userDN, t.Password); err != nil {
		fail("%s did not sign in: %v", userDN, err)
		return checks
	}
	pass("Signed in as %s.", userDN)

	if len(rules) == 0 {
		return checks
	}
	if lookup == nil {
		lookup = uc
	}
	entry, err := lookup.readEntry(userDN, "memberOf")
	if err != nil {
		fail("Could not read %s's groups: %v", t.Username, err)
		return checks
	}
	role := ldapRoleFor(rules, entry["memberof"])
	switch {
	case role.superadmin:
		pass("%s is in %s, so would be a superadmin.", t.Username, strings.Join(role.groups, "; "))
	case len(entry["memberof"]) == 0:
		pass("%s has no memberOf values the reading account can see, so would be a user.", t.Username)
	default:
		pass("%s is in no mapped superadmin group, so would be a user.", t.Username)
	}
	return checks
}

// TestSAML checks cfg without saving it and, given a metadata URL, fetches it
// through the guard repository import uses and compares what it publishes.
func (s *SSOService) TestSAML(ctx context.Context, cfg map[string]string, metadataURL string) []model.SSOCheck {
	var checks []model.SSOCheck
	pass := func(format string, a ...any) {
		checks = append(checks, model.SSOCheck{OK: true, Text: fmt.Sprintf(format, a...)})
	}
	fail := func(format string, a ...any) {
		checks = append(checks, model.SSOCheck{Text: fmt.Sprintf(format, a...)})
	}

	if strings.TrimSpace(cfg[model.SAMLKeyEntityID]) == "" {
		fail("Fill in Entity ID.")
	} else {
		pass("Entity ID is set.")
	}
	for _, f := range []struct{ key, label string }{{model.SAMLKeySSOURL, "IdP SSO URL"}, {model.SAMLKeyACSURL, "ACS URL"}} {
		if u, err := url.Parse(strings.TrimSpace(cfg[f.key])); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			fail("%s must be an absolute http or https URL.", f.label)
		} else {
			pass("%s is a valid URL.", f.label)
		}
	}
	cert, err := parseSAMLCert(cfg[model.SAMLKeyCert])
	now := s.clock()
	switch {
	case err != nil:
		fail("IdP Certificate does not parse: %v", err)
	case now.Before(cert.NotBefore):
		fail("IdP Certificate (%s) is not valid until %s.", cert.Subject.CommonName, cert.NotBefore.UTC().Format(time.DateOnly))
	case now.After(cert.NotAfter):
		fail("IdP Certificate (%s) expired on %s.", cert.Subject.CommonName, cert.NotAfter.UTC().Format(time.DateOnly))
	default:
		pass("IdP Certificate (%s) is valid until %s.", cert.Subject.CommonName, cert.NotAfter.UTC().Format(time.DateOnly))
	}

	metadataURL = strings.TrimSpace(metadataURL)
	if metadataURL == "" {
		return checks
	}
	body, err := s.fetchSAMLMetadata(ctx, metadataURL)
	if err != nil {
		fail("Could not fetch the metadata: %v", err)
		return checks
	}
	md, err := parseIdPMetadata(body)
	if err != nil {
		fail("The metadata is not IdP metadata: %v", err)
		return checks
	}
	pass("Fetched metadata for %s.", md.entityID)
	switch {
	case len(md.signingCerts) == 0:
		fail("The metadata publishes no signing certificate.")
	case cert == nil:
	case md.hasCert(cert.Raw):
		pass("IdP Certificate matches the metadata's signing certificate.")
	default:
		fail("IdP Certificate differs from the signing certificate the metadata publishes.")
	}
	if md.redirectSSO != "" {
		if md.redirectSSO == strings.TrimSpace(cfg[model.SAMLKeySSOURL]) {
			pass("IdP SSO URL matches the metadata.")
		} else {
			fail("The metadata's HTTP-Redirect SSO URL is %s.", md.redirectSSO)
		}
	}
	return checks
}

// fetchSAMLMetadata GETs rawURL with repository import's guarded client, so it
// can't reach a private address unless import.allow_local_networks allows it.
func (s *SSOService) fetchSAMLMetadata(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("the metadata URL must be an absolute http or https URL")
	}
	guard := &importGuard{allowLocal: s.importCfg.AllowLocalNetworks, maxPackBytes: samlMetadataMaxBytes, maxErrorBytes: importMaxErrorBodyBytes}
	ctx, cancel := context.WithTimeout(withImportGuard(ctx, guard), samlMetadataTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := newImportHTTPClient().Do(req)
	if err != nil {
		if f := guard.failure(); f != nil {
			return nil, metadataFetchError(f)
		}
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("it answered %s", resp.Status)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		if f := guard.failure(); f != nil {
			return nil, metadataFetchError(f)
		}
		return nil, err
	}
	return body, nil
}

func metadataFetchError(err error) error {
	var blocked *PrivateNetworkError
	if errors.As(err, &blocked) {
		return fmt.Errorf("%w; import.allow_local_networks allows it", err)
	}
	if errors.Is(err, ErrImportTooLarge) {
		return fmt.Errorf("it is larger than %d KiB", samlMetadataMaxBytes>>10)
	}
	return err
}

type idpMetadata struct {
	entityID     string
	signingCerts [][]byte
	redirectSSO  string
}

func (m idpMetadata) hasCert(der []byte) bool {
	for _, c := range m.signingCerts {
		if bytes.Equal(c, der) {
			return true
		}
	}
	return false
}

// parseIdPMetadata reads the first EntityDescriptor with an IDPSSODescriptor,
// matching elements by local name whatever prefix the IdP uses.
func parseIdPMetadata(body []byte) (idpMetadata, error) {
	doc := etree.NewDocument()
	if err := doc.ReadFromBytes(body); err != nil {
		return idpMetadata{}, err
	}
	var md idpMetadata
	for _, ed := range doc.FindElements("//EntityDescriptor") {
		idp := ed.FindElement("IDPSSODescriptor")
		if idp == nil {
			continue
		}
		md.entityID = ed.SelectAttrValue("entityID", "")
		for _, kd := range idp.SelectElements("KeyDescriptor") {
			if use := kd.SelectAttrValue("use", ""); use != "" && use != "signing" {
				continue
			}
			for _, x := range kd.FindElements(".//X509Certificate") {
				der, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(x.Text()), ""))
				if err == nil {
					md.signingCerts = append(md.signingCerts, der)
				}
			}
		}
		for _, sso := range idp.SelectElements("SingleSignOnService") {
			if sso.SelectAttrValue("Binding", "") == samlRedirectBinding {
				md.redirectSSO = sso.SelectAttrValue("Location", "")
				break
			}
		}
		return md, nil
	}
	return idpMetadata{}, errors.New("no IDPSSODescriptor")
}
