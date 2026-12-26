package model

import "time"

// How long a deleted repository can be restored before it is purged.
const DeletedRepoRetention = 30 * 24 * time.Hour

const (
	AdminRepoStateActive   = "active"
	AdminRepoStateArchived = "archived"
	AdminRepoStateDeleted  = "deleted"

	AdminRepoPublic  = "public"
	AdminRepoPrivate = "private"
)

type AdminRepoFilter struct {
	Query string
	// "" lists active and archived ones.
	State      string
	Visibility string
	Sort       string
	Desc       bool
}

var AdminRepoSort = SortSpec{{Key: "updated", DescFirst: true}, {Key: "created", DescFirst: true}, {Key: "name"}, {Key: "size", DescFirst: true}}

// Holds nothing from inside the repository, its description included: the list is shown outside admin mode.
type AdminRepoRow struct {
	ID        int64
	OwnerName string
	Name      string
	Private   bool
	Archived  bool
	// Git and wiki; nil until measured.
	SizeBytes *int64
	LFSBytes  int64
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt *time.Time
	DeletedBy string
	// The viewer owns it, or owns its organization, so its actions need no admin mode.
	Owned bool
	// The user a pending transfer is offered to.
	OfferedTo string
}

func (r AdminRepoRow) FullName() string { return r.OwnerName + "/" + r.Name }

func (r AdminRepoRow) PurgeAt() time.Time {
	if r.DeletedAt == nil {
		return time.Time{}
	}
	return r.DeletedAt.Add(DeletedRepoRetention)
}

// Organizations with no owner who can sign in.
const AdminOrgOwnersNone = "none"

type AdminOrgFilter struct {
	Query  string
	Owners string
	Sort   string
	Desc   bool
}

var AdminOrgSort = SortSpec{{Key: "created", DescFirst: true}, {Key: "name"}, {Key: "members", DescFirst: true}, {Key: "repos", DescFirst: true}, {Key: "size", DescFirst: true}}

type AdminOrgRow struct {
	ID          int64
	Name        string
	DisplayName string
	// The first few by name; OwnerCount has them all.
	Owners       []string
	OwnerCount   int
	ActiveOwners int
	Members      int
	Repos        int
	DeletedRepos int
	SizeBytes    int64
	CreatedAt    time.Time
	Owned        bool
}
