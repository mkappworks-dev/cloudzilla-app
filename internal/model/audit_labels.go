package model

type AuditChoice struct {
	Value, Label string
}

// In the order the filter lists them. A new AuditAction constant needs a row here; audit_labels_test.go fails
// otherwise.
var AuditActions = []AuditChoice{
	{AuditActionLogin, "Signed in"},
	{AuditActionOAuthConnect, "Connected a sign-in provider"},
	{AuditActionOAuthDisconnect, "Disconnected a sign-in provider"},
	{AuditActionPasswordChange, "Changed password"},
	{AuditActionPasswordReset, "Reset password"},
	{AuditActionPasswordResetLink, "Issued a password reset link"},
	{AuditActionSessionsRevoke, "Signed out all sessions"},
	{AuditActionEmailAdd, "Added an email address"},
	{AuditActionEmailChange, "Changed email address"},
	{AuditActionUserRename, "Changed username"},
	{AuditActionNameRedirectStop, "Stopped a former username's redirects"},
	{AuditActionNameRelease, "Released a former username"},
	{AuditActionEmailRemove, "Removed an email address"},
	{AuditActionEmailVerify, "Verified an email address"},
	{AuditActionExportRequest, "Requested a data export"},
	{AuditActionExportDownload, "Downloaded a data export"},
	{AuditActionDeviceApprove, "Approved a device"},
	{AuditActionDeviceDeny, "Denied a device"},
	{AuditActionTokenCreate, "Created an access token"},
	{AuditActionTokenAutoRevoke, "Auto-revoked a leaked token"},
	{AuditActionGPGKeyAdd, "Added a GPG key"},
	{AuditActionGPGKeyUpdate, "Updated a GPG key"},
	{AuditActionGPGKeyDelete, "Deleted a GPG key"},
	{AuditActionGPGKeyRevoke, "Revoked a GPG key"},
	{AuditActionGPGKeyRestore, "Restored a GPG key"},
	{AuditActionSSHSigningKeyAdd, "Added an SSH signing key"},
	{AuditActionSSHSigningKeyDelete, "Deleted an SSH signing key"},
	{AuditActionSSHSigningKeyRevoke, "Revoked an SSH signing key"},
	{AuditActionSSHSigningKeyRestore, "Restored an SSH signing key"},
	{AuditActionRepoCreate, "Created a repository"},
	{AuditActionRepoImport, "Imported a repository"},
	{AuditActionRepoRename, "Renamed a repository"},
	{AuditActionRepoDelete, "Deleted a repository"},
	{AuditActionRepoTransferRequest, "Requested a repository transfer"},
	{AuditActionRepoTransfer, "Transferred a repository"},
	{AuditActionRepoTransferCancel, "Cancelled a repository transfer"},
	{AuditActionRepoTransferDecline, "Declined a repository transfer"},
	{AuditActionRepoMirrorCreate, "Created a pull mirror"},
	{AuditActionRepoMirrorUpdate, "Updated a pull mirror"},
	{AuditActionRepoMirrorDelete, "Deleted a pull mirror"},
	{AuditActionPushMirrorCreate, "Created a push mirror"},
	{AuditActionPushMirrorUpdate, "Updated a push mirror"},
	{AuditActionPushMirrorDelete, "Deleted a push mirror"},
	{AuditActionRepoImportCancel, "Cancelled an import"},
	{AuditActionRepoImportRetry, "Retried an import"},
	{AuditActionRepoSettingsImport, "Imported a settings file"},
	{AuditActionImportedNameClaim, "Claimed an imported name"},
	{AuditActionImportedNameUndo, "Gave back an imported name"},
	{AuditActionPullReviewDismiss, "Dismissed a review"},
	{AuditActionBranchProtectionBypass, "Bypassed branch protection"},
	{AuditActionTagProtectionCreate, "Added a tag rule"},
	{AuditActionTagProtectionUpdate, "Edited a tag rule"},
	{AuditActionTagProtectionDelete, "Removed a tag rule"},
	{AuditActionTagProtectionBypass, "Bypassed a tag rule"},
	{AuditActionPushRulesUpdate, "Changed the push rules"},
	{AuditActionPushRulesBypass, "Bypassed the push rules"},
	{AuditActionCISourceSharing, "Changed who may use its actions"},
	{AuditActionCIEnvironmentCreate, "Created an environment"},
	{AuditActionCIEnvironmentUpdate, "Changed an environment's rules"},
	{AuditActionCIEnvironmentDelete, "Deleted an environment"},
	{AuditActionCIEnvironmentSecretSet, "Set an environment secret"},
	{AuditActionCIEnvironmentSecretDelete, "Deleted an environment secret"},
	{AuditActionCIEnvironmentBypass, "Deployed without review"},
	{AuditActionSecretScanClose, "Closed a secret alert"},
	{AuditActionSecretScanReopen, "Reopened a secret alert"},
	{AuditActionSecretScanAllow, "Allowed a detected secret"},
	{AuditActionSecretScanMode, "Changed secret scanning rules"},
	{AuditActionSecretScanPaths, "Changed secret scanning paths"},
	{AuditActionSecretScanRuleCreate, "Added a secret scanning rule"},
	{AuditActionSecretScanRuleUpdate, "Edited a secret scanning rule"},
	{AuditActionSecretScanRuleDelete, "Deleted a secret scanning rule"},
	{AuditActionOrgProfileUpdate, "Updated an organization profile"},
	{AuditActionOrgDefaultsUpdate, "Updated organization defaults"},
	{AuditActionOrgRename, "Renamed an organization"},
	{AuditActionOrgDelete, "Deleted an organization"},
	{AuditActionOrgAvatarUpdate, "Changed an organization avatar"},
	{AuditActionOrgAvatarRemove, "Removed an organization avatar"},
	{AuditActionTeamCreate, "Created a team"},
	{AuditActionTeamUpdate, "Updated a team"},
	{AuditActionTeamDelete, "Deleted a team"},
	{AuditActionTeamMemberAdd, "Added a team member"},
	{AuditActionTeamMemberRemove, "Removed a team member"},
	{AuditActionTeamRepoGrant, "Granted a team a repository"},
	{AuditActionTeamRepoRevoke, "Revoked a team's repository"},
	{AuditActionAdminModeEnter, "Entered admin mode"},
	{AuditActionAdminModeLeave, "Left admin mode"},
	{AuditActionAdminModeAction, "Changed something in admin mode"},
	{AuditActionAdminUserCreate, "Created a user"},
	{AuditActionAdminUserSuspend, "Suspended a user"},
	{AuditActionAdminUserUnsuspend, "Unsuspended a user"},
	{AuditActionAdminUserPromote, "Made a user superadmin"},
	{AuditActionAdminUserDemote, "Removed superadmin"},
	{AuditActionAdminUser2FAReset, "Reset two-factor"},
	{AuditActionAdminUserCredentialsRevoke, "Revoked a user's tokens and keys"},
	{AuditActionAdminUserDelete, "Deleted a user"},
	{AuditActionAdminOrgOwnerAdd, "Added an organization owner"},
	{AuditActionAdminSigningKeyRotate, "Rotated the instance signing key"},
	{AuditActionAdminIPAllowlistAdd, "Added an IP allowlist rule"},
	{AuditActionAdminIPAllowlistEnable, "Turned an IP allowlist rule on"},
	{AuditActionAdminIPAllowlistDisable, "Turned an IP allowlist rule off"},
	{AuditActionAdminIPAllowlistDelete, "Deleted an IP allowlist rule"},
	{AuditActionLDAPRolePromote, "LDAP promoted a user"},
	{AuditActionLDAPRoleDemote, "LDAP demoted a user"},
	{AuditActionLDAPSyncAbandon, "Abandoned an LDAP sync"},
}

// In the order the filter lists them. The literals are targets that handlers record without a constant.
var AuditTargetTypes = []AuditChoice{
	{"user", "User"},
	{AuditTargetRepo, "Repository"},
	{AuditTargetOrg, "Organization"},
	{AuditTargetPull, "Pull request"},
	{AuditTargetSecretAlert, "Secret alert"},
	{AuditTargetInstance, "Instance"},
	{AuditTargetInstanceSigningKey, "Instance signing key"},
	{AuditTargetIPAllowlistRule, "IP allowlist rule"},
}

func AuditActionLabel(action string) string { return auditLabel(AuditActions, action) }

func AuditTargetLabel(target string) string { return auditLabel(AuditTargetTypes, target) }

func auditLabel(choices []AuditChoice, value string) string {
	for _, c := range choices {
		if c.Value == value {
			return c.Label
		}
	}
	return ""
}
