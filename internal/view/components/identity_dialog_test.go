package components_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

func renderIdentityDialog(t *testing.T, f components.ConfirmFactors) string {
	t.Helper()
	var sb strings.Builder
	if err := components.ConfirmIdentityDialog(f).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	return sb.String()
}

func TestConfirmIdentityDialog_AsksForTheFactorsInsideTheDialog(t *testing.T) {
	out := renderIdentityDialog(t, components.ConfirmFactors{Password: true, Code: true})

	dialog, _, ok := strings.Cut(out, "</dialog>")
	if !ok || !strings.Contains(dialog, `<dialog id="cz-identity-dialog"`) {
		t.Fatalf("no #cz-identity-dialog:\n%s", out)
	}
	for _, want := range []string{
		`name="password"`,
		`name="code"`,
		"This action needs your password and a two-factor code.",
	} {
		if !strings.Contains(dialog, want) {
			t.Errorf("dialog lacks %s", want)
		}
	}
	pw := regexp.MustCompile(`<input[^>]*name="password"[^>]*>`).FindString(dialog)
	if !strings.Contains(pw, "required") {
		t.Errorf("password is optional: %s", pw)
	}
	if !regexp.MustCompile(`[\s"]w-full[\s"]`).MatchString(pw) {
		t.Errorf("password field does not span the dialog: %s", pw)
	}
	reveal := regexp.MustCompile(`<button[^>]*data-password-reveal[^>]*>`).FindString(dialog)
	for _, want := range []string{`type="button"`, `aria-label="Show password"`, `aria-pressed="false"`} {
		if !strings.Contains(reveal, want) {
			t.Errorf("show-password toggle lacks %s: %q", want, reveal)
		}
	}
}

// Inline confirm fields keep their compact field and gain no toggle.
func TestConfirmFields_InlineHasNoRevealToggle(t *testing.T) {
	var sb strings.Builder
	if err := components.ConfirmFields("x", components.ConfirmFactors{Password: true}, true).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	if out := sb.String(); strings.Contains(out, "data-password-reveal") || !strings.Contains(out, "w-56") {
		t.Errorf("inline password field changed:\n%s", out)
	}
}

func TestConfirmIdentityDialog_DisablesConfirmWhenUnavailable(t *testing.T) {
	ok := regexp.MustCompile(`<button[^>]*data-identity-ok[^>]*>`)
	disabled := regexp.MustCompile(`\sdisabled[\s>=]`)
	if btn := ok.FindString(renderIdentityDialog(t, components.ConfirmFactors{Unavailable: true})); !disabled.MatchString(btn) {
		t.Errorf("confirm button is enabled with no way to confirm: %s", btn)
	}
	if btn := ok.FindString(renderIdentityDialog(t, components.ConfirmFactors{Password: true})); btn == "" || disabled.MatchString(btn) {
		t.Errorf("confirm button missing or disabled for a password account: %q", btn)
	}
}

func TestConfirmIdentityDialog_LockedDisablesConfirmAndSaysWhen(t *testing.T) {
	until := time.Date(2030, 1, 2, 7, 42, 0, 0, time.UTC)
	out := renderIdentityDialog(t, components.ConfirmFactors{Password: true, LockedUntil: until})
	ok := regexp.MustCompile(`<button[^>]*data-identity-ok[^>]*>`).FindString(out)
	disabled := regexp.MustCompile(`\sdisabled[\s=>]`)
	if !disabled.MatchString(ok) {
		t.Errorf("Confirm is live while locked: %s", ok)
	}
	for _, want := range []string{
		"Too many incorrect passwords. Try again at",
		`<time datetime="2030-01-02T07:42:00Z" data-local-time="clock">07:42 UTC</time>`,
		`data-identity-cancel`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("locked dialog lacks %s", want)
		}
	}
	if strings.Contains(out, "or codes") {
		t.Error("a password-only account is told about codes")
	}

	open := renderIdentityDialog(t, components.ConfirmFactors{Password: true, LockedUntil: time.Now().Add(-time.Minute)})
	if ok := regexp.MustCompile(`<button[^>]*data-identity-ok[^>]*>`).FindString(open); disabled.MatchString(ok) || strings.Contains(open, "Too many incorrect") {
		t.Errorf("a lockout that has passed still shows: %s", ok)
	}
}

func TestConfirmFactors_AttemptsNamesOnlyWhatTheFormAsks(t *testing.T) {
	cases := map[string]components.ConfirmFactors{
		"passwords":          {Password: true},
		"codes":              {Code: true},
		"passwords or codes": {Password: true, Code: true},
	}
	for want, f := range cases {
		if got := f.Attempts(); got != want {
			t.Errorf("%+v: Attempts() = %q, want %q", f, got, want)
		}
	}
}

func TestConfirmIdentityDialog_LockedOffersAWayOut(t *testing.T) {
	out := renderIdentityDialog(t, components.ConfirmFactors{Password: true, LockedUntil: time.Now().Add(time.Hour)})
	for _, want := range []string{
		`<span data-identity-open hidden>Confirm it`,
		`<span data-identity-lockout>Confirming is locked</span>`,
		`form="cz-identity-signout"`,
		`href="/auth/password/forgot"`,
		`<form id="cz-identity-signout" method="POST" action="/api/auth/logout" hidden>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("locked dialog lacks %s", want)
		}
	}
}
