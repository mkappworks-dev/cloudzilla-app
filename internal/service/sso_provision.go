package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// ErrSSONotProvisioned: SCIM is on, so only the identity provider's provisioning creates accounts.
var ErrSSONotProvisioned = errors.New("no account has been provisioned for this NameID")

// Deliberately never links by email: any IdP operator could claim a user's account by asserting their address.
func (s *SSOService) findOrProvisionUser(ctx context.Context, provider, ssoID, username, email string, allowRegistration bool) (*model.User, string, error) {
	u, err := s.store.GetUserBySSO(ctx, provider, ssoID)
	if errors.Is(err, sql.ErrNoRows) && provider == model.SSOProviderSAML {
		u, err = s.store.GetProvisionedUserByNameID(ctx, ssoID)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, "", fmt.Errorf("sso user lookup: %w", err)
	}
	if err == nil {
		token, err := s.generateJWT(u)
		return u, token, err
	}

	if provider == model.SSOProviderSAML {
		scim, err := s.store.GetByProvider(ctx, model.SSOProviderSCIM)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, "", fmt.Errorf("sso scim lookup: %w", err)
		}
		if err == nil && scim.Enabled {
			return nil, "", ErrSSONotProvisioned
		}
	}

	_, emailErr := s.users.GetByEmailWithRole(ctx, email)
	if emailErr == nil {
		return nil, "", fmt.Errorf("an account with this email already exists and is not linked to single sign-on")
	}
	if !errors.Is(emailErr, sql.ErrNoRows) {
		return nil, "", fmt.Errorf("sso email lookup: %w", emailErr)
	}

	if !allowRegistration {
		return nil, "", ErrRegistrationDisabled
	}

	u, err = s.store.ProvisionSSOUser(ctx, sanitizeUsername(username), email, provider, ssoID)
	if err != nil {
		return nil, "", fmt.Errorf("provision sso user: %w", err)
	}
	token, err := s.generateJWT(u)
	return u, token, err
}

func (s *SSOService) generateJWT(u *model.User) (string, error) {
	if u.Suspended() {
		return "", ErrAccountSuspended
	}
	claims := jwt.MapClaims{
		"typ":           model.TokenTypeSession,
		"sv":            u.SessionVersion,
		"sub":           u.ID,
		"username":      u.Username,
		"is_superadmin": u.IsSuperadmin,
		"exp":           time.Now().Add(s.cfg.JWTExpiry).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(s.cfg.JWTSecret))
}

// Fits the result to the owner-name rule.
func sanitizeUsername(s string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(s) {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			b.WriteRune(c)
		} else {
			b.WriteByte('_')
		}
	}
	return fitOwnerName(b.String(), "sso_user")
}
