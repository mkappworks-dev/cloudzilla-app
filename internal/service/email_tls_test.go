package service

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

func newTestCert(t *testing.T, host string) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "fake smtp"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	if ip := net.ParseIP(host); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{host}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse certificate: %v", err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

type tlsMailServer struct {
	tls           *tls.Config
	implicit      bool
	offerSTARTTLS bool
	// Answer to STARTTLS; "" means 220 and a real handshake.
	starttlsReply string
	// After a 220 to STARTTLS, answer the handshake with bytes that aren't TLS.
	brokenHandshake bool
	// Stop answering at this command; "CONNECT" stalls before the greeting, "HANDSHAKE" before TLS.
	stallAt string
	delay   time.Duration

	port int
	stop chan struct{}
	mu   sync.Mutex
	// Each command, with "tls:" before the ones that arrived encrypted.
	cmds []string
	wire bytes.Buffer
}

type recordedConn struct {
	net.Conn
	srv *tlsMailServer
}

func (c recordedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.srv.mu.Lock()
	c.srv.wire.Write(p[:n])
	c.srv.mu.Unlock()
	return n, err
}

func (s *tlsMailServer) start(t *testing.T) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	s.port = ln.Addr().(*net.TCPAddr).Port
	s.stop = make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				defer func() { _ = conn.Close() }()
				_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
				s.serve(recordedConn{conn, s})
			})
		}
	})
	t.Cleanup(func() {
		close(s.stop)
		_ = ln.Close()
		wg.Wait()
	})
}

func (s *tlsMailServer) serve(conn net.Conn) {
	if s.stallAt == "CONNECT" {
		<-s.stop
		return
	}
	encrypted := false
	if s.implicit {
		if s.stallAt == "HANDSHAKE" {
			<-s.stop
			return
		}
		tc := tls.Server(conn, s.tls)
		if tc.Handshake() != nil {
			return
		}
		conn, encrypted = tc, true
	}
	reply := func(line string) {
		time.Sleep(s.delay)
		_, _ = io.WriteString(conn, line+"\r\n")
	}
	r := bufio.NewReader(conn)
	reply("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		verb, _, _ := strings.Cut(strings.ToUpper(line), " ")
		s.mu.Lock()
		if encrypted {
			s.cmds = append(s.cmds, "tls:"+verb)
		} else {
			s.cmds = append(s.cmds, verb)
		}
		s.mu.Unlock()
		if s.stallAt == verb {
			<-s.stop
			return
		}
		switch verb {
		case "EHLO":
			reply("250-fake")
			if s.offerSTARTTLS && !encrypted {
				reply("250-STARTTLS")
			}
			reply("250 AUTH PLAIN")
		case "STARTTLS":
			if s.starttlsReply != "" {
				reply(s.starttlsReply)
				continue
			}
			reply("220 go ahead")
			if s.brokenHandshake {
				// Sent any earlier, it could share a read with the 220 and be dropped.
				_, _ = r.ReadByte()
				_, _ = io.WriteString(conn, "this is not TLS\r\n")
				_, _ = io.Copy(io.Discard, r)
				return
			}
			if s.stallAt == "HANDSHAKE" {
				<-s.stop
				return
			}
			tc := tls.Server(conn, s.tls)
			if tc.Handshake() != nil {
				return
			}
			conn, encrypted = tc, true
			r = bufio.NewReader(conn)
		case "AUTH":
			reply("235 ok")
		case "DATA":
			reply("354 go ahead")
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
			}
			reply("250 ok")
		case "QUIT":
			reply("221 bye")
			return
		default:
			reply("250 ok")
		}
	}
}

func (s *tlsMailServer) commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.cmds)
}

