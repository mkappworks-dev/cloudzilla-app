package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/skip2/go-qrcode"
	"golang.org/x/crypto/bcrypt"
)

const qrPixelsPerModule = 8

type TOTPService struct {
	store   *store.UserStore
	notices *EmailService
}

func NewTOTPService(s *store.UserStore) *TOTPService {
	return &TOTPService{store: s}
}

func (s *TOTPService) WithSecurityNotices(e *EmailService) *TOTPService {
	s.notices = e
	return s
}

func (s *TOTPService) Generate(username, issuer string) (secret, otpAuthURL string, err error) {
	raw := make([]byte, 20)
	if _, err = rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("generate totp secret: %w", err)
	}
	secret = base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
	otpAuthURL = buildOTPAuthURL(username, issuer, secret)
	return secret, otpAuthURL, nil
}

// A PNG data URI, drawn here and not by a QR web service, so the shared secret never leaves the server.
func (s *TOTPService) EnrolmentQRCode(_ context.Context, username, issuer, secret string) (string, error) {
	// A negative size asks go-qrcode for pixels per module, which keeps module edges crisp.
	png, err := qrcode.Encode(buildOTPAuthURL(username, issuer, secret), qrcode.Medium, -qrPixelsPerModule)
	if err != nil {
		return "", fmt.Errorf("encode totp qr code: %w", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), nil
}

func buildOTPAuthURL(username, issuer, secret string) string {
	label := issuer + ":" + username
	return "otpauth://totp/" + url.PathEscape(label) +
		"?secret=" + url.QueryEscape(secret) +
		"&issuer=" + url.QueryEscape(issuer) +
		"&algorithm=SHA1&digits=6&period=30"
}

func totpCode(secret string, t int64) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(
		strings.ToUpper(secret),
	)
	if err != nil {
		return "", fmt.Errorf("decode totp secret: %w", err)
	}

	msg := make([]byte, 8)
	binary.BigEndian.PutUint64(msg, uint64(t))

	mac := hmac.New(sha1.New, key)
	mac.Write(msg)
	h := mac.Sum(nil)

	offset := h[len(h)-1] & 0x0f
	code := (int64(h[offset]&0x7f)<<24 |
		int64(h[offset+1])<<16 |
		int64(h[offset+2])<<8 |
		int64(h[offset+3])) % int64(math.Pow10(6))

	return fmt.Sprintf("%06d", code), nil
}

func (s *TOTPService) Verify(secret, code string) bool {
	t := time.Now().Unix() / 30
	for _, delta := range []int64{-1, 0, 1} {
		expected, err := totpCode(secret, t+delta)
		if err != nil {
			continue
		}
		if hmac.Equal([]byte(expected), []byte(code)) {
			return true
		}
	}
	return false
}

func (s *TOTPService) Enable(ctx context.Context, userID int64, secret, code string) ([]string, error) {
	if !s.Verify(secret, code) {
		return nil, fmt.Errorf("invalid totp code")
	}

	rawCodes, hashes, err := s.GenerateBackupCodes()
	if err != nil {
		return nil, err
	}

	if err := s.store.SetTOTPEnabled(ctx, userID, true, secret); err != nil {
		return nil, fmt.Errorf("enable totp: %w", err)
	}
	if err := s.store.SetBackupCodes(ctx, userID, hashes); err != nil {
		return nil, fmt.Errorf("store backup codes: %w", err)
	}
	notifySecurityChange(s.notices, s.store, userID, "totp_enable", totpChangedNotice(true))
	return rawCodes, nil
}

func (s *TOTPService) Disable(ctx context.Context, userID int64, code string) error {
	u, err := s.store.GetByIDWithTOTP(ctx, userID)
	if err != nil {
		return fmt.Errorf("get user: %w", err)
	}
	if !u.TOTPEnabled {
		return fmt.Errorf("totp not enabled")
	}
	if !s.Verify(u.TOTPSecret.String, code) {
		return fmt.Errorf("invalid totp code")
	}
	return s.turnOff(ctx, userID)
}

// TurnOff's caller has confirmed the user with a passkey, which stands in for the code.
func (s *TOTPService) TurnOff(ctx context.Context, userID int64) error {
	enabled, _, err := s.GetUserTOTPState(ctx, userID)
	if err != nil {
		return err
	}
	if !enabled {
		return errors.New("totp not enabled")
	}
	return s.turnOff(ctx, userID)
}

