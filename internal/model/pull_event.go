package model

import "time"

const (
	PullEventRenamed    = "renamed"
	PullEventDescribed  = "described"
	PullEventLabeled    = "labeled"
	PullEventUnlabeled  = "unlabeled"
	PullEventAssigned   = "assigned"
	PullEventUnassigned = "unassigned"
	PullEventMerged     = "merged"
	PullEventClosed     = "closed"
	PullEventReopened   = "reopened"
	PullEventReadied    = "readied"
	PullEventDrafted    = "drafted"
	// The detail of both head events is the branch name.
	PullEventHeadDeleted  = "head_deleted"
	PullEventHeadRestored = "head_restored"
	// The detail of PullEventAutoMergeDisabled is one of the AutoMergeOff* reasons.
	PullEventAutoMergeDisabled = "auto_merge_disabled"
)

const (
	AutoMergeOffUser             = "user"
	AutoMergeOffMethodDisallowed = "method_disallowed"
)

type PullEvent struct {
	ID        int64     `db:"id"         json:"id"`
	PullID    int64     `db:"pull_id"    json:"pull_id"`
	ActorID   int64     `db:"actor_id"   json:"actor_id"`
	ActorName string    `db:"actor_name" json:"actor_name"`
	Type      string    `db:"event_type" json:"event_type"`
	Detail    string    `db:"detail"     json:"detail"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
}
