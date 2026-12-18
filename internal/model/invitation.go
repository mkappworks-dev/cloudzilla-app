package model

import "time"

// Invitation represents a pending invite token for user registration.
type Invitation struct {
	ID          int64      `db:"id"            json:"id"`
	Token       string     `db:"token"         json:"token"`
	Email       string     `db:"email"         json:"email"`
	InvitedByID int64      `db:"invited_by_id" json:"invited_by_id"`
	ExpiresAt   time.Time  `db:"expires_at"    json:"expires_at"`
	AcceptedAt  *time.Time `db:"accepted_at"   json:"accepted_at"`
	CreatedAt   time.Time  `db:"created_at"    json:"created_at"`
	// OrgID is the organization the new account joins with OrgRole; nil for none, or once that org is deleted.
	OrgID   *int64  `db:"org_id"   json:"org_id,omitempty"`
	OrgRole OrgRole `db:"org_role" json:"org_role,omitempty"`
	OrgName string  `db:"-"        json:"org_name,omitempty"`
}
