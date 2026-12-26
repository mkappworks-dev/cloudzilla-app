package service

import (
	"errors"
	"testing"
)

func TestRelyingPartyFor(t *testing.T) {
	for _, c := range []struct {
		base, id, origin string
		err              error
	}{
		{"https://git.example.com", "git.example.com", "https://git.example.com", nil},
		{"https://git.example.com/", "git.example.com", "https://git.example.com", nil},
		{"https://Git.Example.COM/forge", "git.example.com", "https://git.example.com", nil},
		{"https://git.example.com:443", "git.example.com", "https://git.example.com", nil},
		{"https://git.example.com:8443", "git.example.com", "https://git.example.com:8443", nil},
		{"https://git_1.example.com", "git_1.example.com", "https://git_1.example.com", nil},
		{"https://bücher.example", "xn--bcher-kva.example", "https://xn--bcher-kva.example", nil},
		{"http://localhost:8080", "localhost", "http://localhost:8080", nil},
		{"http://localhost:80", "localhost", "http://localhost", nil},
		{"http://cz.localhost:8080", "cz.localhost", "http://cz.localhost:8080", nil},
		{"http://git.example.com", "", "", errPasskeysNeedHTTPS},
		{"https://forge", "", "", errPasskeysNeedDomain},
		{"http://notlocalhost.example", "", "", errPasskeysNeedHTTPS},
		{"http://127.0.0.1:8080", "", "", errPasskeysNeedHostname},
		{"https://192.168.1.4", "", "", errPasskeysNeedHostname},
		{"https://127.1", "", "", errPasskeysNeedHostname},
		{"https://0x7f000001", "", "", errPasskeysNeedHostname},
		{"https://[::1]:8443", "", "", errPasskeysNeedHostname},
		{"", "", "", errPasskeysNeedURL},
		{"git.example.com", "", "", errPasskeysNeedURL},
		{"ftp://git.example.com", "", "", errPasskeysNeedURL},
	} {
		rp, err := relyingPartyFor(c.base)
		if !errors.Is(err, c.err) || rp.ID != c.id || rp.Origin != c.origin {
			t.Errorf("%q: got %+v, %v; want %q %q %v", c.base, rp, err, c.id, c.origin, c.err)
		}
		svc := NewPasskeyService(nil, nil, nil, c.base)
		if svc.Available() != (c.err == nil) || (svc.OffReason() == "") != (c.err == nil) {
			t.Errorf("%q: available = %v, reason = %q", c.base, svc.Available(), svc.OffReason())
		}
	}
}