func (s *tlsMailServer) mailService(requireTLS bool, roots *x509.CertPool) *EmailService {
	svc := NewEmailService(config.SMTPConfig{
		Host: "127.0.0.1", Port: s.port, Username: "mailuser", Password: "mailpass", From: "cz@test.invalid", TLS: requireTLS,
	})
	svc.timeout = 5 * time.Second
	svc.rootCAs = roots
	svc.implicitTLS = s.implicit
	return svc
}

// The deliveries below assert on what the server saw, so the server must have read everything the client sent.
func (s *tlsMailServer) deliver(t *testing.T, svc *EmailService) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- svc.Send("user@test.invalid", "subject", "private-body") }()
	select {
	case err := <-done:
		time.Sleep(50 * time.Millisecond)
		return err
	case <-time.After(8 * time.Second):
		t.Fatal("Send is still waiting after its deadline")
		return nil
	}
}

func (s *tlsMailServer) assertNoMailOnTheWire(t *testing.T) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, cmd := range s.cmds {
		if verb := strings.TrimPrefix(cmd, "tls:"); verb != "EHLO" && verb != "STARTTLS" {
			t.Errorf("the server received %s, want nothing past STARTTLS", cmd)
		}
	}
	for _, text := range []string{"AUTH PLAIN", "MAIL FROM", "user@test.invalid", "private-body"} {
		if bytes.Contains(s.wire.Bytes(), []byte(text)) {
			t.Errorf("%q was sent in the clear", text)
		}
	}
}

var (
	encryptedDelivery = []string{"tls:EHLO", "tls:AUTH", "tls:MAIL", "tls:RCPT", "tls:DATA", "tls:QUIT"}
	starttlsDelivery  = append([]string{"EHLO", "STARTTLS"}, encryptedDelivery...)
)

