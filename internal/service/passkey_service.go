package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	PasskeyChallengeTTL = 5 * time.Minute
	maxPasskeyName      = 100
)

var (
	ErrPasskeysOff        = errors.New("passkeys aren't available on this instance")
	ErrPasskeyFailed      = errors.New("the passkey wasn't accepted")
	ErrPasskeyUnsupported = errors.New("this security key can't store a passkey, or can't check that it's you with a PIN or fingerprint")
	ErrPasskeyName        = fmt.Errorf("a passkey name needs 1 to %d characters", maxPasskeyName)
	ErrNoPasskeys         = errors.New("this account has no passkey for this address")
	ErrPasskeyExists      = store.ErrPasskeyExists
	ErrPasskeyLimit       = store.ErrPasskeyLimit
	ErrPasskeyNotFound    = store.ErrPasskeyNotFound
)

// PasskeyService runs the WebAuthn ceremonies. It never starts a session: callers decide what a verified passkey is
// worth.
type PasskeyService struct {
	store   *store.PasskeyStore
	users   *store.UserStore
	audit   *AuditService
	notices *EmailService
	rp      relyingParty
	wa      *webauthn.WebAuthn
	off     error
}

func NewPasskeyService(s *store.PasskeyStore, users *store.UserStore, audit *AuditService, baseURL string) *PasskeyService {
	svc := &PasskeyService{store: s, users: users, audit: audit}
	if svc.rp, svc.off = relyingPartyFor(baseURL); svc.off != nil {
		return svc
	}
	timeout := webauthn.TimeoutConfig{Enforce: true, Timeout: PasskeyChallengeTTL, TimeoutUVD: PasskeyChallengeTTL}
	svc.wa, svc.off = webauthn.New(&webauthn.Config{
		RPID:                  svc.rp.ID,
		RPDisplayName:         "Cloudzilla",
		RPOrigins:             []string{svc.rp.Origin},
		AttestationPreference: protocol.PreferNoAttestation,
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			RequireResidentKey: protocol.ResidentKeyRequired(),
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			UserVerification:   protocol.VerificationRequired,
		},
		Timeouts: webauthn.TimeoutsConfig{Login: timeout, Registration: timeout},
		// Password managers answer extensions nobody asked for, and none of them is read here.
		ExtensionsUnsolicitedOutputPolicy: protocol.UnsolicitedOutputPolicyIgnore,
	})
	return svc
}

func (s *PasskeyService) WithSecurityNotices(e *EmailService) *PasskeyService {
	s.notices = e
	return s
}

func (s *PasskeyService) Available() bool { return s.off == nil }

// OffReason says what is wrong with server.base_url, or is empty while passkeys are available.
func (s *PasskeyService) OffReason() string {
	if s.off == nil {
		return ""
	}
	return s.off.Error()
}

// Origin is the only address passkeys work at.
func (s *PasskeyService) Origin() string { return s.rp.Origin }

func (s *PasskeyService) Host() string { return s.rp.ID }

// Usable reports whether the passkey was made for this instance's current hostname.
func (s *PasskeyService) Usable(p model.Passkey) bool { return s.Available() && p.RPID == s.rp.ID }

// MadeElsewhere counts the instance's passkeys that a changed server.base_url left unusable, and names their hostnames.
func (s *PasskeyService) MadeElsewhere(ctx context.Context) (int, []string, error) {
	if !s.Available() {
		return 0, nil, nil
	}
	return s.store.CountElsewhere(ctx, s.rp.ID)
}

func (s *PasskeyService) List(ctx context.Context, userID int64) ([]model.Passkey, error) {
	return s.store.ListByUser(ctx, userID)
}

func (s *PasskeyService) HasUsable(ctx context.Context, userID int64) (bool, error) {
	if !s.Available() {
		return false, nil
	}
	keys, err := s.store.ListByUser(ctx, userID)
	return slices.ContainsFunc(keys, s.Usable), err
}

// SignInProvider is the directory the account belongs to, "ldap" or "saml", or empty. A passkey never signs such an
// account in: that would skip the directory's own check and its role mapping.
func (s *PasskeyService) SignInProvider(ctx context.Context, userID int64) (string, error) {
	provider, _, err := s.users.SSOLink(ctx, userID)
	return provider, err
}

