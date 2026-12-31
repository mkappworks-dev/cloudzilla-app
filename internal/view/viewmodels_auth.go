package view

import "github.com/mkappworks-dev/cloudzilla-app/internal/model"

type LoginData struct {
	BasePage
	Error             string
	LDAPEnabled       bool
	SAMLEnabled       bool
	GoogleConfigured  bool
	AllowRegistration bool
	Notice            string
	Email             string
	PasswordError     string
	// Next is unvalidated; handlers must run it through safeNextPath before redirecting.
	Next string
	// PasskeyOrigin is empty while passkeys are off.
	PasskeyOrigin string
}

type RegisterData struct {
	BasePage
	GoogleConfigured bool
	Username         string
	Email            string
	FieldErrors      map[string]string
}

type SetupData struct {
	BasePage
	Error      string
	AskContact bool
}

type AuthContact struct {
	Contact string
	Href    string
	// Admins names who to ask when nothing is published. Set only while the instance can't send email.
	Admins []string
}

type InviteData struct {
	BasePage
	Invitation *model.Invitation
	Error      string
	Help       AuthContact
}

type TOTPVerifyPageData struct {
	BasePage
	Error string
	Next  string
	// PasskeyOrigin is empty unless the account has a passkey that works here.
	PasskeyOrigin string
	BackupCode    bool
}

type VerifyEmailData struct {
	BasePage
	Link      model.EmailVerificationLink
	Token     string
	CanResend bool
	Help      AuthContact
}

type RegisterEmailData struct {
	BasePage
	GoogleConfigured bool
	Email            string
	Error            string
}

type RegisterCheckInboxData struct {
	BasePage
}

type RegisterCompleteData struct {
	BasePage
	Signup     *model.SignupToken
	Username   string
	Error      string
	Help       AuthContact
	CanRequest bool
}

// Sent replaces the form with the page every valid address gets.
type ForgotPasswordData struct {
	BasePage
	Available bool
	Help      AuthContact
	Sent      bool
	Email     string
	Error     string
}

type ResetPasswordData struct {
	BasePage
	Link       model.PasswordResetLink
	Error      string
	CanRequest bool
	Help       AuthContact
	Token      string
	// PasskeyOrigin is empty unless a passkey can stand in for the two-factor code.
	PasskeyOrigin string
}

const (
	UnsubscribeConfirm = "confirm"
	UnsubscribeDone    = "done"
	UnsubscribeInvalid = "invalid"
)

type UnsubscribeData struct {
	BasePage
	State string
	Token string
	// Thread is "owner/repo#N", or empty when the link turns off all notification email.
	Thread string
}
