package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// Entries get their IDs before they commit, so one can appear below an ID a poller has already read past. Reading up
// from After stops short of anything recorded this recently. MATERIALIZED keeps the planner from walking the primary key
// to find the smallest recent ID.
const auditSettled = `id < COALESCE((SELECT MIN(id) FROM recent), 9223372036854775807)`

const auditRecent = `WITH recent AS MATERIALIZED (SELECT id FROM audit_log WHERE created_at > NOW() - INTERVAL '5 seconds') `

func (s *AuditLogStore) Query(ctx context.Context, q model.AuditQuery, limit int) ([]model.AuditEntry, error) {
	var args []any
	var where []string
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(args))))
	}
	if q.Actor != "" {
		add(`(actor_id = (SELECT id FROM users WHERE lower(username) = lower(?)) OR lower(actor_name) = lower(?))`, q.Actor)
	}
	if q.ActorID != 0 {
		add(`actor_id = ?`, q.ActorID)
	}
	if q.Action != "" {
		add(`action = ?`, q.Action)
	}
	if !q.Since.IsZero() {
		add(`created_at >= ?`, q.Since)
	}
	if !q.Until.IsZero() {
		add(`created_at < ?`, q.Until)
	}
	if q.Before != 0 {
		add(`id < ?`, q.Before)
	}
	with, dir := "", "DESC"
	if q.After != 0 {
		add(`id > ?`, q.After)
		where = append(where, auditSettled)
		with, dir = auditRecent, "ASC"
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, with+
		`SELECT id, actor_id, actor_name, action, target_type, target_id, target_name, ip_address, user_agent, metadata, created_at
		   FROM audit_log`+cond+` ORDER BY id `+dir+fmt.Sprintf(` LIMIT $%d`, len(args)), args...)
	if err != nil {
		return nil, fmt.Errorf("audit log query: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []model.AuditEntry
	for rows.Next() {
		var e model.AuditEntry
		var meta []byte
		if err := rows.Scan(&e.ID, &e.ActorID, &e.ActorName, &e.Action, &e.TargetType, &e.TargetID, &e.TargetName,
			&e.IPAddress, &e.UserAgent, &meta, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("audit log query scan: %w", err)
		}
		if len(meta) > 0 {
			if err := json.Unmarshal(meta, &e.Metadata); err != nil {
				return nil, fmt.Errorf("audit log %d metadata: %w", e.ID, err)
			}
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
