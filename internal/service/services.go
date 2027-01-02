package service

import (
	"context"
	"log/slog"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretbox"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type Services struct {
	User               *UserService
	AdminUser          *AdminUserService
	Repo               *RepoService
	Issue              *IssueService
	Pull               *PullService
	Comment            *CommentService
	SSHKey             *SSHKeyService
	SigningKey         *SigningKeyService
	Code               *CodeService
	Symbol             *SymbolService
	RefAccess          *RefAccessService
	InviteList         *InviteListService
	Org                *OrgService
	Team               *TeamService
	Webhook            *WebhookService
	Notification       *NotificationService
	SiteSetting        *SiteSettingService
	Invitation         *InvitationService
	Signup             *SignupService
	Label              *LabelService
	Assignee           *AssigneeService
	Star               *StarService
	Follow             *FollowService
	Release            *ReleaseService
	ReleaseAsset       *ReleaseAssetService
	CommitStatus       *CommitStatusService
	WorkflowRun        *WorkflowRunService
	CIRunner           *CIRunnerService
	CICache            *CICacheService
	CISecret           *CISecretService
	CIEnvironment      *CIEnvironmentService
	ActionSource       *ActionSourceService
	WorkflowLog        *WorkflowLogService
	Milestone          *MilestoneService
	Bulk               *BulkService
	StateEffects       *StateEffects
	PullReview         *PullReviewService
	PullLineComment    *PullLineCommentService
	PullFileView       *PullFileViewService
	PullRead           *PullReadService
	PullEvent          *PullEventService
	Stack              *StackService
	Merge              *MergeService
	MergeQueue         *MergeQueueService
	Search             *SearchService
	AccessToken        *AccessTokenService
	DeviceGrant        *DeviceGrantService
	DeployKey          *DeployKeyService
	BranchProtection   *BranchProtectionService
	TagProtection      *TagProtectionService
	Contribution       *ContributionService
	PushRule           *PushRuleService
	RepoSettingsFile   *RepoSettingsFileService
	Reaction           *ReactionService
	TOTP               *TOTPService
	Passkey            *PasskeyService
	OAuthLink          *OAuthLinkService
	Reauth             *ReauthService
	AuditLog           *AuditService
	AdminMode          *AdminModeService
	IPAllowlist        *IPAllowlistService
	IPGate             *IPAllowlistGate
	Project            *ProjectService
	SSO                *SSOService
	SCIM               *SCIMService
	GroupSync          *GroupSyncService
	SavedReply         *SavedReplyService
	Email              *EmailService
	Digest             *DigestService
	Retention          *RetentionService
	EmailVerifier      *EmailVerificationService
	PasswordReset      *PasswordResetService
	OAuthApp           *OAuthAppService
	Watch              *WatchService
	ThreadSubscription *ThreadSubscriptionService
	Event              *EventService
	Discussion         *DiscussionService
	Gist               *GistService
	Topic              *TopicService
	Index              *IndexService
	Explore            *ExploreService
	Dependency         *DependencyService
	Advisory           *AdvisoryService
	CommitStats        *CommitStatsService
	ContributorStats   *ContributorStatsService
	Attention          *AttentionService
	Language           *LanguageService
	Import             *ImportService
	ImportedAuthor     *ImportedAuthorService
	Deletion           *DeletionService
	IssueCloser        *IssueCloser
	Health             *HealthService
	Avatar             *AvatarService
	Attachment         *AttachmentService
	Export             *ExportService
	SecretAlert        *SecretAlertService
	SecretRule         *SecretRuleService
	SecretScan         *SecretScanService
	PushScan           *PushScanService
	PushVet            *PushVetService
	HeadGrant          *HeadGrantService
	Mirror             *MirrorService
	PushMirror         *PushMirrorService
	Quota              *QuotaService
	Package            *PackageService
	Registry           *RegistryService
	LFS                *LFSService
	LFSGC              *LFSGCService
	RegistryGC         *RegistryGCService
	InstanceSigner     *InstanceSigner
	Push               *PushService
	// Nil when security.secret_key is unset.
	Secrets *secretbox.Box
}

