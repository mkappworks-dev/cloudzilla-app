package ssh

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/gliderlabs/ssh"
	gossh "golang.org/x/crypto/ssh"
)

func TestKeepAlive_OnlyWhileTheClientWaits(t *testing.T) {
	const idle = 300 * time.Millisecond
	for name, tc := range map[string]struct {
		work func(*readWatch)
		cut  bool
	}{
		"the server is busy":   {func(*readWatch) { time.Sleep(4 * idle) }, false},
		"the client is silent": {func(w *readWatch) { _, _ = w.Read(make([]byte, 1)) }, true},
	} {
		t.Run(name, func(t *testing.T) {
			cut := make(chan bool, 1)
			srv := &ssh.Server{IdleTimeout: idle, HostSigners: []ssh.Signer{newKey(t)}, Handler: func(s ssh.Session) {
				watch := &readWatch{r: s}
				stop := keepAlive(s, watch, idle/3)
				defer stop()
				tc.work(watch)
				cut <- s.Context().Err() != nil
			}}
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			go func() { _ = srv.Serve(ln) }()
			defer func() { _ = srv.Close() }()
			client, err := gossh.Dial("tcp", ln.Addr().String(), &gossh.ClientConfig{User: "git", HostKeyCallback: gossh.InsecureIgnoreHostKey()})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = client.Close() }()
			sess, err := client.NewSession()
			if err != nil {
				t.Fatal(err)
			}
			in, err := sess.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			defer func(c io.Closer) { _ = c.Close() }(in)
			if err := sess.Start("x"); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-cut:
				if got != tc.cut {
					t.Errorf("session ended = %v, want %v", got, tc.cut)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the session neither finished nor timed out")
			}
		})
	}
}
