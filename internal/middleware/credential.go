package middleware

import (
	"context"
	"net/http"

	"github.com/golang-jwt/jwt/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const credentialKey contextKey = "credential"

type credentialKind int

const (
	credentialSession credentialKind = iota + 1
	credentialPAT
	credentialOAuth
	credentialWorkflow
	credentialSCIM
)

// resolvedCredential is APIRateLimit's lookup of raw, failures included, so auth needn't repeat it.
type resolvedCredential struct {
	raw    string
	kind   credentialKind
	token  *model.AccessToken
	user   *model.User
	scopes []string
	grant  *jobgrant.Grant
	scim   *model.SCIMToken
	err    error
}

func withCredential(r *http.Request, c resolvedCredential) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), credentialKey, c))
}

// Matches the exact string so a request can't borrow another credential's result.
func credentialFor(ctx context.Context, raw string) (resolvedCredential, bool) {
	c, ok := ctx.Value(credentialKey).(resolvedCredential)
	return c, ok && c.raw == raw
}

func ValidatePAT(r *http.Request, v PATValidator, rawToken string) (*model.AccessToken, *model.User, error) {
	if c, ok := credentialFor(r.Context(), rawToken); ok && c.kind == credentialPAT {
		return c.token, c.user, c.err
	}
	return v.Validate(r.Context(), rawToken)
}

func resolveOAuth(r *http.Request, resolver OAuthTokenResolver, rawToken string) (*model.User, []string, error) {
	if c, ok := credentialFor(r.Context(), rawToken); ok && c.kind == credentialOAuth {
		return c.user, c.scopes, c.err
	}
	return resolver.ResolveOAuthToken(r.Context(), rawToken)
}

func isSessionJWT(r *http.Request, rawToken string) bool {
	c, ok := credentialFor(r.Context(), rawToken)
	return ok && c.kind == credentialSession
}

// Doesn't check the session version.
func parseSessionJWT(secret, tokenStr string) (Claims, bool) {
	token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(secret), nil
	})
	if err != nil || !token.Valid {
		return Claims{}, false
	}
	mapClaims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return Claims{}, false
	}
	return claimsFromMap(mapClaims)
}
