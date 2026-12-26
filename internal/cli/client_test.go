package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Client{Host: srv.URL, Token: "czp_secret"}
}

func TestClientSendsBearerAndReturnsBody(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer czp_secret" {
			t.Errorf("Authorization = %q", got)
		}
		if r.Header.Get("HX-Request") != "" {
			t.Error("HX-Request must not be set")
		}
		if r.URL.Path != "/api/v1/repos/" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `[]`)
	})
	resp, err := c.Do(context.Background(), "GET", "/api/v1/repos/", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(resp.Body) != "[]" {
		t.Errorf("body = %q", resp.Body)
	}
}

func TestClientErrorMapping(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		want    []string
	}{
		{"401", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(401)
		}, []string{"cz auth login"}},
		{"403 scope", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="repo:write"`)
			w.WriteHeader(403)
			_, _ = io.WriteString(w, `{"error":"insufficient_scope"}`)
		}, []string{"repo:write"}},
		{"403 no scope", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope"`)
			w.WriteHeader(403)
		}, []string{"no token scope"}},
		{"429", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "42")
			w.WriteHeader(429)
		}, []string{"42s"}},
		{"json error", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(404)
			_, _ = io.WriteString(w, `{"error":"repo not found"}`)
		}, []string{"404", "repo not found"}},
		{"redirect", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
		}, []string{"redirect", "/login"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, tt.handler)
			_, err := c.Do(context.Background(), "GET", "/api/x", nil, nil)
			if err == nil {
				t.Fatal("want error")
			}
			msg := err.Error()
			if strings.Contains(msg, "\n") {
				t.Errorf("multi-line error: %q", msg)
			}
			if strings.Contains(msg, "czp_secret") {
				t.Errorf("error leaks token: %q", msg)
			}
			for _, w := range tt.want {
				if !strings.Contains(msg, w) {
					t.Errorf("error %q lacks %q", msg, w)
				}
			}
		})
	}
}

func TestClientNetworkFailure(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	host := srv.URL
	srv.Close()
	c := &Client{Host: host, Token: "czp_secret"}
	_, err := c.Do(context.Background(), "GET", "/api/v1/user", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "cannot reach") || strings.Contains(err.Error(), "\n") {
		t.Fatalf("err = %v", err)
	}
}

func TestA404SaysWhenTheServerHasNoV1(t *testing.T) {
	for _, tc := range []struct {
		name  string
		probe int
		want  string
	}{
		{"older server", http.StatusNotFound, "older than Cloudzilla v0.12.0"},
		{"current server", http.StatusUnauthorized, "HTTP 404: repo not found"},
		{"probe refused", http.StatusTooManyRequests, "HTTP 404: repo not found"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/user" {
					if r.Header.Get("Authorization") != "" {
						t.Error("the probe sent the token, so a 404 for it could mean something else")
					}
					w.WriteHeader(tc.probe)
					return
				}
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"error":"repo not found"}`)
			})
			_, err := c.GetRepo(context.Background(), Repo{Owner: "ada", Name: "demo"})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestPullStackTellsAnOlderServerFromNoStack(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	_, err := c.PullStack(context.Background(), Repo{Owner: "ada", Name: "demo"}, 1)
	var noV1 *NoV1Error
	if !errors.As(err, &noV1) {
		t.Errorf("err = %v, want NoV1Error", err)
	}
}

func TestA404IsNotProbedOnceV1Answered(t *testing.T) {
	probes := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/user":
			probes++
			w.WriteHeader(http.StatusUnauthorized)
		case "/api/v1/repos/ada/demo":
			_, _ = io.WriteString(w, `{"name":"demo"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	if _, err := c.GetRepo(context.Background(), Repo{Owner: "ada", Name: "demo"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PullStack(context.Background(), Repo{Owner: "ada", Name: "demo"}, 1); err != nil || probes != 0 {
		t.Errorf("err = %v, probes = %d; want none of either", err, probes)
	}
}

func TestCurrentUser(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/user" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"id":7,"username":"ada"}`)
	})
	u, err := c.CurrentUser(context.Background())
	if err != nil || u.ID != 7 || u.Username != "ada" {
		t.Fatalf("u=%+v err=%v", u, err)
	}
}

func TestNormalizeHost(t *testing.T) {
	for in, want := range map[string]string{
		"git.example.com":          "https://git.example.com",
		"https://git.example.com/": "https://git.example.com",
		"http://localhost:8080":    "http://localhost:8080",
	} {
		if got := NormalizeHost(in); got != want {
			t.Errorf("NormalizeHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolvePrefersEnv(t *testing.T) {
	st := &Store{Keyring: newFakeKeyring(), Path: t.TempDir() + "/c.json"}
	_, _ = st.Save(Credentials{Host: "https://stored", Token: "stored-tok"})
	env := func(k string) string {
		return map[string]string{"CZ_HOST": "env.example", "CZ_TOKEN": "env-tok"}[k]
	}
	cr, src, err := Resolve(env, st)
	if err != nil || cr.Host != "https://env.example" || cr.Token != "env-tok" || src != SourceEnv {
		t.Fatalf("cr=%+v src=%q err=%v", cr, src, err)
	}
	cr, src, err = Resolve(func(string) string { return "" }, st)
	if err != nil || cr.Token != "stored-tok" || src == SourceEnv {
		t.Fatalf("cr=%+v src=%q err=%v", cr, src, err)
	}
	empty := &Store{Keyring: newFakeKeyring(), Path: t.TempDir() + "/c.json"}
	if _, _, err := Resolve(func(string) string { return "" }, empty); err != ErrNotLoggedIn {
		t.Fatalf("err = %v", err)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestStreamHasNeitherTheTimeoutNorTheCapOfDo(t *testing.T) {
	const size = maxBody + 1<<20
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		if err != nil || n != size || r.ContentLength != size {
			t.Errorf("the server read %d of %d: %v", n, r.ContentLength, err)
		}
		time.Sleep(150 * time.Millisecond)
		_, _ = io.CopyN(w, zeros{}, size)
	})
	c.HTTP = &http.Client{Timeout: 50 * time.Millisecond}
	res, err := c.Stream(t.Context(), "POST", "/x", io.LimitReader(zeros{}, size), size, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if n, err := io.Copy(io.Discard, res.Body); err != nil || n != size {
		t.Errorf("read %d: %v", n, err)
	}
}

func TestStreamReportsAnAnswerSentBeforeTheBodyWasRead(t *testing.T) {
	for _, expect := range []http.Header{nil, {"Expect": {"100-continue"}}} {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.CopyN(io.Discard, r.Body, 1024)
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":"already there"}`)
		})
		res, err := c.Stream(t.Context(), "POST", "/x", io.LimitReader(zeros{}, 64<<20), 64<<20, expect)
		var e *Error
		if res != nil || !errors.As(err, &e) || e.Status != http.StatusConflict || !strings.Contains(e.Msg, "already there") {
			t.Errorf("err = %v", err)
		}
	}
}

func TestStreamNeverFollowsARedirect(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/x" {
			t.Error("followed the redirect")
		}
		http.Redirect(w, r, "/login", http.StatusFound)
	})
	if _, err := c.Stream(t.Context(), "GET", "/x", nil, 0, nil); err == nil || !strings.Contains(err.Error(), "redirect (302) to /login") {
		t.Errorf("err = %v", err)
	}
}
