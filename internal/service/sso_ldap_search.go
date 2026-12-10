package service

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	ldapResultSuccess      = 0
	ldapResultNoSuchObject = 32
)

// errLDAPNoSuchObject is the one answer that means the Directory has no such
// entry; every other failure says nothing about the account.
var errLDAPNoSuchObject = errors.New("ldap: no such object")

// ldapEntry holds an entry's attribute values, keyed by lowercased attribute type.
type ldapEntry map[string][]string

// ldapMaxSearchMessages bounds the replies read for one base-scope search:
// one entry, the done message, and referrals a server may add.
const ldapMaxSearchMessages = 16

// readEntry reads attrs of the entry at dn itself (scope baseObject), so the
// filter needs no user input.
func (c *ldapConn) readEntry(dn string, attrs ...string) (ldapEntry, error) {
	id := c.nextID()
	_ = c.conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.conn.Write(encodeLDAPSearchRequest(id, dn, attrs)); err != nil {
		return nil, fmt.Errorf("ldap write: %w", err)
	}
	var entry ldapEntry
	for range ldapMaxSearchMessages {
		resp, err := readLDAPResponse(c.conn)
		if err != nil {
			return nil, fmt.Errorf("ldap read: %w", err)
		}
		gotID, op, body, err := parseLDAPMessage(resp)
		if err != nil {
			return nil, err
		}
		if gotID != id {
			return nil, fmt.Errorf("ldap search: reply to message %d, want %d", gotID, id)
		}
		switch op {
		case 0x64: // SearchResultEntry
			if entry != nil {
				return nil, errors.New("ldap search: more than one entry for a base search")
			}
			if entry, err = parseLDAPSearchEntry(body); err != nil {
				return nil, err
			}
		case 0x73: // SearchResultReference
		case 0x65: // SearchResultDone
			code, err := parseLDAPResultCode(body)
			if err != nil {
				return nil, err
			}
			switch {
			case code == ldapResultNoSuchObject:
				return nil, errLDAPNoSuchObject
			case code != ldapResultSuccess:
				return nil, fmt.Errorf("ldap search failed: resultCode=%d", code)
			case entry == nil:
				// Success with no entry is an access-control answer, not proof the entry is gone.
				return nil, errors.New("ldap search: no entry returned")
			}
			return entry, nil
		default:
			return nil, fmt.Errorf("ldap search: unexpected protocol op %02x", op)
		}
	}
	return nil, errors.New("ldap search: too many replies")
}

// encodeLDAPSearchRequest asks for attrs of baseDN alone, with the filter
// (objectClass=*), which every entry matches.
//
//	SearchRequest ::= [APPLICATION 3] SEQUENCE {
//	    baseObject LDAPDN, scope ENUMERATED, derefAliases ENUMERATED,
//	    sizeLimit INTEGER, timeLimit INTEGER, typesOnly BOOLEAN,
//	    filter Filter, attributes AttributeSelection }
func encodeLDAPSearchRequest(msgID int, baseDN string, attrs []string) []byte {
	body := berEncodeOctetString(baseDN)
	body = append(body, berWrap(0x0a, []byte{0})...) // scope: baseObject
	body = append(body, berWrap(0x0a, []byte{0})...) // derefAliases: never
	body = append(body, berEncodeInteger(1)...)      // sizeLimit
	body = append(body, berEncodeInteger(10)...)     // timeLimit, seconds
	body = append(body, berWrap(0x01, []byte{0})...) // typesOnly: false
	body = append(body, berWrap(0x87, []byte("objectClass"))...)
	var list []byte
	for _, a := range attrs {
		list = append(list, berEncodeOctetString(a)...)
	}
	body = append(body, berWrap(0x30, list)...)
	return berWrap(0x30, append(berEncodeInteger(msgID), berWrap(0x63, body)...))
}

