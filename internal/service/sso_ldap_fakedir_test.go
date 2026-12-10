package service

import (
	"net"
	"sync"
	"testing"
	"time"
)

type fakeDirEntry struct {
	password string
	memberOf []string
	uac      string
}

// fakeDir is a directory that answers binds and base-scope searches over
// one connection, as OpenLDAP and AD do, and records what it was asked.
type fakeDir struct {
	host, port string

	mu      sync.Mutex
	entries map[string]*fakeDirEntry
	// searchCode, when set, answers every search with that resultCode.
	searchCode byte
	binds      []string
	searches   []string
}

func newFakeDir(t *testing.T) *fakeDir {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	d := &fakeDir{entries: map[string]*fakeDirEntry{}}
	d.host, d.port, _ = net.SplitHostPort(ln.Addr().String())
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go d.serve(conn)
		}
	}()
	return d
}

func (d *fakeDir) add(dn, password string, uac string, memberOf ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.entries[dn] = &fakeDirEntry{password: password, memberOf: memberOf, uac: uac}
}

func (d *fakeDir) remove(dn string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.entries, dn)
}

func (d *fakeDir) setSearchCode(code byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.searchCode = code
}

func (d *fakeDir) seen() (binds, searches []string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.binds...), append([]string(nil), d.searches...)
}

func ldapReply(id int, op byte, body []byte) []byte {
	return berWrap(0x30, append(berEncodeInteger(id), berWrap(op, body)...))
}

func ldapResultBody(code byte) []byte {
	return append(berWrap(0x0a, []byte{code}), append(berEncodeOctetString(""), berEncodeOctetString("")...)...)
}

func (d *fakeDir) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	for {
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		msg, err := readLDAPResponse(conn)
		if err != nil {
			return
		}
		id, op, body, err := parseLDAPMessage(msg)
		if err != nil {
			return
		}
		switch op {
		case 0x60:
			_, _, rest, _ := berNext(body) // version
			_, name, rest, _ := berNext(rest)
			_, pw, _, _ := berNext(rest)
			d.mu.Lock()
			d.binds = append(d.binds, string(name))
			e := d.entries[string(name)]
			d.mu.Unlock()
			code := byte(49)
			if e != nil && e.password == string(pw) {
				code = 0
			}
			_, _ = conn.Write(ldapReply(id, 0x61, ldapResultBody(code)))
		case 0x63:
			_, base, _, _ := berNext(body)
			d.mu.Lock()
			d.searches = append(d.searches, string(base))
			e, code := d.entries[string(base)], d.searchCode
			var entry fakeDirEntry
			if e != nil {
				entry = *e
			}
			d.mu.Unlock()
			switch {
			case code != 0:
			case e == nil:
				code = ldapResultNoSuchObject
			default:
				var attrs []byte
				if len(entry.memberOf) > 0 {
					var vals []byte
					for _, g := range entry.memberOf {
						vals = append(vals, berEncodeOctetString(g)...)
					}
					attrs = append(attrs, berWrap(0x30, append(berEncodeOctetString("memberOf"), berWrap(0x31, vals)...))...)
				}
				if entry.uac != "" {
					attrs = append(attrs, berWrap(0x30, append(berEncodeOctetString("userAccountControl"), berWrap(0x31, berEncodeOctetString(entry.uac))...))...)
				}
				_, _ = conn.Write(ldapReply(id, 0x64, append(berEncodeOctetString(string(base)), berWrap(0x30, attrs)...)))
			}
			_, _ = conn.Write(ldapReply(id, 0x65, ldapResultBody(code)))
		default:
			return
		}
	}
}
