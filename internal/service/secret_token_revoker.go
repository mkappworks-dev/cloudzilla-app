package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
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
}

type TokenRevoker struct {
	tokens   *store.AccessTokenStore
	audit    *AuditService
	notifier TokenRevokedNotifier
}

func NewTokenRevoker(tokens *store.AccessTokenStore, audit *AuditService, notifier TokenRevokedNotifier) *TokenRevoker {
	return &TokenRevoker{tokens: tokens, audit: audit, notifier: notifier}
}

// True means value was a live token, which has now been deleted.
func (r *TokenRevoker) ResolveLiveToken(ctx context.Context, repo *model.Repository, value string) (bool, error) {
	out, err := r.ResolveToken(ctx, repo, value)
	return out == TokenRevoked, err
}

// Not read-only: a live token is deleted.
func (r *TokenRevoker) ResolveToken(ctx context.Context, repo *model.Repository, value string) (TokenOutcome, error) {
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
