package model

import "time"

type NotificationType string

const (
	NotifIssueComment        NotificationType = "issue_comment"
	NotifPRComment           NotificationType = "pr_comment"
	NotifIssueClosed         NotificationType = "issue_closed"
	NotifIssueReopened       NotificationType = "issue_reopened"
	NotifPRMerged            NotificationType = "pr_merged"
	NotifPRClosed            NotificationType = "pr_closed"
	NotifPROpened            NotificationType = "pr_opened"
	NotifPRReview            NotificationType = "pr_review"
	NotifMention             NotificationType = "mention"
	NotifDiscussionReply     NotificationType = "discussion_reply"
	NotifRepoTransfer        NotificationType = "repo_transfer"
	NotifSecretAlert         NotificationType = "secret_alert"
	NotifSecretAllowed       NotificationType = "secret_allowed"
	NotifTokenRevoked        NotificationType = "token_revoked"
	NotifReviewRequested     NotificationType = "review_requested"
	NotifAssigned            NotificationType = "assigned"
	NotifRunFailed           NotificationType = "run_failed"
	NotifMirrorFailed        NotificationType = "mirror_failed"
	NotifAutoMergeDisabled   NotificationType = "auto_merge_disabled"
	NotifFollowed            NotificationType = "followed"
	NotifDeploymentReview    NotificationType = "deployment_review"
	NotifBranchInvite        NotificationType = "branch_invite"
	NotifContributorApproved NotificationType = "contributor_approved"
	NotifDeletionRequested   NotificationType = "deletion_requested"
	NotifDeletionApproved    NotificationType = "deletion_approved"
	NotifDeletionDeclined    NotificationType = "deletion_declined"
	NotifLeftMergeQueue      NotificationType = "merge_queue_left"
)

// Must list every NotificationType and stay in step with the notifications_type_check constraint.
var AllNotificationTypes = []NotificationType{
	NotifIssueComment,
	NotifPRComment,
	NotifIssueClosed,
	NotifIssueReopened,
	NotifPRMerged,
	NotifPRClosed,
	NotifPROpened,
	NotifPRReview,
	NotifMention,
	NotifDiscussionReply,
	NotifRepoTransfer,
	NotifSecretAlert,
	NotifSecretAllowed,
	NotifTokenRevoked,
	NotifReviewRequested,
	NotifAssigned,
	NotifRunFailed,
	NotifMirrorFailed,
	NotifAutoMergeDisabled,
	NotifFollowed,
	NotifDeploymentReview,
	NotifBranchInvite,
	NotifContributorApproved,
	NotifDeletionRequested,
	NotifDeletionApproved,
	NotifDeletionDeclined,
	NotifLeftMergeQueue,
}

type Notification struct {
	ID        int64            `db:"id"          json:"id"`
	UserID    int64            `db:"user_id"     json:"user_id"`
	ActorID   int64            `db:"actor_id"    json:"actor_id"`
	ActorName string           `db:"actor_name"  json:"actor_name"`
	Type      NotificationType `db:"type"        json:"type"`
	// 0 for a notification about a person, not a repository (followed).
	RepoID     int64  `db:"repo_id"     json:"repo_id"`
	RepoName   string `db:"repo_name"   json:"repo_name"`
	OwnerName  string `db:"owner_name"  json:"owner_name"`
	SubjectID  int64  `db:"subject_id"  json:"subject_id"`
	SubjectURL string `db:"subject_url" json:"subject_url"`
	// Empty for mentions, transfers, follows and rows older than migration 112.
	SubjectTitle string `db:"subject_title" json:"subject_title"`
	// A ThreadKind* value, or empty for repo transfers and follows.
	SubjectKind string    `db:"subject_kind" json:"subject_kind"`
	Read        bool      `db:"read"        json:"read"`
	CreatedAt   time.Time `db:"created_at"  json:"created_at"`
}

// One inbox row: the newest of a user's notifications on one thread. A notification with no SubjectKind names no thread
// and is a group of its own.
type NotificationGroup struct {
	Notification
	Count  int
	Unread int
	Saved  bool
}
