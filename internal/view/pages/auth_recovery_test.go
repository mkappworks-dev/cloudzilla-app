package pages_test

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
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
			render(t, pages.RegisterComplete(view.RegisterCompleteData{CanRequest: true})),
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
	out := render(t, pages.Register(view.RegisterData{GoogleConfigured: true, FieldErrors: map[string]string{"password": "Password is required.", "username": "Username is required."}}))
	for _, want := range []string{`id="username-hint"`, `id="password-hint"`, "At least 8 characters.", "Continue with Google", `href="/auth/google"`} {
		if !strings.Contains(out, want) {
			t.Errorf("register page lacks %q", want)
		}
	}
	if strings.Contains(out, "data-field-hint") {
		t.Errorf("a data-field-hint is hidden by an error, which removes the rule the error needs")
	}
	if email := render(t, pages.RegisterEmail(view.RegisterEmailData{GoogleConfigured: true})); !strings.Contains(email, "Continue with Google") {
		t.Errorf("the email-first sign-up card needs the Google option too")
	}
}

func TestAuthPages_HideGoogleUntilItIsConfigured(t *testing.T) {
	for name, page := range map[string]func(bool) templ.Component{
		"login":    func(on bool) templ.Component { return pages.Login(view.LoginData{GoogleConfigured: on}) },
		"register": func(on bool) templ.Component { return pages.Register(view.RegisterData{GoogleConfigured: on}) },
		"register email": func(on bool) templ.Component {
			return pages.RegisterEmail(view.RegisterEmailData{GoogleConfigured: on})
		},
	} {
		for _, on := range []bool{true, false} {
			if got := strings.Contains(render(t, page(on)), "/auth/google"); got != on {
				t.Errorf("%s with Google configured=%v: link shown=%v", name, on, got)
			}
		}
	}
}

func TestDeadLinks_ShowTheInstanceContact(t *testing.T) {
	help := view.AuthContact{Contact: "help@example.test", Href: "mailto:help@example.test"}
	invite := render(t, pages.Invite(view.InviteData{Help: help}))
	signup := render(t, pages.RegisterComplete(view.RegisterCompleteData{Help: help, CanRequest: true}))
	for name, out := range map[string]string{"invite": invite, "signup": signup} {
		for _, want := range []string{"help@example.test", `href="mailto:help@example.test"`} {
			if !strings.Contains(out, want) {
				t.Errorf("%s dead end lacks %q", name, want)
			}
		}
	}
	if noContact := render(t, pages.Invite(view.InviteData{})); !strings.Contains(noContact, "hasn't published a contact address") {
		t.Errorf("with no contact the dead end says so: %s", noContact)
	}
}

func TestDeadLinks_NameTheContactForgotPasswordNames(t *testing.T) {
	for name, help := range map[string]view.AuthContact{
		"published": {Contact: "help@example.test", Href: "mailto:help@example.test"},
		"admins":    {Admins: []string{"root", "ada"}},
	} {
		for page, out := range map[string]string{
			"forgot": render(t, pages.ForgotPassword(view.ForgotPasswordData{Help: help})),
			"reset":  render(t, pages.ResetPassword(view.ResetPasswordData{Help: help, Link: model.PasswordResetLink{State: model.PasswordResetExpired}})),
			"verify": render(t, pages.VerifyEmail(view.VerifyEmailData{Help: help, Link: model.EmailVerificationLink{State: model.EmailVerificationExpired}})),
			"invite": render(t, pages.Invite(view.InviteData{Help: help})),
		} {
			want := []string{"Tell them the"}
			if help.Href != "" {
				want = append(want, `href="mailto:help@example.test"`)
			}
			for _, admin := range help.Admins {
				want = append(want, `href="/`+admin+`"`)
			}
			for _, w := range want {
				if !strings.Contains(out, w) {
					t.Errorf("%s contact: %s page lacks %q", name, page, w)
				}
			}
		}
	}
}

func TestDeadLinks_WithoutMailAskAnAdministrator(t *testing.T) {
	help := view.AuthContact{Contact: "help@example.test", Href: "mailto:help@example.test"}
	signedIn := view.BasePage{CurrentUser: &middleware.Claims{Username: "ada"}}
	pagesWithoutMail := map[string]string{
		"reset expired":     render(t, pages.ResetPassword(view.ResetPasswordData{Help: help, Link: model.PasswordResetLink{State: model.PasswordResetExpired}})),
		"reset invalid":     render(t, pages.ResetPassword(view.ResetPasswordData{Help: help, Link: model.PasswordResetLink{State: model.PasswordResetInvalid}})),
		"verify signed out": render(t, pages.VerifyEmail(view.VerifyEmailData{Help: help, Link: model.EmailVerificationLink{State: model.EmailVerificationExpired}})),
		"verify signed in":  render(t, pages.VerifyEmail(view.VerifyEmailData{BasePage: signedIn, Help: help, Link: model.EmailVerificationLink{State: model.EmailVerificationInvalid}})),
	}
	for name, out := range pagesWithoutMail {
		for _, banned := range []string{"Request a new link", "Not getting the email", "Send a new link", "Sign in to ask"} {
			if strings.Contains(out, banned) {
				t.Errorf("%s offers email the instance can't send: %q", name, banned)
			}
		}
		for _, want := range []string{"This instance can&#39;t send email", ">Ask an administrator<", `href="mailto:help@example.test"`} {
			if !strings.Contains(out, want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	}

	signup := render(t, pages.RegisterComplete(view.RegisterCompleteData{Help: help}))
	if strings.Contains(signup, "Request a new link") || strings.Contains(signup, "Not getting the email") || !strings.Contains(signup, ">Create account<") {
		t.Errorf("without mail, a dead sign-up link points at the direct sign-up form: %s", signup)
	}
}

func TestDeadLinks_ShareOneLayout(t *testing.T) {
	dead := map[string]string{
		"reset":        render(t, pages.ResetPassword(view.ResetPasswordData{CanRequest: true, Link: model.PasswordResetLink{State: model.PasswordResetInvalid}})),
		"verification": render(t, pages.VerifyEmail(view.VerifyEmailData{CanResend: true, Link: model.EmailVerificationLink{State: model.EmailVerificationInvalid}})),
		"sign-up":      render(t, pages.RegisterComplete(view.RegisterCompleteData{CanRequest: true})),
	}
	for name, out := range dead {
		if !strings.Contains(out, ">This "+name+" link isn&#39;t valid<") || !strings.Contains(out, ">Cloudzilla<") {
			t.Errorf("%s dead link lacks a heading naming the link, or the eyebrow", name)
		}
		if !strings.Contains(out, "bg-primary text-primary-foreground") {
			t.Errorf("%s dead link's next step is not the primary button", name)
		}
	}
}

func TestVerifyEmail_AdminWithoutMailVerifiesFromAdminSettings(t *testing.T) {
	out := render(t, pages.VerifyEmail(view.VerifyEmailData{
		BasePage: view.BasePage{CurrentUser: &middleware.Claims{UserID: 1, Username: "root", IsSuperadmin: true}},
		Link:     model.EmailVerificationLink{State: model.EmailVerificationInvalid},
	}))
	if !strings.Contains(out, `href="/admin/settings#email-verification"`) || strings.Contains(out, "ask an administrator") {
		t.Errorf("a superadmin is sent to an administrator instead of the admin page: %s", out)
	}
}
