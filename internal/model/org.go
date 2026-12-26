package model

import "time"

type OrgRole string

const (
	OrgRoleOwner  OrgRole = "owner"
	OrgRoleMember OrgRole = "member"
)

func (r OrgRole) Valid() bool { return r == OrgRoleOwner || r == OrgRoleMember }

type Organization struct {
	ID                    int64     `db:"id"                       json:"id"`
	Name                  string    `db:"name"                     json:"name"`
	DisplayName           string    `db:"display_name"             json:"display_name"`
	Description           string    `db:"description"              json:"description"`
	AvatarURL             string    `db:"avatar_url"               json:"avatar_url"`
	AvatarKey             string    `db:"avatar_key"               json:"-"`
	Website               string    `db:"website"                  json:"website,omitempty"`
	Location              string    `db:"location"                 json:"location,omitempty"`
	ContactEmail          string    `db:"contact_email"            json:"contact_email,omitempty"`
	DefaultRepoVisibility string    `db:"default_repo_visibility"  json:"default_repo_visibility"`
	DefaultBranchName     string    `db:"default_branch_name"      json:"default_branch_name"`
	CreatedAt             time.Time `db:"created_at"               json:"created_at"`
	UpdatedAt             time.Time `db:"updated_at"               json:"updated_at"`
}

type OrgMember struct {
	ID       int64   `db:"id"         json:"id"`
	OrgID    int64   `db:"org_id"     json:"org_id"`
	UserID   int64   `db:"user_id"    json:"user_id"`
	Username string  `db:"username"   json:"username,omitempty"`
	Role     OrgRole `db:"role"       json:"role"`
	// Synced is set on a membership that a group at the identity provider gives.
	Synced bool `db:"synced"     json:"synced"`
	// Locked is set while a group still gives a synced membership, which can't be removed here then.
	Locked    bool      `json:"-"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
}
