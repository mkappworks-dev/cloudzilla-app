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
	Source    string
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

func (m GroupMapping) Target() string {
	if m.TeamID == nil {
		return m.OrgName
	}
	return m.OrgName + "/" + m.TeamSlug
}

type MembershipChange struct {
	Source   string
	Added    bool
	UserID   int64
	Username string
	OrgName  string
	TeamName string
	Groups   string
}

type SCIMGroupMember struct {
	ID       string
	UserName string
}

type SCIMMemberOp struct {
	Op  string
	IDs []string
	All bool
}

const (
	SCIMMembersAdd     = "add"
	SCIMMembersRemove  = "remove"
	SCIMMembersReplace = "replace"
)

type SCIMGroupChange struct {
	Name, ExternalID *string
	Members          []SCIMMemberOp
}
