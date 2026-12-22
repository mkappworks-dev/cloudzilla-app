package service

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func (s *SSOService) AuthenticateLDAP(ctx context.Context, username, password string) (*model.User, string, error) {
	if !s.siteSetting.AllowLogin(ctx) {
		return nil, "", ErrLoginDisabled
	}

	cfg, err := s.store.GetByProvider(ctx, "ldap")
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "", fmt.Errorf("ldap sso not configured")
		}
		return nil, "", fmt.Errorf("ldap sso config lookup: %w", err)
	}
	if !cfg.Enabled {
		return nil, "", fmt.Errorf("ldap sso is disabled")
	}

	host := cfg.Config[model.LDAPKeyHost]
	port := cfg.Config[model.LDAPKeyPort]
	if port == "" {
		port = "389"
	}
	bindDNTmpl := cfg.Config[model.LDAPKeyBindDNTmpl]
	if host == "" || bindDNTmpl == "" {
		return nil, "", fmt.Errorf("ldap config incomplete: host and bind_dn_tmpl required")
	}

	// Escaped per RFC 4514 to prevent LDAP injection via DN special characters.
	bindDN := fmt.Sprintf(bindDNTmpl, escapeLDAPDN(username))
	addr := net.JoinHostPort(host, port)

	conn, err := dialLDAP(addr, ldapUseTLS(cfg.Config))
	if err != nil {
		return nil, "", fmt.Errorf("ldap authentication failed: %w", err)
	}
	if err := conn.bind(bindDN, password); err != nil {
		conn.Close()
		return nil, "", fmt.Errorf("ldap authentication failed: %w", err)
	}
	// The saved map was checked when saved; a parse error here means nothing is mapped.
	rules, _ := parseLDAPGroupMap(cfg.Config[model.LDAPKeyGroupMap])
	var role ldapRole
	var roleErr error
	if len(rules) > 0 {
		role, roleErr = s.directoryRole(cfg.Config, rules, conn, bindDN)
	}
	conn.Close()

	// The bind DN is the account's stable SSO ID.
	allowReg := s.siteSetting.AllowRegistration(ctx)
	u, token, err := s.findOrProvisionUser(ctx, "ldap", bindDN, username, username+"@ldap.local", allowReg)
	if err != nil || len(rules) == 0 {
		return u, token, err
	}
	// A failed lookup must not lock anyone out, nor change a role on no evidence.
	if roleErr != nil {
		slog.Warn("ldap sign-in: group lookup failed; role unchanged", "user", u.Username, "error", roleErr)
		return u, token, nil
	}
	changed, err := s.applyLDAPRole(ctx, u.ID, u.Username, u.IsSuperadmin, role, "sign-in")
	if err != nil {
		slog.Error("ldap sign-in: role change failed", "user", u.Username, "error", err)
		return u, token, nil
	}
	if !changed {
		return u, token, nil
	}
	u.IsSuperadmin = role.superadmin
	token, err = s.generateJWT(u)
	return u, token, err
}

// Binds as bindDN, the identity an LDAP account signs in with.
func (s *SSOService) CheckLDAPPassword(ctx context.Context, bindDN, password string) error {
	if bindDN == "" || password == "" {
		return fmt.Errorf("ldap password check: missing bind DN or password")
	}
	cfg, err := s.store.GetByProvider(ctx, "ldap")
	if err != nil {
		return fmt.Errorf("ldap sso config lookup: %w", err)
	}
	if !cfg.Enabled {
		return fmt.Errorf("ldap sso is disabled")
	}
	port := cfg.Config[model.LDAPKeyPort]
	if port == "" {
		port = "389"
	}
	return bindLDAP(net.JoinHostPort(cfg.Config[model.LDAPKeyHost], port), bindDN, password, cfg.Config[model.LDAPKeyUseTLS] == "true")
}