func (s *TOTPService) turnOff(ctx context.Context, userID int64) error {
	if err := s.store.SetTOTPEnabled(ctx, userID, false, ""); err != nil {
		return err
	}
	notifySecurityChange(s.notices, s.store, userID, "totp_disable", totpChangedNotice(false))
	return nil
}

func (s *TOTPService) GenerateBackupCodes() (rawCodes, hashes []string, err error) {
	rawCodes = make([]string, 10)
	hashes = make([]string, 10)
	buf := make([]byte, 4)
	for i := 0; i < 10; i++ {
		if _, err = rand.Read(buf); err != nil {
			return nil, nil, fmt.Errorf("generate backup code: %w", err)
		}
		rawCodes[i] = fmt.Sprintf("%08x", buf)
		hash, err := bcrypt.GenerateFromPassword([]byte(rawCodes[i]), bcrypt.MinCost)
		if err != nil {
			return nil, nil, fmt.Errorf("hash backup code: %w", err)
		}
		hashes[i] = string(hash)
	}
	return rawCodes, hashes, nil
}

var errInvalidBackupCode = errors.New("invalid backup code")

func (s *TOTPService) VerifyBackupCode(ctx context.Context, userID int64, code string) error {
	u, err := s.store.GetByIDWithTOTP(ctx, userID)
	if err != nil {
		return fmt.Errorf("get user: %w", err)
	}
	matched := slices.IndexFunc(u.TOTPBackupCodes, func(hash string) bool {
		return bcrypt.CompareHashAndPassword([]byte(hash), []byte(code)) == nil
	})
	if matched < 0 {
		return errInvalidBackupCode
	}
	spent, err := s.store.SpendBackupCode(ctx, userID, u.TOTPBackupCodes[matched])
	if err != nil {
		return err
	}
	if !spent {
		return errInvalidBackupCode
	}
	return nil
}

// ErrTOTPEnabled refuses a new secret while 2FA is on: it would break the authenticator that is in use.
var ErrTOTPEnabled = store.ErrTOTPEnabled

func (s *TOTPService) StoreSecret(ctx context.Context, userID int64, secret string) error {
	return s.store.SetTOTPSecret(ctx, userID, secret)
}

func (s *TOTPService) GetUserTOTPState(ctx context.Context, userID int64) (enabled bool, secret sql.NullString, err error) {
	u, err := s.store.GetByIDWithTOTP(ctx, userID)
	if err != nil {
		return false, sql.NullString{}, err
	}
	return u.TOTPEnabled, u.TOTPSecret, nil
}

func (s *TOTPService) StoreGetUser(ctx context.Context, userID int64) (*model.User, error) {
	return s.store.GetByIDWithTOTP(ctx, userID)
}

func (s *TOTPService) GeneratePendingToken(userID int64, jwtSecret string, link *OAuthLink) (string, error) {
	claims := jwt.MapClaims{
		"typ": model.TokenTypePending2FA,
		"sub": userID,
		"exp": time.Now().Add(5 * time.Minute).Unix(),
	}
	if link != nil {
		claims["link_provider"], claims["link_id"], claims["link_email"] = link.Provider, link.ID, link.Email
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(jwtSecret))
	if err != nil {
		return "", fmt.Errorf("sign pending token: %w", err)
	}
	return signed, nil
}

var ErrInvalidPendingToken = errors.New("invalid pending two-factor token")

func (s *TOTPService) ParsePendingToken(tokenStr, jwtSecret string) (int64, *OAuthLink, error) {
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(tokenStr, claims, func(*jwt.Token) (any, error) { return []byte(jwtSecret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil || claims["typ"] != model.TokenTypePending2FA {
		return 0, nil, ErrInvalidPendingToken
	}
	sub, ok := claims["sub"].(float64)
	if !ok {
		return 0, nil, ErrInvalidPendingToken
	}
	userID := int64(sub)
	return userID, pendingOAuthLink(claims, userID), nil
}

func pendingOAuthLink(claims map[string]any, userID int64) *OAuthLink {
	provider, _ := claims["link_provider"].(string)
	id, _ := claims["link_id"].(string)
	email, _ := claims["link_email"].(string)
	if provider == "" || id == "" || email == "" {
		return nil
	}
	return &OAuthLink{UserID: userID, Email: email, Provider: provider, ID: id}
}