type passkeyUser struct {
	handle        []byte
	name, display string
	credentials   []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte                         { return u.handle }
func (u passkeyUser) WebAuthnName() string                       { return u.name }
func (u passkeyUser) WebAuthnDisplayName() string                { return u.display }
func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential { return u.credentials }

func (s *PasskeyService) user(ctx context.Context, userID int64) (passkeyUser, []model.Passkey, error) {
	fresh := make([]byte, 32)
	if _, err := rand.Read(fresh); err != nil {
		return passkeyUser{}, nil, fmt.Errorf("generate passkey handle: %w", err)
	}
	handle, err := s.store.EnsureHandle(ctx, userID, fresh)
	if err != nil {
		return passkeyUser{}, nil, err
	}
	keys, err := s.store.ListByUser(ctx, userID)
	if err != nil {
		return passkeyUser{}, nil, err
	}
	u := passkeyUser{handle: handle}
	for _, k := range keys {
		if s.Usable(k) {
			u.credentials = append(u.credentials, webauthnCredential(k))
		}
	}
	return u, keys, nil
}

func webauthnCredential(p model.Passkey) webauthn.Credential {
	c := webauthn.Credential{
		ID:        p.CredentialID,
		PublicKey: p.PublicKey,
		Flags: webauthn.CredentialFlags{
			UserPresent: true, UserVerified: true, BackupEligible: p.BackupEligible, BackupState: p.BackupState,
		},
		Authenticator: webauthn.Authenticator{AAGUID: p.AAGUID, SignCount: p.SignCount},
	}
	for _, t := range p.Transports {
		c.Transport = append(c.Transport, protocol.AuthenticatorTransport(t))
	}
	return c
}

// BeginAdd's caller has confirmed the user, so the challenge stands for that confirmation.
func (s *PasskeyService) BeginAdd(ctx context.Context, userID int64) (*protocol.CredentialCreation, error) {
	if !s.Available() {
		return nil, ErrPasskeysOff
	}
	account, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	u, keys, err := s.user(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(keys) >= model.MaxPasskeysPerUser {
		return nil, ErrPasskeyLimit
	}
	u.name, u.display = account.Username, account.Name
	if u.display == "" {
		u.display = account.Username
	}
	options, session, err := s.wa.BeginRegistration(u,
		webauthn.WithExclusions(webauthn.Credentials(u.credentials).CredentialDescriptors()),
		webauthn.WithExtensions(webauthn.WithExtensionCredProps()))
	if err != nil {
		return nil, fmt.Errorf("begin passkey registration: %w", err)
	}
	return options, s.putChallenge(ctx, model.PasskeyRegister, userID, "", session)
}

func (s *PasskeyService) FinishAdd(ctx context.Context, userID int64, name string, answer []byte) (*model.Passkey, error) {
	if !s.Available() {
		return nil, ErrPasskeysOff
	}
	name, err := passkeyName(name)
	if err != nil {
		return nil, err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(answer)
	if err != nil {
		return nil, refusePasskey(model.PasskeyRegister, userID, err)
	}
	challenge := parsed.Response.CollectedClientData.Challenge
	session, err := s.sessionOf(ctx, s.store.PeekChallenge, model.PasskeyRegister, userID, "", challenge)
	if err != nil {
		return nil, err
	}
	u := passkeyUser{handle: session.UserID}
	if !parsed.Response.AttestationObject.AuthData.Flags.HasUserVerified() {
		return nil, ErrPasskeyUnsupported
	}
	cred, err := s.wa.CreateCredential(u, *session, parsed)
	if err != nil {
		return nil, refusePasskey(model.PasskeyRegister, userID, err)
	}
	if cred.Extensions.RK != nil && !*cred.Extensions.RK {
		return nil, ErrPasskeyUnsupported
	}
	p := &model.Passkey{
		UserID: userID, CredentialID: cred.ID, PublicKey: cred.PublicKey, SignCount: cred.Authenticator.SignCount,
		AAGUID: cred.Authenticator.AAGUID, Transports: knownTransports(cred.Transport),
		BackupEligible: cred.Flags.BackupEligible, BackupState: cred.Flags.BackupState, RPID: s.rp.ID, Name: name,
	}
	err = s.store.Create(ctx, p, sha256HexOf(challenge))
	if errors.Is(err, store.ErrPasskeyChallengeGone) {
		return nil, refusePasskey(model.PasskeyRegister, userID, err)
	}
	if err != nil {
		return nil, err
	}
	notifySecurityChange(s.notices, s.users, userID, "passkey_add", passkeyAddedNotice(p.Name))
	return p, nil
}

// The browser reports these unsigned, so anything unknown is dropped.
func knownTransports(in []protocol.AuthenticatorTransport) []string {
	known := []protocol.AuthenticatorTransport{protocol.USB, protocol.NFC, protocol.BLE, protocol.SmartCard, protocol.Hybrid, protocol.Internal}
	var out []string
	for _, t := range known {
		if slices.Contains(in, t) {
			out = append(out, string(t))
		}
	}
	return out
}

func passkeyName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || strings.ContainsRune(name, 0) || utf8.RuneCountInString(name) > maxPasskeyName {
		return "", ErrPasskeyName
	}
	return name, nil
}

func (s *PasskeyService) Rename(ctx context.Context, userID, id int64, name string) error {
	name, err := passkeyName(name)
	if err != nil {
		return err
	}
	return s.store.Rename(ctx, userID, id, name)
}

// Remove works while passkeys are off too, and returns the removed passkey's name.
func (s *PasskeyService) Remove(ctx context.Context, userID, id int64) (string, error) {
	name, err := s.store.Delete(ctx, userID, id)
	if err != nil {
		return "", err
	}
	notifySecurityChange(s.notices, s.users, userID, "passkey_remove", passkeyRemovedNotice(name))
	return name, nil
}

// BeginSignIn also returns a nonce for the browser to keep: the answer counts only together with it, so an answer
// can't be planted in someone else's browser.
func (s *PasskeyService) BeginSignIn(ctx context.Context) (*protocol.CredentialAssertion, string, error) {
	if !s.Available() {
		return nil, "", ErrPasskeysOff
	}
	options, session, err := s.wa.BeginDiscoverableLogin()
	if err != nil {
		return nil, "", fmt.Errorf("begin passkey sign-in: %w", err)
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, "", fmt.Errorf("generate passkey nonce: %w", err)
	}
	nonce := base64.RawURLEncoding.EncodeToString(raw)
	return options, nonce, s.putChallenge(ctx, model.PasskeySignIn, 0, sha256HexOf(nonce), session)
}

// FinishSignIn returns the passkey, whose UserID is who signed in.
func (s *PasskeyService) FinishSignIn(ctx context.Context, nonce string, answer []byte) (*model.Passkey, error) {
	return s.verify(ctx, model.PasskeySignIn, 0, sha256HexOf(nonce), answer)
}

// BeginCheck starts a ceremony that proves userID is present.
func (s *PasskeyService) BeginCheck(ctx context.Context, purpose model.PasskeyPurpose, userID int64) (*protocol.CredentialAssertion, error) {
	if !s.Available() {
		return nil, ErrPasskeysOff
	}
	u, _, err := s.user(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(u.credentials) == 0 {
		return nil, ErrNoPasskeys
	}
	options, session, err := s.wa.BeginLogin(u)
	if err != nil {
		return nil, fmt.Errorf("begin passkey check: %w", err)
	}
	return options, s.putChallenge(ctx, purpose, userID, "", session)
}

func (s *PasskeyService) Check(ctx context.Context, purpose model.PasskeyPurpose, userID int64, answer string) error {
	_, err := s.verify(ctx, purpose, userID, "", []byte(answer))
	return err
}

func (s *PasskeyService) verify(ctx context.Context, purpose model.PasskeyPurpose, userID int64, browserHash string, answer []byte) (*model.Passkey, error) {
	if !s.Available() {
		return nil, ErrPasskeysOff
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(answer)
	if err != nil {
		return nil, refusePasskey(purpose, userID, err)
	}
	session, err := s.sessionOf(ctx, s.store.TakeChallenge, purpose, userID, browserHash, parsed.Response.CollectedClientData.Challenge)
	if err != nil {
		return nil, err
	}
	p, handle, err := s.store.ByCredential(ctx, parsed.RawID)
	if errors.Is(err, store.ErrPasskeyNotFound) {
		return nil, refusePasskey(purpose, userID, err)
	}
	if err != nil {
		return nil, err
	}
	switch {
	case !s.Usable(*p):
		return nil, refusePasskey(purpose, p.UserID, fmt.Errorf("it was made for %s", p.RPID))
	case userID != 0 && p.UserID != userID:
		return nil, refusePasskey(purpose, userID, errors.New("it belongs to another account"))
	}

	var cred *webauthn.Credential
	if purpose == model.PasskeySignIn {
		_, cred, err = s.wa.ValidatePasskeyLogin(func(_, _ []byte) (webauthn.User, error) {
			return passkeyUser{handle: handle, credentials: []webauthn.Credential{webauthnCredential(*p)}}, nil
		}, *session, parsed)
	} else {
		var u passkeyUser
		if u, _, err = s.user(ctx, userID); err != nil {
			return nil, err
		}
		cred, err = s.wa.ValidateLogin(u, *session, parsed)
	}
	if err != nil {
		return nil, refusePasskey(purpose, p.UserID, err)
	}
	count := parsed.Response.AuthenticatorData.Counter
	recorded := false
	if !cred.Authenticator.CloneWarning {
		recorded, err = s.store.RecordUse(ctx, p.ID, count, cred.Flags.BackupState)
		if errors.Is(err, store.ErrPasskeyNotFound) {
			return nil, refusePasskey(purpose, p.UserID, err)
		}
		if err != nil {
			return nil, err
		}
	}
	if !recorded {
		s.recordClone(ctx, p, count)
		return nil, refusePasskey(purpose, p.UserID, fmt.Errorf("its signature counter went from %d to %d", p.SignCount, count))
	}
	return p, nil
}

func (s *PasskeyService) recordClone(ctx context.Context, p *model.Passkey, count uint32) {
	u, err := s.users.GetByID(ctx, p.UserID)
	if err == nil {
		err = s.audit.RecordAs(ctx, 0, "", model.AuditActionPasskeyCloneSuspected, model.AuditTargetUser, u.ID, u.Username,
			map[string]any{"passkey": p.Name, "stored_counter": p.SignCount, "received_counter": count})
	}
	if err != nil {
		slog.Error("audit passkey clone", "user_id", p.UserID, "error", err)
	}
}

func (s *PasskeyService) putChallenge(ctx context.Context, purpose model.PasskeyPurpose, userID int64, browserHash string, session *webauthn.SessionData) error {
	data, err := json.Marshal(session)
	if err != nil {
		return fmt.Errorf("encode passkey session: %w", err)
	}
	return s.store.PutChallenge(ctx, model.PasskeyChallenge{
		Hash: sha256HexOf(session.Challenge), Purpose: purpose, UserID: userID, BrowserHash: browserHash, Session: data,
	}, PasskeyChallengeTTL)
}

func (s *PasskeyService) sessionOf(ctx context.Context, find func(context.Context, string) (*model.PasskeyChallenge, error),
	purpose model.PasskeyPurpose, userID int64, browserHash, challenge string) (*webauthn.SessionData, error) {
	c, err := find(ctx, sha256HexOf(challenge))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, refusePasskey(purpose, userID, errors.New("the challenge is unknown, used or expired"))
	}
	if err != nil {
		return nil, err
	}
	if c.Purpose != purpose || c.UserID != userID || subtle.ConstantTimeCompare([]byte(c.BrowserHash), []byte(browserHash)) != 1 {
		return nil, refusePasskey(purpose, userID, fmt.Errorf("the challenge was made for %s, or for another user or browser", c.Purpose))
	}
	var session webauthn.SessionData
	if err := json.Unmarshal(c.Session, &session); err != nil {
		return nil, fmt.Errorf("decode passkey session: %w", err)
	}
	if session.RelyingPartyID != s.rp.ID {
		return nil, refusePasskey(purpose, userID, fmt.Errorf("the challenge was made at %s", session.RelyingPartyID))
	}
	return &session, nil
}

// refusePasskey logs the reason and returns the one error every refusal shares, so a visitor learns nothing from it.
func refusePasskey(purpose model.PasskeyPurpose, userID int64, reason error) error {
	attrs := []any{"purpose", string(purpose), "user_id", userID, "reason", reason}
	var perr *protocol.Error
	if errors.As(reason, &perr) && perr.DevInfo != "" {
		attrs = append(attrs, "detail", perr.DevInfo)
	}
	slog.Warn("passkey refused", attrs...)
	return ErrPasskeyFailed
}
