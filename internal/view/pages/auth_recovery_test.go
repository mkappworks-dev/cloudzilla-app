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
			[]string{"out of date, already used, or withdrawn", "Ask an administrator for a new invitation", ">Sign in<"},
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
		if out := dead(signedIn, true, state); !strings.Contains(out, `action="/settings/email/resend-verification"`) || !strings.Contains(out, ">Send a new link<") || !strings.Contains(out, "Send a new link below.") {
			t.Errorf("%v: a signed-in user with email available is offered Send a new link first: %s", state, out)
		}
		if out := dead(signedIn, false, state); strings.Contains(out, "Send a new link") || !strings.Contains(out, "Go to email settings") || !strings.Contains(out, "This instance can&#39;t send email") {
			t.Errorf("%v: no outgoing email means no resend button, and the page says why: %s", state, out)
		}
		if out := dead(view.BasePage{}, true, state); strings.Contains(out, "Send a new link<") || !strings.Contains(out, "Sign in to ask for a new one") {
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

func TestDeadLinks_ShowTheInstanceContact(t *testing.T) {
	help := view.AuthContact{Contact: "help@example.test", Href: "mailto:help@example.test", Admins: []string{"root"}}
	invite := render(t, pages.Invite(view.InviteData{Help: help}))
	signup := render(t, pages.RegisterComplete(view.RegisterCompleteData{Help: help}))
	for name, out := range map[string]string{"invite": invite, "signup": signup} {
		for _, want := range []string{"help@example.test", `href="mailto:help@example.test"`} {
			if !strings.Contains(out, want) {
				t.Errorf("%s dead end lacks %q", name, want)
			}
		}
	}
	noContact := render(t, pages.Invite(view.InviteData{Help: view.AuthContact{Admins: []string{"root"}}}))
	if !strings.Contains(noContact, `href="/root"`) || !strings.Contains(noContact, "hasn't published a contact address") {
		t.Errorf("with no contact the dead end names the administrators: %s", noContact)
	}
}
