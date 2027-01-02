package service

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/requester"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type AuditService struct {
	store *store.AuditLogStore
}

func NewAuditService(s *store.AuditLogStore) *AuditService {
	return &AuditService{store: s}
}

// Fire-and-forget. actorID 0 is an unauthenticated actor; targetID 0 is no specific target.
func (s *AuditService) Record(
	ctx context.Context,
	r *http.Request,
	actorID int64,
	actorName, action, targetType string,
	targetID int64,
	targetName string,
	metadata map[string]any,
) {
	entry := requestAuditEntry(r, actorID, actorName, action, targetType, targetID, targetName, metadata)
	concurrency.Go("audit.record", func() {
		// Use a background context so the record outlives the request context.
		if err := s.store.Create(context.Background(), entry); err != nil {
			slog.Error("audit log write failed",
				"action", entry.Action,
				"actor_id", entry.ActorID,
				"actor_name", entry.ActorName,
				"error", err,
			)
		}
	})
}

// RecordNow is Record, but waits for the write, for an action that must not
// go ahead unrecorded.
func (s *AuditService) RecordNow(
	ctx context.Context,
	r *http.Request,
	actorID int64,
	actorName, action, targetType string,
	targetID int64,
	targetName string,
	metadata map[string]any,
) error {
	return s.store.Create(ctx, requestAuditEntry(r, actorID, actorName, action, targetType, targetID, targetName, metadata))
}

func requestAuditEntry(r *http.Request, actorID int64, actorName, action, targetType string, targetID int64, targetName string, metadata map[string]any) *model.AuditEntry {
	var aid *int64
	if actorID != 0 {
		aid = &actorID
	}
	var tid *int64
	if targetID != 0 {
		tid = &targetID
	}
	return &model.AuditEntry{
		ActorID:    aid,
		ActorName:  actorName,
		Action:     action,
		TargetType: targetType,
		TargetID:   tid,
		TargetName: targetName,
		IPAddress:  extractIP(r),
		UserAgent:  r.UserAgent(),
		Metadata:   metadata,
	}
}

// RecordAs is for a service that has no request: the address and user agent come from ctx, and stay empty in background
// work.
func (s *AuditService) RecordAs(ctx context.Context, actorID int64, actorName, action, targetType string, targetID int64, targetName string, metadata map[string]any) error {
	from := requester.For(ctx, actorID)
	e := &model.AuditEntry{
		ActorName: actorName, Action: action, TargetType: targetType, TargetName: targetName, Metadata: metadata,
		IPAddress: from.IP, UserAgent: from.UserAgent,
	}
	if actorID != 0 {
		e.ActorID = &actorID
	}
	if targetID != 0 {
		e.TargetID = &targetID
	}
	return s.store.Create(ctx, e)
}

// Waits for the write, unlike Record: a CLI process may exit right after.
func (s *AuditService) RecordOffline(ctx context.Context, actorName, action, targetType string, targetID int64, targetName string, metadata map[string]any) error {
	var tid *int64
	if targetID != 0 {
		tid = &targetID
	}
	return s.store.Create(ctx, &model.AuditEntry{
		ActorName:  actorName,
		Action:     action,
		TargetType: targetType,
		TargetID:   tid,
		TargetName: targetName,
		Metadata:   metadata,
	})
}

func (s *AuditService) List(ctx context.Context, f model.AuditFilter, page, pageSize int) ([]model.AuditEntry, int, error) {
	entries, err := s.store.List(ctx, f, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.store.Count(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	return entries, total, nil
}

func (s *AuditService) Query(ctx context.Context, q model.AuditQuery, limit int) ([]model.AuditEntry, error) {
	return s.store.Query(ctx, q, limit)
}

// extractIP returns the connection's address; middleware.ClientIP has already
// replaced it with the forwarded client when the peer is a trusted proxy.
func extractIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// It carries the secret's type and alert number only: the hint stays out of the audit log.
func SecretScanAudit(repo model.Repository, alert *model.SecretScanAlert, resolution string) (targetName string, metadata map[string]any) {
	metadata = map[string]any{"repo": repo.OwnerName + "/" + repo.Name, "number": alert.Number, "secret_type": alert.SecretType}
	if resolution != "" {
		metadata["resolution"] = resolution
	}
	return fmt.Sprintf("%s/%s#%d", repo.OwnerName, repo.Name, alert.Number), metadata
}
