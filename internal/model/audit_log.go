package model

import "time"

type AuditEntry struct {
	ID         int64          `db:"id"          json:"id"`
	ActorID    *int64         `db:"actor_id"    json:"actor_id"`
	ActorName  string         `db:"actor_name"  json:"actor_name"`
	Action     string         `db:"action"      json:"action"`
	TargetType string         `db:"target_type" json:"target_type"`
	TargetID   *int64         `db:"target_id"   json:"target_id"`
	TargetName string         `db:"target_name" json:"target_name"`
	IPAddress  string         `db:"ip_address"  json:"ip_address"`
	UserAgent  string         `db:"user_agent"  json:"user_agent"`
	Metadata   map[string]any `db:"-"           json:"metadata"`
	CreatedAt  time.Time      `db:"created_at"  json:"created_at"`
	// Set by List while the account or target still exists; they are the link destinations, so a rename or a delete
	// never leaves a dead link.
	ActorUsername string `db:"-" json:"-"`
	TargetPath    string `db:"-" json:"-"`
}

type AuditFilter struct {
	ActorID    *int64
	ActorName  string
	Action     string
	TargetType string
	TargetID   *int64
	// The entry's UTC days, both inclusive; the zero time leaves that end open.
	From, To time.Time
	Sort     string
	Desc     bool
}

// The API's filter. Entries are read by ID: older than Before, or newer than After and then oldest first.
type AuditQuery struct {
	// Finds the account's entries under every name it has had, and those recorded under this name.
	Actor         string
	ActorID       int64
	Action        string
	Since, Until  time.Time
	Before, After int64
}

var AuditSort = SortSpec{{Key: "time", DescFirst: true}, {Key: "actor"}, {Key: "action"}, {Key: "target"}}

const (
	AuditTargetOrg                = "org"
	AuditTargetRepo               = "repo"
	AuditTargetPull               = "pull"
	AuditTargetUser               = "user"
	AuditTargetInstanceSigningKey = "instance_signing_key"
	// Names the alert by "<owner>/<repo>#<number>".
	AuditTargetSecretAlert = "secret_scan_alert"
	AuditTargetInstance    = "instance"
)

