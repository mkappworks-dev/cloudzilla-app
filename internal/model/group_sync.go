package model

import "time"

const (
	GroupSourceOff  = "off"
	GroupSourceSAML = "saml"
	GroupSourceSCIM = "scim"

	GroupKeySource    = "group_source"
	GroupKeyAttribute = "groups_attribute"
)

type GroupSyncSettings struct {
	Source string
	// Attribute is the SAML attribute that lists a person's groups.
	Attribute string
}

type IDPGroup struct {
	ID         int64
	UUID       string
	Source     string
	Name       string
	ExternalID string
	Members    int
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type GroupMapping struct {
	ID       int64
	Group    IDPGroup
	OrgID    int64
	OrgName  string
	TeamID   *int64
	TeamName string
	TeamSlug string
}

// Target is the form a mapping is typed in: "org" or "org/team".
func (m GroupMapping) Target() string {
	if m.TeamID == nil {
		return m.OrgName
	}
	return m.OrgName + "/" + m.TeamSlug
}

// MembershipChange is one row group sync added or removed; without a team it is membership of the organization.
type MembershipChange struct {
	Source   string
	Added    bool
	UserID   int64
	Username string
	OrgName  string
	TeamName string
	// Groups that gave it, when it was added.
	Groups string
}

type SCIMGroupMember struct {
	ID       string
	UserName string
}

// SCIMMemberOp adds, removes or replaces members by their SCIM IDs, which are lower-case UUIDs.
type SCIMMemberOp struct {
	Op  string
	IDs []string
	// All makes a removal take everyone.
	All bool
}

const (
	SCIMMembersAdd     = "add"
	SCIMMembersRemove  = "remove"
	SCIMMembersReplace = "replace"
)

// SCIMGroupChange holds only what a request sets; Members apply in order.
type SCIMGroupChange struct {
	Name, ExternalID *string
	Members          []SCIMMemberOp
}
