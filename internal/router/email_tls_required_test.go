package router_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestSMTPTLSRequired_UnsentMailIsLoggedAndPagesAnswerAlike(t *testing.T) {
	smtp, box := testutil.FakeSMTP(t)
	smtp.TLS = true // FakeSMTP never offers STARTTLS.
	h, _, db := newVerificationRouter(t, smtp)
	suffix := testutil.UniqueSuffix(t)
	_, registered := testutil.SeedUserWithPassword(t, db, suffix, "password1")
	unknown := "nobody_" + suffix + "@test.invalid"
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM signup_tokens WHERE email IN ($1, $2)`, registered, unknown) })

	wait := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := concurrency.Wait(ctx); err != nil {
			t.Fatalf("background mail: %v", err)
		}
	}
	wait()
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	tests := []struct {
		path        string
		email       string
		wantFailure string
	}{
		{"/auth/password/forgot", registered, "password reset: request failed"},
		{"/auth/password/forgot", unknown, ""},
		{"/register", registered, "signup: request failed"},
		{"/register", unknown, "signup: request failed"},
	}
	pages := map[string]string{}
	for _, tt := range tests {
		rr := serve(h, browserRequest(http.MethodPost, tt.path, "", url.Values{"email": {tt.email}}))
		wait()
		if rr.Code != http.StatusOK {
			t.Errorf("%s for %s: status %d, want 200", tt.path, tt.email, rr.Code)
		}
		if first, seen := pages[tt.path]; seen && rr.Body.String() != first {
			t.Errorf("%s answers a registered and an unknown address differently", tt.path)
		}
		pages[tt.path] = rr.Body.String()
		logged := log.String()
		log.Reset()
		if tt.wantFailure == "" {
			continue
		}
		if !strings.Contains(logged, tt.wantFailure) || !strings.Contains(logged, "does not offer STARTTLS") {
			t.Errorf("%s for %s: log = %q, want %q and the reason", tt.path, tt.email, logged, tt.wantFailure)
		}
	}
	box.Empty(t, 100*time.Millisecond)
}