const (
	AuditActionLogin               = "login"
	AuditActionOAuthConnect        = "user.oauth.connect"
	AuditActionOAuthDisconnect     = "user.oauth.disconnect"
	AuditActionRepoCreate          = "repo.create"
	AuditActionRepoImport          = "repo.import"
	AuditActionRepoMirrorCreate    = "repo.mirror.create"
	AuditActionRepoMirrorUpdate    = "repo.mirror.update"
	AuditActionRepoMirrorDelete    = "repo.mirror.delete"
	AuditActionPushMirrorCreate    = "repo.push_mirror.create"
	AuditActionPushMirrorUpdate    = "repo.push_mirror.update"
	AuditActionPushMirrorDelete    = "repo.push_mirror.delete"
	AuditActionRepoDelete          = "repo.delete"
	AuditActionRepoRestore         = "repo.restore"
	AuditActionRepoArchive         = "repo.archive"
	AuditActionRepoUnarchive       = "repo.unarchive"
	AuditActionRepoRename          = "repo.rename"
	AuditActionRepoTransfer        = "repo.transfer"
	AuditActionRepoTransferRequest = "repo.transfer.request"
	AuditActionRepoTransferCancel  = "repo.transfer.cancel"
	AuditActionRepoTransferDecline = "repo.transfer.decline"
	AuditActionRepoImportCancel    = "repo.import.cancel"
	AuditActionRepoImportRetry     = "repo.import.retry"
	AuditActionRepoSettingsImport  = "repo.settings.import"
	AuditActionImportedNameClaim   = "repo.import.claim"
	AuditActionImportedNameUndo    = "repo.import.unclaim"
	AuditActionPullReviewDismiss   = "pull.review.dismiss"

	AuditActionPrivateBranchCreate      = "private_branch.create"
	AuditActionPrivateBranchInvite      = "private_branch.invite"
	AuditActionPrivateBranchUninvite    = "private_branch.uninvite"
	AuditActionPrivateBranchMakePrivate = "private_branch.make_private"
	AuditActionPrivateBranchMakeVisible = "private_branch.make_visible"
	AuditActionPrivateBranchMerge       = "private_branch.merge"
	AuditActionPullReveal               = "pull.reveal"
	// The target of these is the fork.
	AuditActionMaintainerEditsEnable  = "pull.maintainer_edits.enable"
	AuditActionMaintainerEditsDisable = "pull.maintainer_edits.disable"
	AuditActionMaintainerPush         = "pull.maintainer_push"
	// The target is the repository; the metadata names the branch, the rule and what was refused.
	AuditActionBranchProtectionBypass = "branch_protection.bypass"
	AuditActionTagProtectionCreate    = "tag_protection.create"
	AuditActionTagProtectionUpdate    = "tag_protection.update"
	AuditActionTagProtectionDelete    = "tag_protection.delete"
	AuditActionTagProtectionBypass    = "tag_protection.bypass"
	AuditActionPushRulesUpdate        = "push_rules.update"
	AuditActionPushRulesBypass        = "push_rules.bypass"
	AuditActionContributionsUpdate    = "contributions.update"
	AuditActionContributionsBan       = "contributions.ban"
	AuditActionContributionsUnban     = "contributions.unban"
	AuditActionOrgProfileUpdate       = "org.profile.update"
	AuditActionOrgDefaultsUpdate      = "org.defaults.update"
	AuditActionOrgDelete              = "org.delete"
	AuditActionOrgTransfer            = "org.transfer"
	AuditActionOrgRename              = "org.rename"
	AuditActionOrgAvatarUpdate        = "org.avatar.update"
	AuditActionOrgAvatarRemove        = "org.avatar.remove"
	AuditActionTeamCreate             = "org.team.create"
	AuditActionTeamUpdate             = "org.team.update"
	AuditActionTeamDelete             = "org.team.delete"
	AuditActionTeamMemberAdd          = "org.team.member_add"
	AuditActionTeamMemberRemove       = "org.team.member_remove"
	AuditActionTeamRepoGrant          = "org.team.repo_grant"
	AuditActionTeamRepoRevoke         = "org.team.repo_revoke"
	AuditActionEmailVerify            = "user.email.verify"
	AuditActionEmailChange            = "user.email.change"
	AuditActionEmailAdd               = "user.email.add"
	AuditActionEmailRemove            = "user.email.remove"
	AuditActionUserRename             = "user.rename"
	AuditActionNameRedirectStop       = "user.name_redirect_stop"
	AuditActionNameRelease            = "user.name_release"
	AuditActionExportRequest          = "user.export.request"
	AuditActionExportDownload         = "user.export.download"
	AuditActionSessionsRevoke         = "user.sessions.revoke"
	AuditActionPasswordChange         = "user.password.change"
	AuditActionPasswordReset          = "user.password.reset"
	AuditActionPasswordResetLink      = "user.password.reset_link"
	AuditActionDeviceApprove          = "user.device.approve"
	AuditActionDeviceDeny             = "user.device.deny"
	AuditActionTokenCreate            = "user.token.create"
	AuditActionGPGKeyAdd              = "user.gpg_key.add"
	AuditActionGPGKeyDelete           = "user.gpg_key.delete"
	AuditActionGPGKeyUpdate           = "user.gpg_key.update"
	AuditActionGPGKeyRevoke           = "user.gpg_key.revoke"
	AuditActionGPGKeyRestore          = "user.gpg_key.restore"
	AuditActionSSHSigningKeyAdd       = "user.ssh_signing_key.add"
	AuditActionPasskeyAdd             = "user.passkey.add"
	AuditActionPasskeyRemove          = "user.passkey.remove"
	AuditActionPasskeyCloneSuspected  = "user.passkey.clone_suspected"
	AuditActionSSHSigningKeyDelete    = "user.ssh_signing_key.delete"
	AuditActionSSHSigningKeyRevoke    = "user.ssh_signing_key.revoke"
	AuditActionSSHSigningKeyRestore   = "user.ssh_signing_key.restore"

	AuditActionAdminUserCreate            = "admin.user.create"
	AuditActionAdminUserSuspend           = "admin.user.suspend"
	AuditActionAdminUserUnsuspend         = "admin.user.unsuspend"
	AuditActionAdminUserPromote           = "admin.user.promote"
	AuditActionAdminUserDemote            = "admin.user.demote"
	AuditActionAdminUser2FAReset          = "admin.user.2fa_reset"
	AuditActionAdminUserPasskeysRemove    = "admin.user.passkeys_remove"
	AuditActionAdminUserCredentialsRevoke = "admin.user.credentials_revoke"
	AuditActionAdminOrgOwnerAdd           = "admin.org.owner_add"
	AuditActionAdminUserDelete            = "admin.user.delete"
	AuditActionAdminUserRename            = "admin.user.rename"
	AuditActionAdminNameRelease           = "admin.user.name_release"
	AuditActionAdminSigningKeyRotate      = "admin.signing_key.rotate"
)

