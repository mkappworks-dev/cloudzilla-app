package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
)

func TestImportService_StartRejectsBadInputBeforeAnyLookup(t *testing.T) {
	s := &ImportService{}
	for _, tc := range []struct {
		req ImportRequest
		err error
	}{
		{ImportRequest{CloneURL: "/srv/repos/alice/secret.git", Name: "x"}, ErrImportURL},
		{ImportRequest{CloneURL: "https://user:tok@example.com/a.git", Name: "x"}, ErrImportURLUserinfo},
		{ImportRequest{CloneURL: "https://example.com/a.git", AuthToken: "tok", Name: "x"}, ErrImportCredentials},
		{ImportRequest{CloneURL: "https://example.com/a.git", AuthUsername: "me", Name: "x"}, ErrImportCredentials},
	} {
		if _, err := s.Start(context.Background(), 1, "me", tc.req); !errors.Is(err, tc.err) {
			t.Errorf("Start(%+v) = %v, want %v", tc.req, err, tc.err)
		}
	}
}

func TestImportService_PanicFailsTheJob(t *testing.T) {
	root := t.TempDir()
	s := &ImportService{root: root}
	run := &importRun{
		job:      ImportJob{ID: "boom", UserID: 1, SourceURL: "https://example.com/a.git", Owner: "me", Name: "a", Stage: "clone"},
		progress: &importProgress{},
		ctx:      context.Background(),
	}
	dir := s.tempDir(run)

	orig := cloneImport
	t.Cleanup(func() { cloneImport = orig })
	cloneImport = func(_ context.Context, dir, _ string, _ transport.AuthMethod, _ gittransport.PackLimits, _ io.Writer, _ ...gitconfig.RefSpec) (string, error) {
		if err := os.MkdirAll(filepath.Join(dir, "objects"), 0o755); err != nil {
			t.Errorf("seed clone dir: %v", err)
		}
		panic("hostile reply")
	}

	if err := s.attempt(run); err == nil || err.Error() != "The import failed." {
		t.Errorf("attempt = %v, want %q", err, "The import failed.")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temp clone left behind: %v", err)
	}
}

func TestImportToken_NeverPrints(t *testing.T) {
	token := newImportToken("glpat-s3cret")
	var log bytes.Buffer
	slog.New(slog.NewJSONHandler(&log, nil)).Info("x", "token", token, "run", importRun{token: token})
	js, err := json.Marshal(map[string]any{"token": token})
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{log.String(), string(js), fmt.Sprintf("%v %+v %#v %s %q", token, importRun{token: token}, token, token, token)} {
		if strings.Contains(out, "s3cret") {
			t.Errorf("token leaked: %s", out)
		}
	}
}

func TestImportService_FailureNamesTheCapCrossed(t *testing.T) {
	s := &ImportService{}
	job := ImportJob{ID: "j", SourceURL: "https://example.com/a.git", Owner: "me", Name: "a"}
	for _, tc := range []struct {
		crossed *importSizeError
		want    string
	}{
		{&importSizeError{limit: 2 << 30}, "The repository is larger than this instance's limit of 2 GiB."},
		{&importSizeError{limit: 512 << 20}, "The repository is larger than this instance's limit of 512 MiB."},
		{&importSizeError{limit: importMaxRefsBytes, refs: true}, "The source advertised more refs than this instance accepts (64 MiB)."},
	} {
		got := s.failureMessage(context.Background(), job, &importGuard{tooLarge: tc.crossed}, errors.New("read failed"))
		if got != tc.want {
			t.Errorf("failureMessage = %q, want %q", got, tc.want)
		}
	}
}

func TestFormatImportLimits(t *testing.T) {
	for d, want := range map[time.Duration]string{
		30 * time.Minute: "30m", time.Hour: "1h", 90 * time.Minute: "1h30m", 45 * time.Second: "45s",
	} {
		if got := formatImportTimeout(d); got != want {
			t.Errorf("formatImportTimeout(%v) = %q, want %q", d, got, want)
		}
	}
	for n, want := range map[int64]string{2 << 30: "2 GiB", 100 << 20: "100 MiB", 1: "1 MiB"} {
		if got := formatImportBytes(n); got != want {
			t.Errorf("formatImportBytes(%d) = %q, want %q", n, got, want)
		}
	}
}
