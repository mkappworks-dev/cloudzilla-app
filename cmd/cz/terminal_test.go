package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeWriter(t *testing.T) {
	const (
		c1CSIText = "\u009b"
		c1OSCText = "\u009d"
		c1STText  = "\u009c"
	)
	for name, tc := range map[string]struct{ in, want string }{
		"plain Unicode":                {"naïve — 日本語 🎉\tx\n", "naïve — 日本語 🎉\tx\n"},
		"colour":                       {"a\x1b[1;31mb\x1b[0mc", "abc"},
		"cursor and private mode":      {"a\x1b[2Jb\x1b[?1049hc\x1b[>0qd", "abcd"},
		"window title, ended by BEL":   {"a\x1b]0;evil\x07b", "ab"},
		"clipboard, ended by ST":       {"a\x1b]52;c;ZXZpbA==\x1b\\b", "ab"},
		"device control":               {"a\x1bPq#0\x1b\\b", "ab"},
		"BEL ends a device control":    {"a\x1bPq\x07b", "ab"},
		"a string nobody ends":         {"a\x1b]0;evil\nnext line\n", "a\nnext line\n"},
		"a sequence in a string":       {"a\x1b]0;x\x1b[31mb", "ab"},
		"charset":                      {"a\x1b(0b\x1b#8c", "abc"},
		"reset and keypad":             {"a\x1bcb\x1b=c", "abc"},
		"a newline in a sequence":      {"a\x1b[12\nb", "a\nb"},
		"an escape in a sequence":      {"a\x1b[12\x1b[31mb", "ab"},
		"C1 as UTF-8":                  {"a" + c1CSIText + "31mb" + c1OSCText + "0;x" + c1STText + "c", "abc"},
		"C1 as one byte":               {"a\x9b31mb\x9d0;x\x9cc\x85d", "abcd"},
		"other controls":               {"a\x00\x07\x08\x0b\x0c\r\x0e\x7fb", "ab"},
		"a byte that isn't UTF-8":      {"a\xffb", "a\ufffdb"},
		"a character next to controls": {"é\x1b[31mé", "éé"},
	} {
		t.Run(name, func(t *testing.T) {
			var whole, split strings.Builder
			if n, err := (&safeWriter{w: &whole}).Write([]byte(tc.in)); err != nil || n != len(tc.in) {
				t.Fatalf("Write = %d, %v", n, err)
			}
			byByte := &safeWriter{w: &split}
			for i := range len(tc.in) {
				if _, err := byByte.Write([]byte{tc.in[i]}); err != nil {
					t.Fatal(err)
				}
			}
			if whole.String() != tc.want || split.String() != tc.want {
				t.Errorf("got %q, and %q byte by byte, want %q", whole.String(), split.String(), tc.want)
			}
		})
	}
}

func TestSafeLine(t *testing.T) {
	for in, want := range map[string]string{
		"\x1b[32mok\x1b[0m\r":      "ok",
		" 10%\r 50%\r100%":         "100%",
		" 10%\r100%\r\r\n":         "100%",
		"a\x1b]0;evil\rvisible":    "visible",
		"\x1b[30;40mhidden\x1b[0m": "hidden",
	} {
		if got := safeLine(in); got != want {
			t.Errorf("safeLine(%q) = %q, want %q", in, got, want)
		}
	}
}

const evil = "\\u001b]0;pwned\\u0007\\u001b[2J\u009b31m"

func TestNoEscapeSequenceReachesATerminal(t *testing.T) {
	routes := map[string]func(http.ResponseWriter, *http.Request){
		"GET /api/v1/repos/ada/demo/pulls/7":               reply(200, `{"number":7,"title":"T`+evil+`","body":"B`+evil+`","state":"open","author_name":"A`+evil+`","head_branch":"h`+evil+`"}`),
		"GET /api/v1/repos/ada/demo/pulls/7/reviews":       reply(200, `[]`),
		"GET /api/v1/repos/ada/demo/pulls/7/line_comments": reply(200, `[]`),
		"GET /api/v1/broken":                               reply(422, `{"error":"no`+evil+`"}`),
		"GET /raw": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "raw\x1b]0;pwned\x07\x1b[2J")
		},
	}
	h := newRepoHarness(t, routes)
	h.app.stdoutTTY = true
	h.app.stdout, h.app.stderr = &safeWriter{w: h.out}, &safeWriter{w: h.errOut}
	for _, args := range [][]string{
		{"pr", "view", "7", "-R", "ada/demo"},
		{"pr", "view", "7", "-R", "ada/demo", "--json"},
		{"api", "GET", "/api/v1/repos/ada/demo/pulls/7"},
		{"api", "GET", "/raw"},
	} {
		if err := h.run(args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if got := h.out.String(); got == "" || strings.ContainsAny(got, "\x1b\x07\u009b") {
			t.Errorf("%v printed %q", args, got)
		}
	}

	err := h.run("api", "GET", "/api/v1/broken")
	if err == nil {
		t.Fatal("want an error")
	}
	h.app.printError(err)
	if got := h.errOut.String(); got != "cz: HTTP 422: no\n" {
		t.Errorf("error = %q", got)
	}

	h.app.stdoutTTY, h.app.stdout = false, h.out
	if err := h.run("api", "GET", "/raw"); err != nil || h.out.String() != "raw\x1b]0;pwned\x07\x1b[2J\n" {
		t.Errorf("a pipe got %q (%v), want the exact bytes", h.out.String(), err)
	}
}

func TestChildProcessesGetTheRealTerminal(t *testing.T) {
	out, err := os.Create(filepath.Join(t.TempDir(), "tty"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	a := &app{stdout: &safeWriter{w: out}, stderr: &safeWriter{w: out}}
	if err := a.git(context.Background(), nil, "--version"); err != nil {
		t.Fatal(err)
	}
	if err := runEditor(context.Background(), a, "echo", "edited"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(out.Name()); !strings.HasPrefix(string(got), "git version") || !strings.HasSuffix(string(got), "edited\n") {
		t.Errorf("wrote %q", got)
	}
	if realTerminal(a.stdout) != io.Writer(out) || realTerminal(out) != io.Writer(out) {
		t.Error("a child would see a pipe")
	}
}
