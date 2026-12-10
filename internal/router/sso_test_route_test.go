package router_test

import (
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretbox"
)

// countingListener accepts connections and closes them, counting each.
func countingListener(t *testing.T) (host, port string, conns *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	conns = new(atomic.Int32)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			_ = c.Close()
		}
	}()
	host, port, _ = net.SplitHostPort(ln.Addr().String())
	return host, port, conns
}

func TestSSOTest_ConfirmedAndSavesNothing(t *testing.T) {
	e := newSSOEnv(t)
	host, port, conns := countingListener(t)
	form := ldapForm(url.Values{"ldap_host": {host}, "ldap_port": {port}})

	wantStatus(t, e.send(browserRequest("POST", "/admin/sso/test", e.userTok, form), true), http.StatusForbidden)

	wrong := ldapForm(url.Values{"ldap_host": {host}, "ldap_port": {port}, "password": {"wrong"}})
	rr := e.send(browserRequest("POST", "/admin/sso/test", e.adminTok(t), wrong), true)
	if got := rr.Header().Get("HX-Retarget"); got != "#sso-ldap-test-error" {
		t.Errorf("HX-Retarget = %q", got)
	}
	bodyHas(t, rr, "incorrect")
	if n := conns.Load(); n != 0 {
		t.Errorf("an unconfirmed test made %d connections", n)
	}

	rr = e.send(browserRequest("POST", "/admin/sso/test", e.adminTok(t), form), true)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "Connected to "+net.JoinHostPort(host, port))
	if rr.Header().Get("HX-Retarget") != "" {
		t.Error("a result was retargeted, which the confirm dialog reads as a refusal")
	}
	if cfg := e.config(t, "ldap"); cfg != nil {
		t.Errorf("a test saved %+v", cfg)
	}
}

func TestSSOTest_SAMLMetadataFetchIsGuarded(t *testing.T) {
	e := newSSOEnv(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	t.Cleanup(srv.Close)

	form := url.Values{
		"provider": {"saml"}, "password": {ssoAdminPassword},
		"saml_entity_id": {"cz"}, "saml_sso_url": {"https://idp.invalid/sso"},
		"saml_acs_url": {"https://sp.invalid/auth/saml/callback"}, "saml_idp_cert": {"CERT"},
		"saml_test_metadata_url": {srv.URL + "/metadata"},
	}
	rr := e.send(browserRequest("POST", "/admin/sso/test", e.adminTok(t), form), true)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "private network address")
	if hits.Load() != 0 {
		t.Error("the metadata fetch reached a loopback server")
	}
	if cfg := e.config(t, "saml"); cfg != nil {
		t.Errorf("a test saved %+v", cfg)
	}
}

func TestSSOSave_GroupMappingAndSync(t *testing.T) {
	e := newSSOEnv(t)
	tok := e.adminTok(t)

	rr := e.send(browserRequest("POST", "/admin/sso", tok, ldapForm(url.Values{"ldap_sync_interval_minutes": {"3"}})), true)
	if got := rr.Header().Get("HX-Retarget"); got != "#sso-ldap-form-error" {
		t.Errorf("HX-Retarget = %q", got)
	}
	bodyHas(t, rr, "Sync every 0 minutes (off), or from 5")

	groups := "superadmin: cn=admins,ou=groups,dc=example"
	form := ldapForm(url.Values{"ldap_group_map": {groups}, "ldap_sync_bind_dn": {"cn=sync,dc=example"}, "ldap_sync_password": {"s3cret-sync"}})
	rr = e.send(browserRequest("POST", "/admin/sso", tok, form), false)
	bodyHas(t, rr, "A sync password needs security.secret_key")

	box, err := secretbox.New([]byte(strings.Repeat("k", secretbox.MinKeyLen)))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.SSO.WithSecrets(box)
	rr = e.send(browserRequest("POST", "/admin/sso", tok, form), false)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "SSO configuration saved.")
	cfg := e.config(t, "ldap")
	if cfg.Config[model.LDAPKeyGroupMap] != groups || cfg.Config[model.LDAPKeySyncPassword] == "" {
		t.Fatalf("stored %+v", cfg.Config)
	}

	page := e.send(browserRequest("GET", "/admin/sso", tok, nil), false).Body.String()
	if strings.Contains(page, "s3cret-sync") || strings.Contains(page, cfg.Config[model.LDAPKeySyncPassword]) {
		t.Error("the page rendered the sync password")
	}
	for _, want := range []string{"cn=admins,ou=groups,dc=example", "Saved; leave blank to keep", "A change made under Users is undone"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
}
