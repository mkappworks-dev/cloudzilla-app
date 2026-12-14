package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestDeadLinks_GiveReasonsAndANextStep(t *testing.T) {
	cases := map[string]struct {
		out   string
		wants []string
	}{
		"invite": {
			render(t, pages.Invite(view.InviteData{})),
			[]string{"expired, been used already, or been withdrawn", "Ask an administrator for a new invitation", ">Sign in<"},
		},
		"finish sign-up": {
			render(t, pages.RegisterComplete(view.RegisterCompleteData{})),
			[]string{"expired, been used already, or been replaced", `href="/register"`, ">Request a new link<"},
		},
	}
	for name, tc := range cases {
		for _, want := range tc.wants {
			if !strings.Contains(tc.out, want) {
				t.Errorf("%s page lacks %q", name, want)
			}
		}
	}
}

func TestVerifyEmail_DeadLinkOffersResendWhenSignedIn(t *testing.T) {
	signedIn := view.BasePage{CurrentUser: &middleware.Claims{Username: "ada"}}
	dead := func(base view.BasePage, canResend bool, state model.EmailVerificationState) string {
		return render(t, pages.VerifyEmail(view.VerifyEmailData{BasePage: base, CanResend: canResend, Link: model.EmailVerificationLink{State: state}}))
	}
	for _, state := range []model.EmailVerificationState{model.EmailVerificationExpired, model.EmailVerificationInvalid} {
		if out := dead(signedIn, true, state); !strings.Contains(out, `action="/settings/email/resend-verification"`) || !strings.Contains(out, ">Resend verification email<") {
			t.Errorf("%v: a signed-in user with email available gets Resend verification email: %s", state, out)
		}
		if out := dead(signedIn, false, state); strings.Contains(out, "Resend verification email") || !strings.Contains(out, "Go to email settings") {
			t.Errorf("%v: no outgoing email means no resend button", state)
		}
		if out := dead(view.BasePage{}, true, state); strings.Contains(out, "Resend verification email") || !strings.Contains(out, "Sign in to ask for a new one") {
			t.Errorf("%v: signed out, the page says to sign in first", state)
		}
	}
}

func TestRegister_KeepsRulesBesideErrorsAndOffersGoogle(t *testing.T) {
	out := render(t, pages.Register(view.RegisterData{FieldErrors: map[string]string{"password": "Password is required.", "username": "Username is required."}}))
	for _, want := range []string{`id="username-hint"`, `id="password-hint"`, "At least 8 characters.", "Continue with Google", `href="/auth/google"`} {
		if !strings.Contains(out, want) {
			t.Errorf("register page lacks %q", want)
		}
	}
	if strings.Contains(out, "data-field-hint") {
		t.Errorf("a data-field-hint is hidden by an error, which removes the rule the error needs")
	}
	if email := render(t, pages.RegisterEmail(view.RegisterEmailData{})); !strings.Contains(email, "Continue with Google") {
		t.Errorf("the email-first sign-up card needs the Google option too")
	}
}
