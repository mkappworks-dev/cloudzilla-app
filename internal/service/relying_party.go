package service

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/idna"
)

// The WebAuthn identity of this instance: passkeys are made for ID and answered from Origin.
type relyingParty struct {
	ID     string
	Origin string
}

var (
	errPasskeysNeedHostname = errors.New("it is an IP address, and passkeys need a hostname")
	errPasskeysNeedHTTPS    = errors.New("it uses http, and passkeys need https except on localhost")
	errPasskeysNeedDomain   = errors.New("its hostname has no dot, and passkeys need a full domain name")
	errPasskeysNeedURL      = errors.New("it is not an http or https address with a valid hostname")
)

// Browsers read a host whose last label is a number, such as 127.1 or 0x7f000001, as an IPv4 address.
var numericLastLabel = regexp.MustCompile(`(^|\.)(\d+|0x[0-9a-f]*)$`)

var hostnames = idna.New(idna.MapForLookup(), idna.StrictDomainName(false))

func relyingPartyFor(baseURL string) (relyingParty, error) {
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return relyingParty{}, errPasskeysNeedURL
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) != nil || strings.Contains(host, ":") || numericLastLabel.MatchString(host) {
		return relyingParty{}, errPasskeysNeedHostname
	}
	if host, err = hostnames.ToASCII(host); err != nil {
		return relyingParty{}, errPasskeysNeedURL
	}
	// go-webauthn accepts no other single-label name.
	if host != "localhost" && !strings.Contains(host, ".") {
		return relyingParty{}, errPasskeysNeedDomain
	}
	if u.Scheme == "http" && host != "localhost" && !strings.HasSuffix(host, ".localhost") {
		return relyingParty{}, errPasskeysNeedHTTPS
	}
	origin := u.Scheme + "://" + host
	// A browser leaves the scheme's own port out of the origin it reports.
	if p := u.Port(); p != "" && (u.Scheme != "https" || p != "443") && (u.Scheme != "http" || p != "80") {
		origin += ":" + p
	}
	return relyingParty{ID: host, Origin: origin}, nil
}