// Escapes per RFC 4514: , = + < > # ; \ " get a leading backslash, control characters are hex-escaped as
// \XX, and leading and trailing spaces are escaped.
func escapeLDAPDN(s string) string {
	runes := []rune(s)
	var b strings.Builder
	for i, c := range runes {
		switch {
		case c == 0:
			b.WriteString("\\00")
		case c == '\\':
			b.WriteString("\\\\")
		case c == '"':
			b.WriteString("\\\"")
		case c == ',' || c == '=' || c == '+' || c == '<' || c == '>' || c == '#' || c == ';':
			b.WriteByte('\\')
			b.WriteRune(c)
		case c == ' ' && (i == 0 || i == len(runes)-1):
			b.WriteString("\\ ")
		case c < 0x20 || c == 0x7f:
			fmt.Fprintf(&b, "\\%02X", c)
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// Nil means the system roots. Only tests set it.
var ldapRootCAs *x509.CertPool

func bindLDAP(addr, dn, password string, useTLS bool) error {
	c, err := dialLDAP(addr, useTLS)
	if err != nil {
		return err
	}
	defer c.Close()
	return c.bind(dn, password)
}

// One LDAPv3 session: a dial, then binds and searches in turn.
type ldapConn struct {
	conn  net.Conn
	msgID int
}

func dialLDAP(addr string, useTLS bool) (*ldapConn, error) {
	var conn net.Conn
	var err error
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if useTLS {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: ldapRootCAs})
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return nil, fmt.Errorf("ldap dial: %w", err)
	}
	return &ldapConn{conn: conn}, nil
}

func (c *ldapConn) Close() { _ = c.conn.Close() }

func (c *ldapConn) nextID() int {
	c.msgID++
	return c.msgID
}

func (c *ldapConn) bind(dn, password string) error {
	// RFC 4513 §5.1.2: a DN with an empty password is an "unauthenticated" bind, which some servers accept.
	if password == "" {
		return errors.New("ldap bind: empty password")
	}
	_ = c.conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.conn.Write(encodeLDAPBindRequest(c.nextID(), dn, password)); err != nil {
		return fmt.Errorf("ldap write: %w", err)
	}
	resp, err := readLDAPResponse(c.conn)
	if err != nil {
		return fmt.Errorf("ldap read: %w", err)
	}
	return parseLDAPBindResponse(resp)
}

// LDAPMessage ::= SEQUENCE { messageID INTEGER, protocolOp BindRequest }
// BindRequest ::= [APPLICATION 0] SEQUENCE { version INTEGER, name LDAPDN, authentication AuthenticationChoice }
func encodeLDAPBindRequest(msgID int, dn, password string) []byte {
	version := berEncodeInteger(3)
	name := berEncodeOctetString(dn)
	simpleAuth := berEncodeContextPrimitive(0, []byte(password)) // [0] OCTET STRING

	bindBody := append(version, name...)
	bindBody = append(bindBody, simpleAuth...)

	bindReq := berWrap(0x60, bindBody) // 0x60 = APPLICATION CONSTRUCTED 0

	msgIDBytes := berEncodeInteger(msgID)
	msgBody := append(msgIDBytes, bindReq...)
	return berWrap(0x30, msgBody) // 0x30 = UNIVERSAL CONSTRUCTED SEQUENCE
}

// n must not be negative.
func berEncodeInteger(n int) []byte {
	return berWrap(0x02, berIntegerBytes(n))
}

// The fewest two's-complement bytes, so 128 takes a leading zero rather than reading as -128.
func berIntegerBytes(n int) []byte {
	b := []byte{byte(n)}
	for n > 0x7f || b[0]&0x80 != 0 {
		n >>= 8
		b = append([]byte{byte(n)}, b...)
		if n == 0 {
			break
		}
	}
	return b
}

func berEncodeOctetString(s string) []byte {
	return berWrap(0x04, []byte(s))
}

func berEncodeContextPrimitive(tag byte, value []byte) []byte {
	return berWrap(0x80|tag, value) // 0x80 = context-specific primitive
}

func berWrap(tag byte, value []byte) []byte {
	l := len(value)
	var lenBytes []byte
	if l < 128 {
		lenBytes = []byte{byte(l)}
	} else if l < 256 {
		lenBytes = []byte{0x81, byte(l)}
	} else {
		lenBytes = []byte{0x82, byte(l >> 8), byte(l)}
	}
	result := []byte{tag}
	result = append(result, lenBytes...)
	result = append(result, value...)
	return result
}

// Caps one message, which a hostile server could otherwise declare as 4 GiB for us to allocate. An entry with a
// thousand memberOf values fits in a tenth of it.
const ldapMaxResponseBytes = 1 << 20

func readLDAPResponse(conn net.Conn) ([]byte, error) {
	header := make([]byte, 2)
	if _, err := io.ReadFull(conn, header); err != nil {
		return nil, fmt.Errorf("read header: %w", err)
	}
	length := int(header[1])
	// The additional length bytes of long-form BER.
	var lenBuf []byte
	if length&0x80 != 0 {
		numBytes := length & 0x7f
		if numBytes > 4 {
			return nil, fmt.Errorf("ldap response length too large")
		}
		lenBuf = make([]byte, numBytes)
		if _, err := io.ReadFull(conn, lenBuf); err != nil {
			return nil, fmt.Errorf("read length bytes: %w", err)
		}
		length = 0
		for _, b := range lenBuf {
			length = length<<8 | int(b)
		}
	}
	if length > ldapMaxResponseBytes {
		return nil, fmt.Errorf("ldap response of %d bytes is too large", length)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(conn, body); err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	// lenBuf must be part of the TLV, or the parser misreads responses over 127 bytes.
	result := make([]byte, 0, 2+len(lenBuf)+length)
	result = append(result, header...)
	result = append(result, lenBuf...)
	result = append(result, body...)
	return result, nil
}

func parseLDAPBindResponse(data []byte) error {
	// data is SEQUENCE { INTEGER(msgID), [APPLICATION 1] SEQUENCE { ENUM(resultCode), ... } }.
	if len(data) < 2 {
		return fmt.Errorf("ldap response too short")
	}
	pos := 2
	if data[1]&0x80 != 0 {
		pos += int(data[1] & 0x7f)
	}
	if pos >= len(data) {
		return fmt.Errorf("ldap response truncated after outer sequence")
	}
	if pos+2 > len(data) {
		return fmt.Errorf("ldap response truncated at messageID")
	}
	pos += 2 + int(data[pos+1])
	if pos+2 > len(data) {
		return fmt.Errorf("ldap response truncated at protocol op")
	}
	if data[pos] != 0x61 {
		return fmt.Errorf("ldap unexpected protocol op tag: %02x", data[pos])
	}
	pos += 2
	if data[pos-1]&0x80 != 0 {
		pos += int(data[pos-1] & 0x7f)
	}
	if pos+3 > len(data) || data[pos] != 0x0a {
		return fmt.Errorf("ldap missing resultCode")
	}
	resultCode := int(data[pos+2])
	if resultCode != 0 {
		return fmt.Errorf("ldap bind failed: resultCode=%d", resultCode)
	}
	return nil
}
