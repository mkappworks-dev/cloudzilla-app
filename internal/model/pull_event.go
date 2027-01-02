package model

import (
	"encoding/json"
	"strconv"
	"time"
)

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
	PullEventHeadDeleted        = "head_deleted"
	PullEventHeadRestored       = "head_restored"
	PullEventMaintainerEditsOn  = "maintainer_edits_on"
	PullEventMaintainerEditsOff = "maintainer_edits_off"
	// The detail of PullEventReverted is the number of the pull request that reverts this one. It is shown only to those
	// who see that one.
	PullEventReverted = "reverted"
	// The detail of PullEventAutoMergeDisabled is one of the AutoMergeOff* reasons.
	PullEventAutoMergeDisabled = "auto_merge_disabled"
	// The detail of PullEventQueued is the branch of the queue, and that of PullEventUnqueued why the pull request left it
	// without merging, empty when a person took it out.
	PullEventQueued   = "queued"
	PullEventUnqueued = "unqueued"
	// The Stack events are also pull_request webhook actions. Their detail is a StackEventDetail as JSON.
	PullEventStacked      = "stacked"
	PullEventUnstacked    = "unstacked"
	PullEventBaseChanged  = "base_changed"
	PullEventRestacked    = "restacked"
	PullEventNeedsRestack = "needs_restack"
)

// StackEventDetail holds what a Stack event's timeline entry says; each event sets only the fields it needs.
type StackEventDetail struct {
	// Parent is the pull request this one was stacked on, or the one whose merge or close changed its base.
	Parent int `json:"parent,omitempty"`
	// ParentMerged tells a base change after a merge from one after a close.
	ParentMerged bool   `json:"parent_merged,omitempty"`
	From         string `json:"from,omitempty"`
	To           string `json:"to,omitempty"`
	Onto         string `json:"onto,omitempty"`
	Commits      int    `json:"commits,omitempty"`
	// Resolved is how many of Commits had conflicts the actor settled in the browser.
	Resolved      int    `json:"resolved,omitempty"`
	ApprovalsKept bool   `json:"approvals_kept,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

func (d StackEventDetail) Encode() string {
	b, err := json.Marshal(d)
	if err != nil {
		return ""
	}
	return string(b)
}

// StackDetail reads a Stack event's detail; an unreadable one is empty.
func (e PullEvent) StackDetail() StackEventDetail {
	var d StackEventDetail
	_ = json.Unmarshal([]byte(e.Detail), &d)
	return d
}

// PullNumber reads the detail of PullEventReverted; an unreadable one is 0.
func (e PullEvent) PullNumber() int {
	n, _ := strconv.Atoi(e.Detail)
	return n
}

const (
	AutoMergeOffUser             = "user"
	AutoMergeOffMethodDisallowed = "method_disallowed"
	AutoMergeOffStacked          = "stacked"
	// AutoMergeOffNewCommits is for a push to a fork by somebody who can't write to the base.
	AutoMergeOffNewCommits = "new_commits"
	// AutoMergeOffUpgraded is written by migration 226 only.
	AutoMergeOffUpgraded = "upgraded"
)

// MaintainerEditsOffTransfer is the detail of a PullEventMaintainerEditsOff that nobody asked for.
const MaintainerEditsOffTransfer = "transfer"

type PullEvent struct {
	ID        int64     `db:"id"         json:"id"`
	PullID    int64     `db:"pull_id"    json:"pull_id"`
	ActorID   int64     `db:"actor_id"   json:"actor_id"`
	ActorName string    `db:"actor_name" json:"actor_name"`
	Type      string    `db:"event_type" json:"event_type"`
	Detail    string    `db:"detail"     json:"detail"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`

	ImportedAuthor string `db:"-" json:"imported_author,omitempty"`
}