func (s *Services) WithStorage(b storage.Backend) *Services {
	s.Avatar.WithBackend(b)
	s.Attachment.WithBackend(b)
	s.Deletion.WithBackend(b)
	s.ReleaseAsset.WithBackend(b)
	s.Package.WithBackend(b)
	s.WorkflowLog.WithBackend(b)
	s.CICache.WithBackend(b)
	s.ActionSource.WithBackend(b)
	s.Export.WithBackend(b)
	s.Registry.WithBackend(b)
	s.RegistryGC.WithBackend(b)
	s.LFS.WithBackend(b)
	s.LFSGC.WithBackend(b)
	return s
}

func New(stores *store.Stores, cfg *config.Config) *Services {
	secrets, err := secretbox.New([]byte(cfg.Security.SecretKey))
	if err != nil {
		panic(err) // config.Load already refuses a short key
	}
	instanceSigner := NewInstanceSigner(stores.InstanceSigningKey, secrets)
	serverCommits := newServerCommitter(instanceSigner, cfg.Server.BaseURL)
	code := NewCodeService(cfg.Git).WithServerCommits(context.Background(), serverCommits)
	index := NewIndexService(stores.CodeSearch, code)
	webhookSvc := NewWebhookService(stores.Webhook, cfg.Webhook)
	depSvc := NewDependencyService(stores.Dependency, code)
	commitStatsSvc := NewCommitStatsService(stores.CommitStats, stores.User)
	contributorStatsSvc := NewContributorStatsService(stores.ContributorStats, stores.User)
	attentionSvc := NewAttentionService(stores.Issue).WithPullDeps(stores.Pull, stores.PullReview, stores.Mention)
	quotaSvc := NewQuotaService(stores.Repo, stores.User, cfg.Quota, cfg.Git.ReposRoot).WithLFS(stores.LFS)
	repoSvc := NewRepoService(stores.Repo, stores.User, stores.Org, contributorStatsSvc, code, cfg.Git).WithPullStore(stores.Pull).
		WithTransferStore(stores.RepoTransfer).WithAliasStore(stores.RepoAlias).WithMirrorStore(stores.Mirror).WithNoreplyHostFrom(cfg.Server.BaseURL).WithQuota(quotaSvc).WithServerCommits(serverCommits).WithLFS(stores.LFS)
	refAccessSvc := NewRefAccessService(stores.InviteList, repoSvc, code)
	code.refAccess, code.quota = refAccessSvc, quotaSvc
	pushMirrorSvc := NewPushMirrorService(stores.PushMirror, stores.Repo, secrets, cfg.Git, cfg.Mirror).WithPrivateRefs(refAccessSvc)
	mirrorSvc := NewMirrorService(stores.Mirror, stores.Repo, repoSvc, webhookSvc, index, depSvc, secrets, cfg.Git, cfg.Mirror)
	orgSvc := NewOrgService(stores.Org, stores.Repo, stores.User, cfg.Git).WithStarStore(stores.Star).WithRepoService(repoSvc).WithQuota(quotaSvc).WithServerCommits(serverCommits)
	teamSvc := NewTeamService(stores.Team, orgSvc)
	languageSvc := NewLanguageService(code, repoSvc)
	repoSvc.WithLanguageService(languageSvc)
	siteSettingSvc := NewSiteSettingService(stores.SiteSetting, stores.User)
	symbolSvc := NewSymbolService(code, stores.Symbol, cfg.CodeNavigation).WithSiteSettings(siteSettingSvc)
	repoSvc.WithSymbols(symbolSvc)
	emailSvc := NewEmailService(cfg.SMTP).WithLinks(cfg.Server.BaseURL, cfg.Auth.JWTSecret)
	emailVerificationSvc := NewEmailVerificationService(stores.EmailVerification, stores.User, emailSvc, cfg.Server.BaseURL)
	userSvc := NewUserService(stores.User, cfg.Auth).WithRepoService(repoSvc).WithNoreplyHostFrom(cfg.Server.BaseURL).WithAccounts(cfg.Accounts, cfg.Git.ReposRoot).
		WithEmailVerification(emailVerificationSvc).WithSecurityNotices(emailSvc)
	auditSvc := NewAuditService(stores.AuditLog)
	refAccessSvc.audit = auditSvc
	groupSyncSvc := NewGroupSyncService(stores.GroupSync, auditSvc)
	teamSvc.WithGroupSync(groupSyncSvc)
	totpSvc := NewTOTPService(stores.User).WithSecurityNotices(emailSvc)
	passkeySvc := NewPasskeyService(stores.Passkey, stores.User, auditSvc, cfg.Server.BaseURL).WithSecurityNotices(emailSvc)
	ssoSvc := NewSSOService(stores.SSO, stores.User, cfg.Auth, siteSettingSvc).WithSecrets(secrets).WithImportConfig(cfg.Import)
	reauthSvc := NewReauthService(stores.User, totpSvc).WithEmailCodes(emailSvc).WithPasskeys(passkeySvc).
		WithProviderSignIn(stores.OAuthState, ssoSvc, cfg.OAuth.GoogleConfigured())
	userSvc.WithReauth(reauthSvc)
	code.WithSignatures(context.Background(), NewSignatureService(stores.GPGKey, stores.SSHSigningKey, userSvc).WithInstanceKeys(stores.InstanceSigningKey))
	emailVerificationSvc.WithAdditionalEmails(stores.UserEmail, reauthSvc)
	threadSubSvc := NewThreadSubscriptionService(stores.ThreadSubscription, stores.Watch)
	secretAlertSvc := NewSecretAlertService(stores.SecretAlert)
	notifSvc := NewNotificationService(stores.Notification, stores.Watch, repoSvc, emailSvc, userSvc).WithThreadSubscriptions(threadSubSvc).
		WithUnsubscribeLinks(cfg.Auth.JWTSecret)
	secretRuleSvc := NewSecretRuleService(stores.SecretRule)
	secretScanSvc := NewSecretScanService(stores.SecretScan, stores.Repo, secretAlertSvc, notifSvc, cfg.Git, cfg.SecretScanning).WithRules(secretRuleSvc).WithRefAccess(refAccessSvc)
	secretRuleSvc.OnChange(secretScanSvc.Wake)
	secretRuleSvc.WithTrier(secretScanSvc)
	mirrorSvc.WithSecretScans(secretScanSvc).WithNotifications(notifSvc).WithPushMirrors(pushMirrorSvc)
	commitStatusSvc := NewCommitStatusService(stores.CommitStatus, stores.Repo, stores.Pull, stores.BranchProtection, code)
	avatarSvc := NewAvatarService(stores.User, stores.Org, stores.Avatar, orgSvc)
	attachmentSvc := NewAttachmentService(stores.Attachment)
	repoSvc.WithAttachments(attachmentSvc)
	releaseAssetSvc := NewReleaseAssetService(stores.ReleaseAsset, cfg.Release)
	repoSvc.WithReleaseAssets(releaseAssetSvc)
	userSvc.WithAvatars(avatarSvc)
	exportSvc := NewExportService(stores.Export, stores.User, emailSvc, cfg.Server.BaseURL)
	userSvc.WithExports(exportSvc)
	orgSvc.WithAvatars(avatarSvc)
	pullEventSvc := NewPullEventService(stores.PullEvent)
	stackSvc := NewStackService(stores.Stack, stores.Pull).WithRefAccess(refAccessSvc)
	repoSvc.WithBans(stores.Contribution)
	headGrantSvc := NewHeadGrantService(stores.Pull, repoSvc, refAccessSvc, code, pullEventSvc, auditSvc)
	contributionSvc := NewContributionService(stores.Contribution, repoSvc).WithPeople(stores.User, stores.Team, auditSvc, notifSvc)
	pullSvc := NewPullService(stores.Pull, stores.Repo, repoSvc).WithAutoMergeNotifier(notifSvc).WithReviewThreads(stores.PullReviewThread).WithCIDeps(
		code, commitStatusSvc, stores.PullReview, stores.Label, stores.Assignee, stores.Comment,
	).WithReviewerDeps(stores.ContributorStats, stores.User).WithMentionStore(stores.Mention).WithIssueStore(stores.Issue).WithBranchProtections(stores.BranchProtection).WithThreadSubscriptions(threadSubSvc).WithPullEvents(pullEventSvc).WithStacks(stackSvc).WithRefAccess(refAccessSvc).WithContributions(contributionSvc)
	ciSecretSvc := NewCISecretService(stores.CISecret, secrets, repoSvc)
	ciCacheSvc := NewCICacheService(stores.CICache, stores.WorkflowRun, stores.Repo, stores.Pull, cfg.CI)
	workflowLogSvc := NewWorkflowLogService(stores.WorkflowLog, cfg.CI).WithSecrets(ciSecretSvc).WithCaches(ciCacheSvc)
	repoSvc.WithWorkflowLogs(workflowLogSvc)
	actionSourceSvc := NewActionSourceService(stores.WorkflowRun, stores.CIActionSource, stores.Repo, stores.User, repoSvc, code, auditSvc, cfg.CI, cfg.Server.BaseURL).WithMaxObjectBytes(cfg.Git.MaxObjectBytes)
	workflowLogSvc.WithActionSources(actionSourceSvc)
	userSvc.WithWorkflowLogs(workflowLogSvc)
	orgSvc.WithWorkflowLogs(workflowLogSvc)
	workflowRunSvc := NewWorkflowRunService(stores.WorkflowRun, stores.Repo, stores.User, stores.Pull, repoSvc, code, cfg.CI, cfg.Server.BaseURL).WithSchedules(stores.WorkflowSchedule).WithSecrets(ciSecretSvc).WithSources(actionSourceSvc).WithContributions(contributionSvc)
	mirrorSvc.WithDefaultBranchMoved(workflowRunSvc.SyncSchedules)
	pullSvc.WithRuns(workflowRunSvc)
	workflowRunSvc.WithCompleted(func(run model.WorkflowRun) {
		repo, err := stores.Repo.GetByID(context.Background(), run.RepoID)
		if err != nil {
			slog.Warn("workflow_run webhook: repo lookup failed", "repo_id", run.RepoID, "error", err)
			return
		}
		if run.Status == model.CIStatusFailure {
			failed := run
			concurrency.Go("notify.run_failed", func() { notifSvc.NotifyRunFailed(context.Background(), *repo, failed) })
		}
		// The branch can have become private since the Run started.
		if now, err := stores.WorkflowRun.GetRun(context.Background(), run.ID); err != nil || now.Private() {
			if err != nil {
				slog.Warn("workflow_run webhook: run lookup failed", "run_id", run.ID, "error", err)
			}
			return
		}
		// A pull request Run's ref is refs/pull/N/head, which names no branch; the pull request's head branch does.
		if run.PullRequestID != nil {
			if pr, err := stores.Pull.GetByID(context.Background(), *run.PullRequestID); err == nil {
				run.Ref = "refs/heads/" + pr.HeadBranch
			}
		}
		webhookSvc.DispatchAsync(repo.ID, "workflow_run", webhookSvc.WorkflowRunPayload(*repo, run, workflowRunSvc.runURL(repo, &run)))
	})
	repoSvc.WithAfterMove(func(old model.Repository) {
		cur, err := stores.Repo.GetByID(context.Background(), old.ID)
		if err != nil {
			slog.Warn("repository webhook: repo lookup failed", "repo_id", old.ID, "error", err)
			return
		}
		action := "renamed"
		if cur.OwnerName != old.OwnerName {
			action = "transferred"
		}
		webhookSvc.Dispatch(cur.ID, "repository", webhookSvc.RepositoryPayload(action, *cur, old))
	})
	eventSvc := NewEventService(stores.Event, stores.User, stores.Repo)
	ipGate := NewIPAllowlistGate(stores.IPAllowlist.EnabledCIDRs)
	ssoSvc.WithAudit(auditSvc).WithGroupSync(groupSyncSvc)
	issueCloser := NewIssueCloser(stores.Issue, stores.IssueEvent, stores.Repo, repoSvc, webhookSvc, notifSvc, eventSvc)
	passwordResetSvc := NewPasswordResetService(stores.PasswordReset, stores.User, reauthSvc, emailSvc, cfg.Server.BaseURL).WithPasskeys(passkeySvc)
	issueSvc := NewIssueService(stores.Issue, stores.Repo, stores.Pull, repoSvc).WithMentionStore(stores.Mention).WithEventStore(stores.IssueEvent).WithThreadSubscriptions(threadSubSvc).WithContributions(contributionSvc)
	ciEnvironmentSvc := NewCIEnvironmentService(stores.CIEnvironment, stores.User, stores.Team, ciSecretSvc, repoSvc, auditSvc).WithRuns(workflowRunSvc)
	workflowRunSvc.WithEnvironments(ciEnvironmentSvc, func(repo model.Repository, run model.WorkflowRun, env model.CIEnvironment, users []int64) {
		notifSvc.NotifyDeploymentReview(context.Background(), repo, run, env.Name, users)
	})
	branchProtectionSvc := NewBranchProtectionService(stores.BranchProtection, stores.PullReview, stores.CommitStatus).
		WithRules(stores.Repo, stores.User, stores.Team, stores.PullReviewThread, code, instanceSigner, repoSvc, auditSvc)
	refAccessSvc.rules = branchProtectionSvc
	pushRuleSvc := NewPushRuleService(stores.PushRule, branchProtectionSvc)
	tagProtectionSvc := NewTagProtectionService(stores.TagProtection, branchProtectionSvc)
	tokenRevoker := NewTokenRevoker(stores.AccessToken, auditSvc, notifSvc).WithSCIM(stores.SCIM, stores.User)
	secretScanSvc.WithTokenResolver(tokenRevoker)
	pushScanSvc := NewPushScanService(secretAlertSvc, cfg.SecretScanning, cfg.Server.BaseURL).WithNotifier(singleAlertNotifier{notifSvc}).
		WithTokenResolver(tokenRevoker).WithRules(secretRuleSvc).WithHistoryScans(secretScanSvc.MarkPending).WithCode(code)
	packageSvc := NewPackageService(stores.Package, stores.User, cfg.Quota).WithLimits(cfg.Packages).WithAccess(repoSvc, orgSvc)
	repoSvc.WithPackages(packageSvc)
	userSvc.WithPackages(packageSvc)
	orgSvc.WithPackages(packageSvc)
	accessTokenSvc := NewAccessTokenService(stores.AccessToken, stores.User).WithAdminTargets(repoSvc, orgSvc)
	registrySvc := NewRegistryService(stores.Registry, packageSvc, cfg.Registry).WithAuth(accessTokenSvc, repoSvc, cfg.Auth.JWTSecret, cfg.Server.BaseURL)
	lfsSvc := NewLFSService(stores.LFS, repoSvc, stores.User, stores.DeployKey, cfg.LFS, cfg.Auth.JWTSecret, cfg.Server.BaseURL).WithQuota(quotaSvc)
	mirrorSvc.WithLFS(lfsSvc)
	labelSvc := NewLabelService(stores.Label, stores.Repo, stores.Issue, stores.Pull, stores.Discussion)
	assigneeSvc := NewAssigneeService(stores.Assignee, stores.Repo, stores.Issue, stores.Pull, stores.User).WithThreadSubscriptions(threadSubSvc).WithNotifications(notifSvc).WithRefAccess(refAccessSvc)
	milestoneSvc := NewMilestoneService(stores.Milestone, stores.Repo)
	stateEffects := NewStateEffects(webhookSvc, notifSvc, eventSvc, pullEventSvc)
	pushSvc := NewPushService(repoSvc, code, webhookSvc, eventSvc, issueCloser, index, depSvc).WithSecretScan(pushScanSvc).WithWorkflowRuns(workflowRunSvc).WithPushMirrors(pushMirrorSvc).WithStacks(stackSvc).WithHeadGrants(headGrantSvc)
	repoSvc.WithDefaultBranchMoved(func(ctx context.Context, repoID int64) {
		workflowRunSvc.SyncSchedules(ctx, repoID)
		pushSvc.DefaultBranchMoved(repoID)
	})
	repoSvc.outrun = pullSvc.disarmOutrun
	contributionSvc.catchUp, repoSvc.catchUp = pushSvc.CatchUpForks, pushSvc.CatchUpForks
	stackSvc.WithTimeline(pullEventSvc, webhookSvc, stores.User).WithRestack(code, branchProtectionSvc, stores.PullReview, pushSvc)
	stateEffects.WithStacks(stackSvc)
	commentSvc := NewCommentService(stores.Comment, stores.Mention, stores.Issue, stores.Pull, userSvc, notifSvc).WithThreadSubscriptions(threadSubSvc).WithTeamMentions(teamSvc).WithContributions(contributionSvc)
	scimSvc := NewSCIMService(stores.SCIM, stores.SSO, stores.User, userSvc, auditSvc, cfg.Server.BaseURL).WithSecurityNotices(emailSvc).WithGroups(groupSyncSvc)
	svc := &Services{
		User:               userSvc,
		AdminUser:          NewAdminUserService(stores.User, stores.Passkey, userSvc, auditSvc).WithSecurityNotices(emailSvc).WithPasswordResets(passwordResetSvc).WithSCIM(scimSvc),
		Repo:               repoSvc,
		Issue:              issueSvc,
		Pull:               pullSvc,
		Comment:            commentSvc,
		SSHKey:             NewSSHKeyService(stores.SSHKey, stores.User, stores.DeployKey),
		SigningKey:         NewSigningKeyService(stores.GPGKey, stores.SSHSigningKey),
		Code:               code,
		RefAccess:          refAccessSvc,
		InviteList:         NewInviteListService(refAccessSvc, repoSvc, code).WithNotifications(notifSvc),
		Org:                orgSvc,
		Team:               teamSvc,
		Webhook:            webhookSvc,
		Notification:       notifSvc,
		SiteSetting:        siteSettingSvc,
		Invitation:         NewInvitationService(stores.Invitation).WithOrgs(stores.Org),
		Signup:             NewSignupService(stores.SignupToken, stores.User, emailSvc, cfg.Server.BaseURL),
		Label:              labelSvc,
		Assignee:           assigneeSvc,
		Star:               NewStarService(stores.Star, stores.Repo, stores.User),
		Follow:             NewFollowService(stores.Follow, stores.User).WithNotifications(notifSvc),
		Release:            NewReleaseService(stores.Release, stores.Repo, code).WithAssets(releaseAssetSvc).WithPushMirrors(pushMirrorSvc).WithTagRules(tagProtectionSvc).WithPushRules(pushRuleSvc).WithSecretScan(pushScanSvc),
		ReleaseAsset:       releaseAssetSvc,
		CommitStatus:       commitStatusSvc,
		WorkflowRun:        workflowRunSvc,
		WorkflowLog:        workflowLogSvc,
		CIRunner:           NewCIRunnerService(stores.CIRunner, workflowRunSvc, stores.Repo, cfg.Server.BaseURL).WithSecrets(ciSecretSvc),
		CICache:            ciCacheSvc,
		CISecret:           ciSecretSvc,
		CIEnvironment:      ciEnvironmentSvc,
		ActionSource:       actionSourceSvc,
		Milestone:          milestoneSvc,
		StateEffects:       stateEffects,
		Bulk:               NewBulkService(repoSvc, stores.Issue, stores.Pull, issueSvc, pullSvc, labelSvc, assigneeSvc, milestoneSvc, pullEventSvc).WithSideEffects(stateEffects),
		PullReview:         NewPullReviewService(stores.PullReview, stores.Pull, stores.Repo, stores.BranchProtection).WithTeams(stores.Team).WithThreadSubscriptions(threadSubSvc).WithNotifications(notifSvc, webhookSvc).WithComments(commentSvc).WithCode(code).WithRefAccess(refAccessSvc),
		PullFileView:       NewPullFileViewService(stores.PullFileView, stores.Pull, stores.Repo),
		PullRead:           NewPullReadService(stores.PullRead, stores.Pull, stores.Repo),
		PullLineComment:    NewPullLineCommentService(stores.PullLineComment, stores.PullReviewThread, stores.Pull, stores.Repo, code).WithWriteAccess(repoSvc).WithThreadSubscriptions(threadSubSvc).WithNotifications(notifSvc).WithContributions(contributionSvc),
		PullEvent:          pullEventSvc,
		Symbol:             symbolSvc,
		Stack:              stackSvc,
		Search:             NewSearchService(stores.Search),
		AccessToken:        accessTokenSvc,
		DeviceGrant:        NewDeviceGrantService(stores.DeviceGrant, stores.AccessToken, stores.User).WithEmail(emailSvc),
		DeployKey:          NewDeployKeyService(stores.DeployKey, stores.SSHKey),
		BranchProtection:   branchProtectionSvc,
		TagProtection:      tagProtectionSvc,
		Contribution:       contributionSvc,
		PushRule:           pushRuleSvc,
		RepoSettingsFile:   NewRepoSettingsFileService(stores.RepoSettings, stores.User, stores.Team, repoSvc).WithEffects(workflowRunSvc, pullSvc, auditSvc).WithContributions(contributionSvc),
		Reaction:           NewReactionService(stores.Reaction).WithContributions(contributionSvc),
		TOTP:               totpSvc,
		Passkey:            passkeySvc,
		OAuthLink:          NewOAuthLinkService(stores.User, stores.OAuthState, totpSvc, emailSvc),
		Reauth:             reauthSvc,
		AuditLog:           auditSvc,
		AdminMode:          NewAdminModeService(stores.AdminMode, auditSvc, cfg.Auth.AdminModeTTL).WithRefAccess(refAccessSvc),
		IPAllowlist:        NewIPAllowlistService(stores.IPAllowlist, ipGate),
		IPGate:             ipGate,
		Project:            NewProjectService(stores.Project, repoSvc).WithConvertDeps(issueSvc, stores.Issue, stores.Label, stores.Assignee),
		SSO:                ssoSvc,
		SCIM:               scimSvc,
		GroupSync:          groupSyncSvc,
		SavedReply:         NewSavedReplyService(stores.SavedReply),
		Email:              emailSvc,
		Digest:             NewDigestService(stores.User, notifSvc, emailSvc),
		Retention:          NewRetentionService(stores.Webhook, stores.Notification, cfg.Retention),
		EmailVerifier:      emailVerificationSvc,
		PasswordReset:      passwordResetSvc,
		OAuthApp:           NewOAuthAppService(stores.OAuthApp, stores.OAuthAuthorization, stores.User),
		Watch:              NewWatchService(stores.Watch, stores.Repo),
		ThreadSubscription: threadSubSvc,
		Event:              eventSvc,
		Discussion:         NewDiscussionService(stores.Discussion, stores.Repo).WithThreadSubscriptions(threadSubSvc).WithContributions(contributionSvc),
		Gist:               NewGistService(stores.Gist),
		Topic:              NewTopicService(stores.Topic),
		Index:              index,
		Explore:            NewExploreService(stores.Explore),
		Dependency:         depSvc,
		Advisory:           NewAdvisoryService(stores.Advisory),
		CommitStats:        commitStatsSvc,
		ContributorStats:   contributorStatsSvc,
		Attention:          attentionSvc,
		Language:           languageSvc,
		ImportedAuthor:     NewImportedAuthorService(stores.ImportedAuthor),
		Deletion:           NewDeletionService(stores.Deletion, repoSvc).WithPulls(code, stores.Pull, stackSvc, refAccessSvc, symbolSvc).WithWebhooks(webhookSvc).WithRequests(contributionSvc, notifSvc),
		Import:             NewImportService(repoSvc, stores.Import, cfg.Git, cfg.Import).WithSecrets(secrets).WithMirrors(mirrorSvc).WithSecretScans(secretScanSvc).WithLFS(lfsSvc).WithRecords(stores.ImportItem, stores.ImportedAuthor, attachmentSvc).WithReleaseAssets(releaseAssetSvc).WithRegistry(registrySvc),
		IssueCloser:        issueCloser,
		Health:             NewHealthService(stores.Health, cfg.Git.ReposRoot),
		Avatar:             avatarSvc,
		Attachment:         attachmentSvc,
		Export:             exportSvc,
		SecretAlert:        secretAlertSvc,
		SecretRule:         secretRuleSvc,
		SecretScan:         secretScanSvc,
		PushScan:           pushScanSvc,
		PushVet:            NewPushVetService(branchProtectionSvc, pushScanSvc).WithPackLimits(packLimits(cfg.Git)).WithQuota(quotaSvc).WithLFS(stores.LFS, cfg.LFS).WithPrivateRefs(refAccessSvc).WithTagRules(tagProtectionSvc).WithPushRules(pushRuleSvc).WithHeadGrants(repoSvc, headGrantSvc),
		HeadGrant:          headGrantSvc,
		Mirror:             mirrorSvc,
		PushMirror:         pushMirrorSvc,
		Quota:              quotaSvc,
		Package:            packageSvc,
		Registry:           registrySvc,
		RegistryGC:         NewRegistryGCService(stores.Registry, cfg.Registry),
		LFSGC:              NewLFSGCService(stores.LFS, cfg.LFS).WithRepos(stores.Repo, cfg.Git.ReposRoot),
		LFS:                lfsSvc,
		Push:               pushSvc,
		InstanceSigner:     instanceSigner,
		Secrets:            secrets,
	}
	svc.Merge = NewMergeService(svc)
	svc.MergeQueue = NewMergeQueueService(stores.MergeQueue, svc)
	svc.Deletion.WithMergeQueue(svc.MergeQueue)
	svc.InviteList.WithMergeQueue(svc.MergeQueue)
	pullEventSvc.WithMergeQueue(svc.MergeQueue)
	pushSvc.WithMergeQueue(svc.MergeQueue)
	workflowRunSvc.WithChecksChanged(func(repoID int64, sha string, result checksResult) {
		svc.MergeQueue.Wake(repoID)
		if result == checksUnread {
			return
		}
		concurrency.Go("auto_merge.run", func() {
			repo, err := stores.Repo.GetByID(context.Background(), repoID)
			if err != nil {
				slog.Warn("auto-merge: repo lookup after a run failed", "repo_id", repoID, "error", err)
				return
			}
			svc.Merge.ChecksChanged(repo.OwnerName, repo.Name, sha, result == checksFailed)
		})
	})
	return svc
}
