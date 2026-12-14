package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// AuditLogStore provides read/write access to the audit_log table.
// AuditLogStore provides database operations for audit log entries.
type AuditLogStore struct{ db *sql.DB }

// NewAuditLogStore creates a new AuditLogStore.
// NewAuditLogStore creates an AuditLogStore backed by the given database.
func NewAuditLogStore(db *sql.DB) *AuditLogStore {
	return &AuditLogStore{db: db}
}

// Create inserts a new audit entry and populates e.ID.
func (s *AuditLogStore) Create(ctx context.Context, e *model.AuditEntry) error {
	meta, err := json.Marshal(e.Metadata)
	if err != nil {
		return fmt.Errorf("audit log marshal metadata: %w", err)
	}
	err = s.db.QueryRowContext(ctx,
		`INSERT INTO audit_log
		    (actor_id, actor_name, action, target_type, target_id, target_name,
		     ip_address, user_agent, metadata)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		 RETURNING id`,
		e.ActorID, e.ActorName, e.Action, e.TargetType, e.TargetID, e.TargetName,
		e.IPAddress, e.UserAgent, string(meta),
	).Scan(&e.ID)
	if err != nil {
		return fmt.Errorf("audit log create: %w", err)
	}
	return nil
}

// Count returns the total number of entries matching the filter.
func (s *AuditLogStore) Count(ctx context.Context, f model.AuditFilter) (int, error) {
	query, args := buildAuditQuery("SELECT COUNT(*) FROM audit_log", f)
	var n int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("audit log count: %w", err)
	}
	return n, nil
}

// auditOrder maps f's sort key to a whitelisted ORDER BY, ending in id so pages never overlap.
func auditOrder(f model.AuditFilter) string {
	dir, col := "ASC", ""
	if f.Desc || f.Sort == "" {
		dir = "DESC"
	}
	switch f.Sort {
	case "actor":
		col = "lower(audit_log.actor_name)"
	case "action":
		col = "audit_log.action"
	case "target":
		col = "lower(audit_log.target_name)"
	default:
		col = "audit_log.created_at"
	}
	return col + " " + dir + ", audit_log.id " + dir
}

// List returns a page of audit entries, newest first unless f sorts otherwise.
// page is 1-based; pageSize is the number of rows to return.
func (s *AuditLogStore) List(ctx context.Context, f model.AuditFilter, page, pageSize int) ([]model.AuditEntry, error) {
	if page < 1 {
		page = 1
	}
	offset := (page - 1) * pageSize

	query, args := buildAuditQuery(
		`SELECT audit_log.id, audit_log.actor_id, audit_log.actor_name, audit_log.action, audit_log.target_type,
		        audit_log.target_id, audit_log.target_name, audit_log.ip_address, audit_log.user_agent,
		        audit_log.metadata, audit_log.created_at, COALESCE(au.username, ''),
		        CASE audit_log.target_type
		            WHEN 'user' THEN COALESCE('/' || tu.username, '')
		            WHEN 'org' THEN COALESCE('/' || tg.name, '')
		            WHEN 'repo' THEN COALESCE('/' || tr.owner_name || '/' || tr.name, '')
		            ELSE ''
		        END
		 FROM audit_log
		 LEFT JOIN users au ON au.id = audit_log.actor_id
		 LEFT JOIN users tu ON audit_log.target_type = 'user' AND tu.id = audit_log.target_id
		 LEFT JOIN organizations tg ON audit_log.target_type = 'org' AND tg.id = audit_log.target_id
		 LEFT JOIN repositories tr ON audit_log.target_type = 'repo' AND tr.id = audit_log.target_id AND tr.deleted_at IS NULL`,
		f,
	)
	query += " ORDER BY " + auditOrder(f)
	if pageSize > 0 {
		query += fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
		args = append(args, pageSize, offset)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("audit log list: %w", err)
	}
	defer rows.Close()

	var entries []model.AuditEntry
	for rows.Next() {
		var e model.AuditEntry
		var metaRaw []byte
		if err := rows.Scan(
			&e.ID, &e.ActorID, &e.ActorName, &e.Action, &e.TargetType, &e.TargetID, &e.TargetName,
			&e.IPAddress, &e.UserAgent, &metaRaw, &e.CreatedAt, &e.ActorUsername, &e.TargetPath,
		); err != nil {
			return nil, fmt.Errorf("audit log scan: %w", err)
		}
		if len(metaRaw) > 0 {
			if err := json.Unmarshal(metaRaw, &e.Metadata); err != nil {
				slog.Warn("audit log metadata unmarshal failed", "entry_id", e.ID, "error", err)
			}
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("audit log list rows: %w", err)
	}
	return entries, nil
}

// buildAuditQuery appends f's WHERE clause to base. Ordering stays in List:
// Postgres rejects ORDER BY created_at in Count's aggregate query.
func buildAuditQuery(base string, f model.AuditFilter) (string, []any) {
	var (
		conds []string
		args  []any
	)

	if f.ActorID != nil {
		args = append(args, *f.ActorID)
		conds = append(conds, fmt.Sprintf("audit_log.actor_id = $%d", len(args)))
	}
	if f.ActorName != "" {
		args = append(args, likePrefix(f.ActorName))
		conds = append(conds, fmt.Sprintf(`lower(audit_log.actor_name) LIKE $%d`, len(args)))
	}
	if !f.From.IsZero() {
		args = append(args, f.From.UTC().Truncate(24*time.Hour))
		conds = append(conds, fmt.Sprintf("audit_log.created_at >= $%d", len(args)))
	}
	if !f.To.IsZero() {
		args = append(args, f.To.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1))
		conds = append(conds, fmt.Sprintf("audit_log.created_at < $%d", len(args)))
	}
	if f.Action != "" {
		args = append(args, f.Action)
		conds = append(conds, fmt.Sprintf("audit_log.action = $%d", len(args)))
	}
	if f.TargetType != "" {
		args = append(args, f.TargetType)
		conds = append(conds, fmt.Sprintf("audit_log.target_type = $%d", len(args)))
	}
	if f.TargetID != nil {
		args = append(args, *f.TargetID)
		conds = append(conds, fmt.Sprintf("audit_log.target_id = $%d", len(args)))
	}

	q := base
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ")
	}
	return q, args
}