// berNext splits the first TLV off data. A hostile server controls these
// bytes, so every length is checked against what's there.
func berNext(data []byte) (tag byte, value, rest []byte, err error) {
	if len(data) < 2 {
		return 0, nil, nil, errors.New("ldap: truncated element")
	}
	tag = data[0]
	length, pos := int(data[1]), 2
	if length&0x80 != 0 {
		n := length & 0x7f
		if n == 0 || n > 4 || len(data) < 2+n {
			return 0, nil, nil, errors.New("ldap: bad element length")
		}
		length = 0
		for _, b := range data[2 : 2+n] {
			length = length<<8 | int(b)
		}
		pos += n
	}
	if length < 0 || len(data)-pos < length {
		return 0, nil, nil, errors.New("ldap: truncated element")
	}
	return tag, data[pos : pos+length], data[pos+length:], nil
}

func berInt(v []byte) (int, error) {
	if len(v) == 0 || len(v) > 4 || v[0]&0x80 != 0 {
		return 0, errors.New("ldap: bad integer")
	}
	n := 0
	for _, b := range v {
		n = n<<8 | int(b)
	}
	return n, nil
}

// parseLDAPMessage returns an LDAPMessage's ID, protocolOp tag and body.
func parseLDAPMessage(data []byte) (id int, op byte, body []byte, err error) {
	tag, msg, _, err := berNext(data)
	if err != nil {
		return 0, 0, nil, err
	}
	if tag != 0x30 {
		return 0, 0, nil, fmt.Errorf("ldap: message tag %02x", tag)
	}
	tag, idBytes, rest, err := berNext(msg)
	if err != nil {
		return 0, 0, nil, err
	}
	if tag != 0x02 {
		return 0, 0, nil, fmt.Errorf("ldap: message ID tag %02x", tag)
	}
	if id, err = berInt(idBytes); err != nil {
		return 0, 0, nil, err
	}
	op, body, _, err = berNext(rest)
	return id, op, body, err
}

// parseLDAPResultCode reads the resultCode that opens an LDAPResult.
func parseLDAPResultCode(body []byte) (int, error) {
	tag, v, _, err := berNext(body)
	if err != nil {
		return 0, err
	}
	if tag != 0x0a {
		return 0, errors.New("ldap missing resultCode")
	}
	return berInt(v)
}

// parseLDAPSearchEntry reads SearchResultEntry ::= SEQUENCE { objectName,
// attributes SEQUENCE OF SEQUENCE { type, vals SET OF value } }.
func parseLDAPSearchEntry(body []byte) (ldapEntry, error) {
	tag, _, rest, err := berNext(body)
	if err != nil {
		return nil, err
	}
	if tag != 0x04 {
		return nil, fmt.Errorf("ldap entry: name tag %02x", tag)
	}
	tag, attrs, _, err := berNext(rest)
	if err != nil {
		return nil, err
	}
	if tag != 0x30 {
		return nil, fmt.Errorf("ldap entry: attributes tag %02x", tag)
	}
	entry := ldapEntry{}
	for len(attrs) > 0 {
		var attr []byte
		if tag, attr, attrs, err = berNext(attrs); err != nil {
			return nil, err
		}
		if tag != 0x30 {
			return nil, fmt.Errorf("ldap entry: attribute tag %02x", tag)
		}
		tag, typ, rest, err := berNext(attr)
		if err != nil {
			return nil, err
		}
		if tag != 0x04 {
			return nil, fmt.Errorf("ldap entry: attribute type tag %02x", tag)
		}
		tag, vals, _, err := berNext(rest)
		if err != nil {
			return nil, err
		}
		if tag != 0x31 {
			return nil, fmt.Errorf("ldap entry: values tag %02x", tag)
		}
		name := strings.ToLower(string(typ))
		for len(vals) > 0 {
			var v []byte
			if tag, v, vals, err = berNext(vals); err != nil {
				return nil, err
			}
			if tag != 0x04 {
				return nil, fmt.Errorf("ldap entry: value tag %02x", tag)
			}
			entry[name] = append(entry[name], string(v))
		}
	}
	return entry, nil
}