// The target is the repository; the metadata names the environment and never holds a secret's value.
const (
	AuditActionCISourceSharing           = "ci_sources.sharing"
	AuditActionCIEnvironmentCreate       = "ci_environment.create"
	AuditActionCIEnvironmentUpdate       = "ci_environment.update"
	AuditActionCIEnvironmentDelete       = "ci_environment.delete"
	AuditActionCIEnvironmentSecretSet    = "ci_environment.secret_set"
	AuditActionCIEnvironmentSecretDelete = "ci_environment.secret_delete"
	AuditActionCIEnvironmentBypass       = "ci_environment.bypass"
)

const (
	AuditActionAdminSSOMappingAdd    = "admin.sso.mapping_add"
	AuditActionAdminSSOMappingDelete = "admin.sso.mapping_delete"
	AuditActionAdminSSOGroupSettings = "admin.sso.group_settings"

	AuditTargetSCIMToken = "scim_token"

	AuditActionAdminSCIMSettings    = "admin.scim.settings"
	AuditActionAdminSCIMTokenCreate = "admin.scim.token_create"
	AuditActionAdminSCIMTokenDelete = "admin.scim.token_delete"
	AuditActionAdminSCIMLink        = "admin.scim.link"
	AuditActionAdminSCIMUnlink      = "admin.scim.unlink"
	AuditActionAdminSCIMApprove     = "admin.scim.approve"
	AuditActionAdminSCIMRename      = "admin.scim.rename"
)

const (
	AuditActorSCIM = "scim"

	AuditActionSSOMemberAdd    = "sso.member.add"
	AuditActionSSOMemberRemove = "sso.member.remove"

	AuditActionSCIMUserCreate         = "scim.user.create"
	AuditActionSCIMUserAdopt          = "scim.user.adopt"
	AuditActionSCIMUserUpdate         = "scim.user.update"
	AuditActionSCIMUserIdentity       = "scim.user.identity"
	AuditActionSCIMUserRename         = "scim.user.rename"
	AuditActionSCIMUserSuspend        = "scim.user.suspend"
	AuditActionSCIMUserSuspendRefused = "scim.user.suspend_refused"
	AuditActionSCIMUserUnsuspend      = "scim.user.unsuspend"
	AuditActionSCIMUserDelete         = "scim.user.delete"
)

const (
	AuditTargetIPAllowlistRule         = "ip_allowlist_rule"
	AuditActionAdminIPAllowlistAdd     = "admin.ip_allowlist.add"
	AuditActionAdminIPAllowlistEnable  = "admin.ip_allowlist.enable"
	AuditActionAdminIPAllowlistDisable = "admin.ip_allowlist.disable"
	AuditActionAdminIPAllowlistDelete  = "admin.ip_allowlist.delete"
)

// Metadata carries the repo and secret type, never the secret or its hint.
const (
	AuditActionSecretScanClose      = "secret_scan.close"
	AuditActionSecretScanReopen     = "secret_scan.reopen"
	AuditActionSecretScanAllow      = "secret_scan.allow"
	AuditActionSecretScanMode       = "secret_scan.mode"
	AuditActionSecretScanPaths      = "secret_scan.paths"
	AuditActionSecretScanRuleCreate = "secret_scan.rule_create"
	AuditActionSecretScanRuleUpdate = "secret_scan.rule_update"
	AuditActionSecretScanRuleDelete = "secret_scan.rule_delete"
	AuditActionSecretScanAgain      = "secret_scan.scan_again"
	AuditActionTokenAutoRevoke      = "token.auto_revoke"
)

// AuditActionAdminModeAction is each mutating request that only passed through admin mode.
const (
	AuditActionAdminModeEnter  = "admin.mode.enter"
	AuditActionAdminModeLeave  = "admin.mode.leave"
	AuditActionAdminModeAction = "admin.mode.action"
)

const (
	AuditActionLDAPRolePromote = "sso.ldap.promote"
	AuditActionLDAPRoleDemote  = "sso.ldap.demote"
	AuditActionLDAPSyncAbandon = "sso.ldap.sync_abandon"
)

const (
	AuditTargetIssue      = "issue"
	AuditTargetDiscussion = "discussion"

	AuditActionIssueDelete      = "issue.delete"
	AuditActionPullDelete       = "pull.delete"
	AuditActionDiscussionDelete = "discussion.delete"

	AuditActionDeletionRequest  = "deletion.request"
	AuditActionDeletionWithdraw = "deletion.withdraw"
	AuditActionDeletionDecline  = "deletion.decline"
)