func TestEmailTLS_Delivers(t *testing.T) {
	cert, roots := newTestCert(t, "127.0.0.1")
	tests := []struct {
		name       string
		requireTLS bool
		srv        *tlsMailServer
		want       []string
	}{
		{"on, STARTTLS offered", true, &tlsMailServer{offerSTARTTLS: true}, starttlsDelivery},
		{"on, TLS from the start", true, &tlsMailServer{implicit: true}, encryptedDelivery},
		{"off, STARTTLS offered", false, &tlsMailServer{offerSTARTTLS: true}, starttlsDelivery},
		{"off, STARTTLS not offered", false, &tlsMailServer{}, []string{"EHLO", "AUTH", "MAIL", "RCPT", "DATA", "QUIT"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.srv.tls = &tls.Config{Certificates: []tls.Certificate{cert}}
			tt.srv.start(t)
			if err := tt.srv.deliver(t, tt.srv.mailService(tt.requireTLS, roots)); err != nil {
				t.Fatalf("Send: %v", err)
			}
			if got := tt.srv.commands(); !slices.Equal(got, tt.want) {
				t.Errorf("commands = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEmailTLS_RequiredButUnavailable_SendsNothing(t *testing.T) {
	good, goodRoots := newTestCert(t, "127.0.0.1")
	wrongHost, wrongHostRoots := newTestCert(t, "other.test.invalid")
	_, otherRoots := newTestCert(t, "127.0.0.1")
	tests := []struct {
		name    string
		srv     *tlsMailServer
		cert    tls.Certificate
		roots   *x509.CertPool
		wantErr string
	}{
		{"STARTTLS not offered", &tlsMailServer{}, good, goodRoots, "does not offer STARTTLS"},
		{"STARTTLS refused", &tlsMailServer{offerSTARTTLS: true, starttlsReply: "454 TLS not available"}, good, goodRoots, "454"},
		{"handshake fails", &tlsMailServer{offerSTARTTLS: true, brokenHandshake: true}, good, goodRoots, "does not look like a TLS handshake"},
		{"untrusted certificate", &tlsMailServer{offerSTARTTLS: true}, good, otherRoots, "certificate"},
		{"certificate for another host", &tlsMailServer{offerSTARTTLS: true}, wrongHost, wrongHostRoots, "certificate"},
		{"only TLS 1.1", &tlsMailServer{offerSTARTTLS: true, tls: &tls.Config{MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11}}, good, goodRoots, "protocol version"},
		{"TLS from the start, untrusted certificate", &tlsMailServer{implicit: true}, good, otherRoots, "certificate"},
		{"TLS from the start, certificate for another host", &tlsMailServer{implicit: true}, wrongHost, wrongHostRoots, "certificate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.srv.tls == nil {
				tt.srv.tls = &tls.Config{}
			}
			tt.srv.tls.Certificates = []tls.Certificate{tt.cert}
			tt.srv.start(t)
			err := tt.srv.deliver(t, tt.srv.mailService(true, tt.roots))
			if err == nil {
				t.Error("Send succeeded, want an error")
			} else if !strings.Contains(err.Error(), "smtp.tls") || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %q, want it to name smtp.tls and contain %q", err, tt.wantErr)
			}
			tt.srv.assertNoMailOnTheWire(t)
		})
	}
}

func TestEmailTLS_PlainServerOnImplicitTLS_SendsNothing(t *testing.T) {
	_, roots := newTestCert(t, "127.0.0.1")
	srv := &tlsMailServer{}
	srv.start(t)
	svc := srv.mailService(true, roots)
	svc.implicitTLS = true
	if err := srv.deliver(t, svc); err == nil || !strings.Contains(err.Error(), "smtp.tls") {
		t.Errorf("error = %v, want one that names smtp.tls", err)
	}
	for _, cmd := range srv.commands() {
		for _, verb := range []string{"EHLO", "AUTH", "MAIL", "DATA"} {
			if strings.HasPrefix(cmd, verb) {
				t.Errorf("the server received %s in the clear", cmd)
			}
		}
	}
}

func TestEmailTLS_StalledServerEndsAtTheDeadline(t *testing.T) {
	cert, roots := newTestCert(t, "127.0.0.1")
	tests := []struct {
		name string
		srv  *tlsMailServer
	}{
		{"before the greeting", &tlsMailServer{offerSTARTTLS: true, stallAt: "CONNECT"}},
		{"at STARTTLS", &tlsMailServer{offerSTARTTLS: true, stallAt: "STARTTLS"}},
		{"in the STARTTLS handshake", &tlsMailServer{offerSTARTTLS: true, stallAt: "HANDSHAKE"}},
		{"in the handshake from the start", &tlsMailServer{implicit: true, stallAt: "HANDSHAKE"}},
		{"after the handshake", &tlsMailServer{offerSTARTTLS: true, stallAt: "MAIL"}},
		{"a little at every step", &tlsMailServer{offerSTARTTLS: true, delay: 100 * time.Millisecond}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.srv.tls = &tls.Config{Certificates: []tls.Certificate{cert}}
			tt.srv.start(t)
			svc := tt.srv.mailService(true, roots)
			svc.timeout = 300 * time.Millisecond
			start := time.Now()
			if err := tt.srv.deliver(t, svc); err == nil {
				t.Error("Send succeeded, want a timeout")
			}
			if took := time.Since(start); took > 2*time.Second {
				t.Errorf("Send took %v with a 300ms deadline", took)
			}
		})
	}
}

func TestNewEmailService_TLSFromTheStartOnlyOnPort465(t *testing.T) {
	tests := []struct {
		port int
		tls  bool
		want bool
	}{
		{465, true, true},
		{587, true, false},
		{25, true, false},
		{465, false, false},
	}
	for _, tt := range tests {
		svc := NewEmailService(config.SMTPConfig{Host: "smtp.test.invalid", Port: tt.port, TLS: tt.tls})
		if svc.implicitTLS != tt.want {
			t.Errorf("port %d, tls %v: implicitTLS = %v, want %v", tt.port, tt.tls, svc.implicitTLS, tt.want)
		}
	}
}
