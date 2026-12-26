package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type TokenOutcome int

const (
	TokenUnknown TokenOutcome = iota
	TokenExpired
	TokenRevoked
)

type TokenOutcomeResolver interface {
	CloudzillaTokenResolver
	ResolveToken(ctx context.Context, repo *model.Repository, value string) (TokenOutcome, error)
}

type TokenRevokedNotifier interface {
	NotifyTokenRevoked(ctx context.Context, ownerID int64, token model.AccessToken, repo model.Repository)
	NotifySCIMTokenRevoked(ctx context.Context, superadmins []int64, token model.SCIMToken, repo model.Repository)
}

type TokenRevoker struct {
	tokens   *store.AccessTokenStore
	audit    *AuditService
	notifier TokenRevokedNotifier
	scim     *store.SCIMStore
	users    *store.UserStore
}

func NewTokenRevoker(tokens *store.AccessTokenStore, audit *AuditService, notifier TokenRevokedNotifier) *TokenRevoker {
	return &TokenRevoker{tokens: tokens, audit: audit, notifier: notifier}
}

func (r *TokenRevoker) WithSCIM(scim *store.SCIMStore, users *store.UserStore) *TokenRevoker {
	r.scim, r.users = scim, users
	return r
}

// True means value was a live token, which has now been deleted.
func (r *TokenRevoker) ResolveLiveToken(ctx context.Context, repo *model.Repository, value string) (bool, error) {
	out, err := r.ResolveToken(ctx, repo, value)
	return out == TokenRevoked, err
}

// Not read-only: a live token is deleted.
func (r *TokenRevoker) ResolveToken(ctx context.Context, repo *model.Repository, value string) (TokenOutcome, error) {
	if strings.HasPrefix(value, model.SCIMTokenPrefix) {
		return r.resolveSCIMToken(ctx, repo, value)
	}
	sum := sha256.Sum256([]byte(value))
	t, err := r.tokens.GetByHash(ctx, hex.EncodeToString(sum[:]))
	if errors.Is(err, sql.ErrNoRows) {
		return TokenUnknown, nil
	}
	if err != nil {
		return TokenUnknown, err
	}
	if t.ExpiresAt != nil && !t.ExpiresAt.After(time.Now()) {
		return TokenExpired, nil
	}
	if err := r.tokens.Delete(ctx, t.ID, t.UserID); err != nil {
		return TokenUnknown, fmt.Errorf("revoke leaked token: %w", err)
	}
	// The token is already gone; a failed audit write must not turn the revoke into a failed push.
	if err := r.audit.RecordOffline(ctx, "system", model.AuditActionTokenAutoRevoke, model.AuditTargetUser, t.UserID, t.Name,
		map[string]any{"repo": repo.OwnerName + "/" + repo.Name, "token_id": t.ID}); err != nil {
		slog.Error("secret-scan: audit token revoke", "token_id", t.ID, "error", err)
	}
	if r.notifier != nil {
		r.notifier.NotifyTokenRevoked(ctx, t.UserID, *t, *repo)
	}
	return TokenRevoked, nil
}

// The token goes even though provisioning stops until it is replaced: whoever read it could take over accounts.
func (r *TokenRevoker) resolveSCIMToken(ctx context.Context, repo *model.Repository, value string) (TokenOutcome, error) {
	if r.scim == nil {
		return TokenUnknown, nil
	}
	t, err := r.scim.GetToken(ctx, sha256HexOf(value))
	if errors.Is(err, sql.ErrNoRows) {
		return TokenUnknown, nil
	}
	if err != nil {
		return TokenUnknown, err
	}
	if t.Expired(time.Now()) {
		return TokenExpired, nil
	}
	if _, err := r.scim.DeleteToken(ctx, t.ID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return TokenUnknown, fmt.Errorf("revoke leaked scim token: %w", err)
	}
	if err := r.audit.RecordOffline(ctx, "system", model.AuditActionTokenAutoRevoke, model.AuditTargetSCIMToken, t.ID, t.Name,
		map[string]any{"repo": repo.OwnerName + "/" + repo.Name}); err != nil {
		slog.Error("secret-scan: audit scim token revoke", "token_id", t.ID, "error", err)
	}
	superadmins, err := r.users.ListActiveSuperadminIDs(ctx)
	if err != nil {
		slog.Error("secret-scan: list superadmins", "token_id", t.ID, "error", err)
	}
	if r.notifier != nil {
		r.notifier.NotifySCIMTokenRevoked(ctx, superadmins, *t, *repo)
	}
	return TokenRevoked, nil
}
