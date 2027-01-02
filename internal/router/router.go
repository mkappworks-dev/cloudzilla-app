package router

import (
	"io/fs"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/assets"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/handler"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// Per client IP, so /register can't be used to probe many emails for existing accounts.
const (
	accountCreationLimit  = 10
	accountCreationWindow = 15 * time.Minute
)

// Per client IP and route, on top of the per-account email cooldown and the per-user limit on wrong two-factor codes.
const (
	passwordResetLimit  = 10
	passwordResetWindow = 15 * time.Minute
)

const (
	// Room for a person retrying a mistyped password; too few to guess passwords or probe emails at scale.
	loginAttemptLimit = 30
	// Short enough that a locked-out person can soon retry; caps a guesser at 120 tries an hour.
	loginAttemptWindow = 15 * time.Minute
)

const (
	// Two requests per sign-in, so the same number of tries as loginAttemptLimit.
	passkeyRequestLimit  = 60
	passkeyRequestWindow = 15 * time.Minute
)

const logSearchPerMinute = 60

const (
	symbolLookupsPerMinute  = 60
	symbolSearchesPerMinute = 120
	symbolRepeatsPerMinute  = 120
	outlinesPerMinute       = 60
	expansionsPerMinute     = 120
)

// Device login codes are unauthenticated, so the per-IP budget caps how many an address can mint.
const (
	deviceCodeLimit  = 20
	deviceCodeWindow = time.Hour
)

// Typing codes is the only way to find a pending device login, so each user gets a small budget of tries.
const (
	deviceEntryLimit  = 50
	deviceEntryWindow = time.Hour
)

// Markdown highlighting caps a page's bodies together, on top of each body's own cap.
const requestHighlightBytes = 1 << 20

var requestHighlightTime = time.Second

func symbolLimits(perMinute int, onLimited http.HandlerFunc) func(http.Handler) http.Handler {
	first := middleware.PersonRateLimit(perMinute, time.Minute, onLimited)
	again := middleware.PersonRateLimit(symbolRepeatsPerMinute, time.Minute, onLimited)
	return func(next http.Handler) http.Handler {
		firstTime, repeated := first(next), again(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Has("again") {
				repeated.ServeHTTP(w, r)
			} else {
				firstTime.ServeHTTP(w, r)
			}
		})
	}
}

func New(services *service.Services, cfg *config.Config, frontend fs.FS) (http.Handler, error) {
	trustedProxies, err := middleware.ParseTrustedProxies(cfg.Server.TrustedProxies)
	if err != nil {
		return nil, err
	}
	r := chi.NewRouter()
	h := handler.New(services, cfg)

	r.Use(middleware.Metrics)
	r.Use(chiMiddleware.RequestID)
	// One instance, so the page and API search routes draw on the same per-client budget.
	logSearchLimit := middleware.RateLimit(logSearchPerMinute, time.Minute)
	// One instance, so asking for a challenge and answering it draw on the same per-client budget.
	passkeyLimit := middleware.RateLimit(passkeyRequestLimit, passkeyRequestWindow)
	r.Use(middleware.SecurityHeaders(cfg.Server.IsHTTPS()))
	r.Use(middleware.ClientIP(trustedProxies))
	r.Use(h.Recoverer)
	r.Use(middleware.Logger)
	// DECISION(ip-allowlist-first): ahead of rate limiting and the setup redirect, so a refused address spends no budget
	// and learns nothing. Remove only together with the IP allowlist.
	r.Use(middleware.IPAllowlist(services.IPGate))
	// After the logs above, which show the path as sent and so who still calls the old ones.
	r.Use(middleware.APIAlias)
	r.Use(middleware.CORS(cfg.Server.BaseURL))
	if rl := cfg.RateLimit; rl.Enabled {
		r.Use(middleware.APIRateLimit(middleware.APIRateLimitConfig{
			Window: rl.Window,
			Budgets: map[string]middleware.RateBudget{
				middleware.ResourceCore:     middleware.RateBudget(rl.Core),
				middleware.ResourceGit:      middleware.RateBudget(rl.Git),
				middleware.ResourceArchive:  middleware.RateBudget(rl.Archive),
				middleware.ResourceSearch:   middleware.RateBudget(rl.Search),
				middleware.ResourceRegistry: middleware.RateBudget(rl.Registry),
				middleware.ResourceLFS:      middleware.RateBudget(rl.LFS),
				middleware.ResourceSCIM:     middleware.RateBudget(rl.SCIM),
			},
			JWTSecret:  cfg.Auth.JWTSecret,
			CookieName: cfg.Auth.CookieName,
			PAT:        services.AccessToken,
			OAuth:      services.OAuthApp,
			Registry:   services.Registry,
			LFS:        services.LFS,
			Workflow:   services.CIRunner,
			SCIM:       services.SCIM,
			OnLimited:  h.RateLimited,
		}))
	}
	// CSRF parses forms ahead of routing, so the cap is global and sized for the largest form, New file's contents. The
	// Upload files form is a streamed upload (middleware.IsStreamedUpload) under its route's own cap.
	r.Use(middleware.MaxFormBodySize(handler.MaxNewFileBodyBytes))
	r.Use(middleware.CSRF(cfg.Auth.CookieSecure))
	r.Use(middleware.RequireSetup(services.SiteSetting))
	r.Use(middleware.HighlightBudget(requestHighlightBytes, requestHighlightTime))

	sessions := middleware.WithSessionStates(services.User)
	adminMode := middleware.WithAdminMode(handler.AdminModeCookie(cfg.Auth.CookieName), services.AdminMode)
	workflowTokens := middleware.WithWorkflowTokens(services.CIRunner)
	authMW := middleware.Auth(cfg.Auth.JWTSecret, cfg.Auth.CookieName, services.AccessToken, services.OAuthApp, h.Unauthorized, sessions, workflowTokens, adminMode)
	optAuthMW := middleware.OptionalAuth(cfg.Auth.JWTSecret, cfg.Auth.CookieName, services.AccessToken, services.OAuthApp, sessions, workflowTokens, adminMode)
	// DECISION(git-no-admin-mode): Git transport never honours admin mode, which is for the web UI only. Remove only if
	// admin mode is meant to reach Git.
	gitAuthMW := middleware.OptionalAuth(cfg.Auth.JWTSecret, cfg.Auth.CookieName, services.AccessToken, services.OAuthApp, sessions, workflowTokens)
	apiBodyLimit := middleware.MaxBodySize(1 << 20)
	// optAuthMW runs again on a 404 only, to learn who is asking before an old repo path redirects.
	r.Use(middleware.RepoAlias(services.Repo, optAuthMW))
	r.Use(middleware.UserAlias(services.User))
	r.Use(h.DeletedConversations(optAuthMW, r))

	superadminMW := middleware.RequireSuperadmin(h.Forbidden)

	r.NotFound(h.NotFound)

	r.Get("/setup", h.PageSetup)
	r.Post("/setup", h.PageSetupSubmit)

	r.Get("/invite/{token}", h.PageInvite)
	r.With(middleware.RateLimit(accountCreationLimit, accountCreationWindow)).Post("/invite/{token}", h.PageInviteSubmit)

	r.With(authMW, superadminMW).Get("/admin/settings", h.PageAdminSettings)
	r.With(authMW, superadminMW).Get("/admin/users", h.PageAdminUsers)
	r.With(authMW, superadminMW).Get("/admin/users/{username}", h.PageAdminUser)
	r.With(authMW, superadminMW).Get("/admin/repositories", h.PageAdminRepos)
	r.With(authMW, superadminMW).Get("/admin/organizations", h.PageAdminOrgs)
	r.With(authMW, superadminMW).Get("/admin/audit-log", h.PageAuditLog)
	r.With(authMW, superadminMW).Get("/admin/mirrors", h.PageAdminMirrors)
	r.With(authMW, superadminMW).Get("/admin/secret-scanning", h.PageAdminSecretScanning)
	r.With(authMW, superadminMW).Post("/admin/secret-scanning/modes", h.SaveAdminSecretModes)
	r.With(authMW, superadminMW).Post("/admin/secret-scanning/paths", h.SaveAdminSecretPaths)
	r.With(authMW, superadminMW).Post("/admin/secret-scanning/rules", h.SaveAdminSecretRule)
	r.With(authMW, superadminMW).Post("/admin/secret-scanning/rules/try", h.TryAdminSecretRule)
	r.With(authMW, superadminMW).Post("/admin/secret-scanning/rules/delete", h.DeleteAdminSecretRule)
	if cfg.CI.Enabled {
		r.With(authMW, superadminMW).Get("/admin/runners", h.PageAdminRunners)
		r.With(authMW, superadminMW).Post("/admin/runners/tokens", h.CreateAdminRunnerToken)
		r.With(authMW, superadminMW).Post("/admin/runners/{id}/revoke", h.RevokeAdminRunner)
	}
	r.With(authMW, superadminMW).Get("/admin/sso", h.PageSSOSettings)
	r.With(authMW, superadminMW).Post("/admin/sso", h.SaveSSOConfig)
	r.With(authMW, superadminMW).Get("/admin/access-policies", h.PageAdminAccessPolicies)
	r.With(authMW, superadminMW).Post("/admin/sso/test", h.TestSSOConfig)
	r.With(authMW, superadminMW).Get("/admin/mode", h.PageAdminMode)
	r.With(authMW).Post("/admin/mode", h.EnterAdminMode)
	r.With(authMW).Post("/admin/mode/leave", h.LeaveAdminMode)

	r.With(optAuthMW).Get("/search", h.PageSearch)
	r.With(optAuthMW).Get("/search/code", h.PageCodeSearch)
	r.With(optAuthMW).Get("/search/suggest", h.SearchSuggest)
	r.With(authMW).Get("/search/people", h.SuggestNames)
	r.With(optAuthMW).Get("/search/palette", h.PaletteResults)
	r.With(optAuthMW).Get("/search/palette/files", h.PaletteFiles)

	r.With(optAuthMW).Get("/", h.PageHome)
	r.With(optAuthMW).Get("/explore", h.PageExplore)
	r.With(optAuthMW).Get("/terms", h.PageTerms)
	r.With(optAuthMW).Get("/login", h.PageLogin)
	r.With(optAuthMW).Get("/register", h.PageRegister)
	r.With(optAuthMW, middleware.RateLimit(accountCreationLimit, accountCreationWindow)).Post("/register", h.PageRegisterSubmit)
	r.Get("/register/complete/{token}", h.PageRegisterComplete)
	r.With(middleware.RateLimit(accountCreationLimit, accountCreationWindow)).Post("/register/complete/{token}", h.PageRegisterCompleteSubmit)
	r.With(optAuthMW, middleware.RateLimit(loginAttemptLimit, loginAttemptWindow)).Post("/login", h.PageLoginSubmit)
	r.With(optAuthMW).Get("/verify-email", h.PageVerifyEmail)
	r.With(optAuthMW).Post("/verify-email", h.VerifyEmailSubmit)
	r.With(passkeyLimit).Post("/auth/passkey", h.PasskeySignIn)
	r.With(middleware.NoStore, apiBodyLimit, passkeyLimit).Post("/api/v1/auth/passkey/options", h.PasskeySignInOptions)
	r.With(middleware.NoStore, apiBodyLimit, passkeyLimit).Post("/api/v1/auth/passkey/reset-options", h.PasskeyResetOptions)
	r.Get("/auth/password/forgot", h.PageForgotPassword)
	r.With(middleware.RateLimit(passwordResetLimit, passwordResetWindow)).Post("/auth/password/forgot", h.ForgotPasswordSubmit)
	r.Get("/auth/password/reset/{token}", h.PageResetPassword)
	r.With(middleware.RateLimit(passwordResetLimit, passwordResetWindow)).Post("/auth/password/reset/{token}", h.ResetPasswordSubmit)
	r.With(authMW).Get("/settings", h.PageSettings)
	r.With(authMW).Post("/settings/profile", h.UpdateProfile)
	r.With(authMW, middleware.MaxBodySize(handler.AvatarBodyBytes)).Post("/settings/avatar", h.UploadUserAvatar)
	r.With(authMW).Post("/settings/avatar/delete", h.RemoveUserAvatar)
	r.With(authMW).Post("/settings/profile-readme", h.UpdateProfileReadme)
	r.With(authMW).Post("/settings/email", h.UpdateEmailSettings)
	r.With(authMW).Post("/settings/email/resend-verification", h.ResendVerificationEmail)
	r.With(authMW).Post("/settings/emails", h.AddUserEmail)
	r.With(authMW).Post("/settings/emails/{id}/remove", h.RemoveUserEmail)
	r.With(authMW).Post("/settings/imported/{id}/claim", h.ClaimImportedName)
	r.With(authMW).Post("/settings/imported/{id}/dismiss", h.DismissImportedName)
	r.With(authMW).Post("/settings/imported/{id}/undo", h.UndoImportedName)
	r.With(authMW).Post("/settings/sessions/revoke", h.RevokeSessions)
	r.With(authMW).Post("/settings/password", h.ChangePassword)
	r.With(authMW).Post("/settings/confirm-code", h.SendConfirmCode)
	r.With(authMW).Post("/settings/reauth/{provider}", h.StartProviderSignIn)
	r.With(authMW).Post("/settings/notifications", h.UpdateNotificationSettings)
	r.With(authMW).Post("/settings/appearance", h.UpdateAppearanceSettings)
	r.With(authMW).Post("/settings/keyboard", h.UpdateKeyboardSettings)
	r.With(authMW).Post("/settings/export", h.RequestExport)
	r.With(authMW).Post("/settings/export/{id}/download", h.DownloadExport)
	r.With(authMW).Post("/settings/delete-account", h.DeleteAccount)
	r.With(authMW).Post("/settings/connected-accounts/google", h.ConnectGoogle)
	r.With(authMW).Post("/settings/connected-accounts/google/disconnect", h.DisconnectGoogle)
	r.With(authMW).Get("/organizations", h.PageOrganizations)
	r.With(authMW).Get("/organizations/new", h.PageNewOrganization)
	r.With(authMW).Post("/organizations/new", h.CreateOrganization)
	r.With(authMW).Get("/notifications", h.PageNotifications)
	r.With(optAuthMW).Get("/notifications/unsubscribe/{token}", h.PageUnsubscribe)
	r.With(optAuthMW).Post("/notifications/unsubscribe/{token}", h.Unsubscribe)
	r.With(authMW).Get("/activity", h.PageActivity)

	r.With(authMW).Get("/new", handler.MovedPermanently("/repos/new", ""))
	r.With(authMW).Get("/settings/organizations", handler.MovedPermanently("/organizations", ""))
	r.With(authMW).Get("/settings/security", handler.MovedPermanently("/settings", "security"))
	r.With(authMW).Get("/settings/notifications", handler.MovedPermanently("/settings", "notifications"))
	r.With(authMW).Get("/settings/appearance", handler.MovedPermanently("/settings", "appearance"))
	r.With(authMW).Get("/settings/tokens", handler.MovedPermanently("/settings", "tokens"))
	r.With(authMW).Get("/settings/replies", handler.MovedPermanently("/settings", "saved-replies"))
	r.With(authMW).Get("/settings/oauth-apps", handler.MovedPermanently("/settings", "oauth-apps"))
	// Like the pages they replace, these shadow repos named "gists" or "stars".
	r.Get("/{owner}/gists", handler.MovedToProfileTab("gists"))
	r.Get("/{owner}/stars", handler.MovedToProfileTab("stars"))

	r.With(optAuthMW).Get("/oauth/authorize", h.PageOAuthAuthorize)
	r.With(authMW).Post("/oauth/authorize", h.ConfirmAuthorize)
	r.Post("/oauth/token", h.TokenEndpoint)

	deviceEntryLimiter := middleware.NewUserLimiter(deviceEntryLimit, deviceEntryWindow)
	r.With(optAuthMW).Get("/login/device", h.PageDeviceEntry)
	r.With(authMW, deviceEntryLimiter.Middleware(h.RateLimited)).Post("/login/device", h.DeviceLookup)
	r.With(authMW).Get("/login/device/confirm", h.PageDeviceConfirm)
	r.With(authMW).Get("/login/device/approve", h.PageDeviceApproveRedirect)
	r.With(authMW).Post("/login/device/approve", h.DeviceApprove)

	r.With(optAuthMW).Get("/gists", h.PageGists)
	r.With(authMW).Get("/gists/new", h.PageGistNew)
	r.With(optAuthMW).Get("/gists/{id}", h.PageGistDetail)
	r.With(authMW).Get("/gists/{id}/edit", h.PageGistEdit)
	r.With(optAuthMW).Get("/gists/{id}/raw/*", h.RawGistFile)
	r.With(optAuthMW).Get("/gists/{id}/archive.zip", h.GistArchive)

	r.Route("/api/v1/gists", func(r chi.Router) {
		r.Use(apiBodyLimit)
		r.With(authMW).Post("/", h.CreateGist)
		r.With(authMW).Get("/file-row", h.AddFileFragment)
		r.With(authMW).Patch("/{id}", h.UpdateGist)
		r.With(authMW).Delete("/{id}", h.DeleteGist)
		r.With(authMW).Post("/{id}/star", h.StarGist)
		r.With(authMW).Delete("/{id}/star", h.UnstarGist)
		r.With(authMW).Post("/{id}/fork", h.ForkGist)
		r.With(authMW).Post("/{id}/comments", h.CreateGistComment)
	})

	r.With(authMW).Get("/repos", h.PageAccountRepos)
	r.With(authMW).Get("/repos/new", h.PageNewRepo)
	r.With(authMW).Get("/repos/import", h.PageImportRepo)
	r.With(authMW, apiBodyLimit).Post("/repos/import", h.ImportRepo)
	r.With(authMW).Get("/repos/import/{id}", h.PageImportStatus)
	r.With(authMW, apiBodyLimit).Post("/repos/import/{id}/cancel", h.CancelImport)
	r.With(authMW, apiBodyLimit).Post("/repos/import/{id}/retry", h.RetryImport)
	r.With(authMW).Get("/repos/transfers", h.PageRepoTransfers)
	r.With(authMW).Get("/pulls", h.PageAccountPulls)
	r.With(authMW).Get("/issues", h.PageAccountIssues)
	r.With(authMW).Get("/attention", h.PageAttention)
	r.With(authMW).Get("/stars", h.PageAccountStars)

	r.With(optAuthMW).Get("/topic/{name}", h.PageTopic)

	r.With(optAuthMW).Get("/{owner}", h.PageUser)
	r.With(authMW).Get("/orgs/{org}/settings", h.PageOrgSettings)
	r.With(authMW).Get("/orgs/{org}/teams/{slug}", h.PageOrgTeam)
	r.With(authMW).Get("/orgs/{org}/member-candidates", h.OrgMemberCandidates)
	// Outside /api/v1/orgs, whose 1 MB body limit is smaller than an avatar.
	r.With(authMW, middleware.MaxBodySize(handler.AvatarBodyBytes)).Post("/orgs/{org}/settings/avatar", h.UploadOrgAvatar)
	r.With(authMW).Post("/orgs/{org}/settings/avatar/delete", h.RemoveOrgAvatar)
	r.With(authMW).Post("/orgs/{org}/settings/secrets", h.SaveOrgCISecret)
	r.With(authMW).Post("/orgs/{org}/settings/secrets/{name}/delete", h.DeleteOrgCISecret)
	r.With(authMW).Post("/orgs/{org}/settings/runners/tokens", h.CreateOrgRunnerToken)
	r.With(authMW).Post("/orgs/{org}/settings/runners/{id}/revoke", h.RevokeOrgRunner)
	r.Get("/avatars/*", h.ServeAvatar)
	r.Head("/avatars/*", h.ServeAvatar)
	r.With(optAuthMW).Get("/attachments/{name}", h.ServeAttachment)
	r.With(optAuthMW).Head("/attachments/{name}", h.ServeAttachment)
	r.With(authMW, middleware.MaxBodySize(handler.AttachmentBodyBytes)).Post("/{owner}/{repo}/attachments", h.UploadAttachment)
	r.With(optAuthMW).Get("/{owner}/{repo}", h.PageRepo)
	r.With(authMW).Get("/{owner}/{repo}/settings", h.PageRepoSettings)
	r.With(authMW).Get("/{owner}/{repo}/fork", h.PageForkRepo)
	r.With(authMW).Post("/{owner}/{repo}/sync-fork", h.SyncFork)
	r.With(authMW).Post("/{owner}/{repo}/settings/ci", h.UpdateRepoCI)
	r.With(authMW).Post("/{owner}/{repo}/settings/ci/sharing", h.UpdateCISourceSharing)
	r.With(authMW).Post("/{owner}/{repo}/settings/secrets", h.SaveCISecret)
	r.With(authMW).Post("/{owner}/{repo}/settings/secrets/{name}/delete", h.DeleteCISecret)
	r.With(authMW).Post("/{owner}/{repo}/settings/caches/delete", h.DeleteCICaches)
	r.With(authMW).Post("/{owner}/{repo}/settings/caches/{id}/delete", h.DeleteCICache)
	r.With(authMW).Post("/{owner}/{repo}/settings/runners/tokens", h.CreateRepoRunnerToken)
	r.With(authMW).Post("/{owner}/{repo}/settings/runners/{id}/revoke", h.RevokeRepoRunner)
	r.With(authMW).Post("/{owner}/{repo}/settings/general", h.UpdateRepoGeneral)
	r.With(authMW).Post("/{owner}/{repo}/settings/rename", h.RenameRepoSettings)
	r.With(authMW).Post("/{owner}/{repo}/settings/features", h.UpdateRepoFeatures)
	r.With(authMW).Post("/{owner}/{repo}/settings/pulls", h.UpdateRepoPulls)
	r.With(authMW).Post("/{owner}/{repo}/settings/visibility", h.UpdateRepoVisibility)
	r.With(authMW).Post("/{owner}/{repo}/settings/contributions", h.UpdateContributionLevels)
	r.With(authMW).Post("/{owner}/{repo}/settings/contributions/approved", h.ApproveContributor)
	r.With(authMW).Post("/{owner}/{repo}/settings/contributions/approved/{id}/delete", h.RemoveApprovedContributor)
	r.With(authMW).Post("/{owner}/{repo}/settings/contributions/bans", h.BanContributor)
	r.With(authMW).Post("/{owner}/{repo}/settings/contributions/bans/{id}/delete", h.UnbanContributor)
	r.With(authMW).Get("/{owner}/{repo}/settings/export", h.ExportRepoSettings)
	r.With(authMW, middleware.MaxBodySize(handler.SettingsImportBodyBytes)).Post("/{owner}/{repo}/settings/import/preview", h.PreviewRepoSettingsImport)
	r.With(authMW, middleware.MaxBodySize(handler.SettingsImportBodyBytes)).Post("/{owner}/{repo}/settings/import", h.ImportRepoSettings)
	r.With(optAuthMW).Get("/{owner}/{repo}/releases", h.PageReleases)
	r.With(authMW).Get("/{owner}/{repo}/releases/new", h.PageReleaseNew)
	r.With(optAuthMW).Get("/{owner}/{repo}/releases/latest", h.PageReleaseLatest)
	r.With(optAuthMW).Get("/{owner}/{repo}/releases/latest/download/{name}", h.DownloadLatestReleaseAsset)
	r.With(optAuthMW).Head("/{owner}/{repo}/releases/latest/download/{name}", h.DownloadLatestReleaseAsset)
	r.With(optAuthMW).Get("/{owner}/{repo}/releases/tag/{tagName}", h.PageReleaseDetail)
	r.With(optAuthMW).Get("/{owner}/{repo}/releases/download/{tag}/{name}", h.DownloadReleaseAsset)
	r.With(optAuthMW).Head("/{owner}/{repo}/releases/download/{tag}/{name}", h.DownloadReleaseAsset)
	r.With(optAuthMW).Get("/{owner}/{repo}/packages", h.PagePackages)
	r.With(optAuthMW).Get("/{owner}/{repo}/packages/container/*", h.PagePackageContainer)
	r.With(optAuthMW).Get("/{owner}/{repo}/packages/generic/{name}", h.PagePackageGeneric)
	r.With(authMW).Post("/{owner}/{repo}/packages/tags/delete", h.DeletePackageTag)
	r.With(authMW).Post("/{owner}/{repo}/packages/builds/delete", h.DeletePackageBuild)
	r.With(authMW).Post("/{owner}/{repo}/packages/versions/delete", h.DeletePackageVersion)
	r.With(authMW).Post("/{owner}/{repo}/packages/delete", h.DeletePackage)
	r.With(authMW).Post("/{owner}/{repo}/packages/relink", h.RelinkPackageForm)
	r.With(authMW).Post("/{owner}/-/packages/delete", h.DeleteOwnerPackage)
	r.With(authMW).Post("/{owner}/-/packages/relink", h.RelinkOwnerPackage)
	r.With(optAuthMW).Get("/{owner}/{repo}/packages/generic/{name}/{version}/{filename}", h.DownloadGenericFile)
	r.With(optAuthMW).Head("/{owner}/{repo}/packages/generic/{name}/{version}/{filename}", h.DownloadGenericFile)
	if cfg.CI.Enabled {
		r.With(optAuthMW).Get("/{owner}/{repo}/actions", h.PageActions)
		r.With(optAuthMW).Get("/{owner}/{repo}/queue", h.PageMergeQueue)
		r.With(optAuthMW).Get("/{owner}/{repo}/actions/environments", h.PageActionsEnvironments)
		r.With(optAuthMW).Get("/{owner}/{repo}/actions/environments/{name}", h.PageActionsEnvironment)
		r.With(optAuthMW).Get("/{owner}/{repo}/actions/runs/{number}", h.PageActionsRun)
		r.With(optAuthMW).Get("/{owner}/{repo}/actions/runs/{number}/jobs/{jobID}/tail", h.PageActionsJobTail)
		r.With(optAuthMW).Get("/{owner}/{repo}/actions/runs/{number}/jobs/{jobID}/log-window", h.PageActionsJobLogWindow)
		r.With(authMW).Post("/{owner}/{repo}/actions/dispatch", h.DispatchWorkflow)
		r.With(authMW).Get("/{owner}/{repo}/actions/dispatch/fields", h.DispatchWorkflowFields)
		r.With(authMW).Post("/{owner}/{repo}/actions/runs/{number}/cancel", h.CancelRun)
		r.With(authMW).Post("/{owner}/{repo}/actions/runs/{number}/rerun", h.RerunRun)
		r.With(authMW).Post("/{owner}/{repo}/actions/runs/{number}/approve", h.ApproveRun)
		r.With(authMW).Post("/{owner}/{repo}/actions/runs/{number}/review", h.ReviewDeployment)
		r.With(authMW).Post("/{owner}/{repo}/settings/environments", h.CreateCIEnvironment)
		r.With(authMW).Get("/{owner}/{repo}/settings/environments/{env}", h.PageCIEnvironment)
		r.With(authMW).Post("/{owner}/{repo}/settings/environments/{env}", h.UpdateCIEnvironment)
		r.With(authMW).Post("/{owner}/{repo}/settings/environments/{env}/delete", h.DeleteCIEnvironment)
		r.With(authMW).Post("/{owner}/{repo}/settings/environments/{env}/secrets", h.SaveCIEnvironmentSecret)
		r.With(authMW).Post("/{owner}/{repo}/settings/environments/{env}/secrets/{name}/delete", h.DeleteCIEnvironmentSecret)
	}
	r.With(optAuthMW).Get("/{owner}/{repo}/actions/runs/{number}/artifacts/{id}", h.DownloadWorkflowArtifact)
	r.With(optAuthMW).Head("/{owner}/{repo}/actions/runs/{number}/artifacts/{id}", h.DownloadWorkflowArtifact)
	r.With(optAuthMW).Get("/{owner}/{repo}/actions/runs/{number}/jobs/{jobID}/log", h.DownloadWorkflowJobLog)
	// A search reads every chunk of a log of up to 20 MiB, so it has a budget of its own.
	r.With(optAuthMW, logSearchLimit).Get("/{owner}/{repo}/actions/runs/{number}/jobs/{jobID}/log-search", h.PageActionsJobLogSearch)
	r.With(optAuthMW).Get("/{owner}/{repo}/stargazers", h.PageStargazers)
	r.With(optAuthMW).Get("/{owner}/{repo}/milestones", h.PageMilestones)
	r.With(authMW).Get("/{owner}/{repo}/milestones/new", h.PageNewMilestone)
	r.With(authMW).Post("/{owner}/{repo}/milestones/new", h.PageNewMilestoneSubmit)
	r.With(optAuthMW).Get("/{owner}/{repo}/milestones/{number}", h.PageMilestoneDetail)
	r.With(authMW).Post("/{owner}/{repo}/milestones/{number}", h.PageMilestoneDetailAction)
	r.With(optAuthMW).Get("/{owner}/{repo}/issues", h.PageIssues)
	r.With(authMW).Get("/{owner}/{repo}/issues/new", h.PageNewIssue)
	r.With(authMW).Post("/{owner}/{repo}/issues/new", h.PageNewIssueSubmit)
	r.With(authMW).Post("/{owner}/{repo}/issues/bulk", h.BulkIssues)
	r.With(authMW).Post("/{owner}/{repo}/pulls/bulk", h.BulkPulls)
	r.With(authMW).Post("/{owner}/{repo}/issues/delete", h.DeleteSeveral(model.ThreadKindIssue))
	r.With(authMW).Post("/{owner}/{repo}/pulls/delete", h.DeleteSeveral(model.ThreadKindPull))
	r.With(authMW).Post("/{owner}/{repo}/issues/{number}/delete", h.DeleteConversation(model.ThreadKindIssue))
	r.With(authMW).Post("/{owner}/{repo}/issues/{number}/deletion-request", h.AskForDeletion(model.ThreadKindIssue))
	r.With(authMW).Post("/{owner}/{repo}/issues/{number}/deletion-request/withdraw", h.WithdrawDeletionRequest(model.ThreadKindIssue))
	r.With(authMW).Post("/{owner}/{repo}/issues/{number}/deletion-request/decline", h.DeclineDeletionRequest(model.ThreadKindIssue))
	r.With(authMW).Post("/{owner}/{repo}/pulls/{number}/delete", h.DeleteConversation(model.ThreadKindPull))
	r.With(authMW).Post("/{owner}/{repo}/pulls/{number}/deletion-request", h.AskForDeletion(model.ThreadKindPull))
	r.With(authMW).Post("/{owner}/{repo}/pulls/{number}/deletion-request/withdraw", h.WithdrawDeletionRequest(model.ThreadKindPull))
	r.With(authMW).Post("/{owner}/{repo}/pulls/{number}/deletion-request/decline", h.DeclineDeletionRequest(model.ThreadKindPull))
	r.With(authMW).Post("/{owner}/{repo}/discussions/{number}/delete", h.DeleteConversation(model.ThreadKindDiscussion))
	r.With(authMW).Post("/{owner}/{repo}/discussions/{number}/deletion-request", h.AskForDeletion(model.ThreadKindDiscussion))
	r.With(authMW).Post("/{owner}/{repo}/discussions/{number}/deletion-request/withdraw", h.WithdrawDeletionRequest(model.ThreadKindDiscussion))
	r.With(authMW).Post("/{owner}/{repo}/discussions/{number}/deletion-request/decline", h.DeclineDeletionRequest(model.ThreadKindDiscussion))
	r.With(optAuthMW).Get("/{owner}/{repo}/issues/{number}", h.PageIssueDetail)
	r.With(optAuthMW).Get("/{owner}/{repo}/pulls", h.PagePulls)
	r.With(authMW).Get("/{owner}/{repo}/pulls/new", h.PageNewPull)
	r.With(authMW).Get("/{owner}/{repo}/pulls/new/compare", h.PageNewPullCompare)
	r.With(authMW).Post("/{owner}/{repo}/pulls/new", h.PageNewPullSubmit)
	r.With(optAuthMW, h.VisiblePull).Get("/{owner}/{repo}/pulls/{number}", h.PagePullDetail)
	r.With(optAuthMW, h.VisiblePull).Get("/{owner}/{repo}/pulls/{number}/conversation", h.PagePullConversation)
	r.With(optAuthMW, h.VisiblePull).Get("/{owner}/{repo}/pulls/{number}/commits", h.PagePullCommits)
	r.With(optAuthMW, h.VisiblePull).Get("/{owner}/{repo}/pulls/{number}/checks", h.PagePullChecks)
	r.With(optAuthMW, h.VisiblePull).Get("/{owner}/{repo}/pulls/{number}/files", h.PagePullFiles)
	r.With(authMW, h.VisiblePull).Get("/{owner}/{repo}/pulls/{number}/resolve-conflicts", h.PagePullResolveConflicts)
	r.With(optAuthMW).Get("/{owner}/{repo}/refs", h.PageRefs)
	r.With(optAuthMW).Get("/{owner}/{repo}/refs/tags", h.PageRefTags)
	r.With(optAuthMW).Get("/{owner}/{repo}/refs/make-private", h.PageMakePrivate)
	r.With(optAuthMW).Get("/{owner}/{repo}/tree/{ref}", h.PageTree)
	r.With(optAuthMW).Get("/{owner}/{repo}/tree/{ref}/*", h.PageTree)
	r.With(optAuthMW).Get("/{owner}/{repo}/blob/{ref}/*", h.PageBlob)
	r.With(optAuthMW).Get("/{owner}/{repo}/blame/{ref}/*", h.PageBlame)
	r.With(optAuthMW, symbolLimits(symbolLookupsPerMinute, h.RateLimited)).Get("/{owner}/{repo}/symbols/{sha}", h.SymbolsFragment)
	r.With(optAuthMW, symbolLimits(symbolSearchesPerMinute, h.RateLimited)).Get("/{owner}/{repo}/symbols/{sha}/search", h.SymbolSearchFragment)
	r.With(optAuthMW, middleware.PersonRateLimit(outlinesPerMinute, time.Minute, h.RateLimited)).Get("/{owner}/{repo}/outline/{sha}", h.OutlineFragment)
	r.With(optAuthMW).Get("/{owner}/{repo}/raw/{ref}/*", h.RawFile)
	r.With(authMW).Get("/{owner}/{repo}/new/{ref}", h.PageNewFile)
	r.With(authMW).Get("/{owner}/{repo}/new/{ref}/*", h.PageNewFile)
	r.With(authMW, middleware.MaxBodySize(handler.MaxNewFileBodyBytes)).Post("/{owner}/{repo}/new/{ref}", h.SubmitNewFile)
	r.With(authMW, middleware.MaxBodySize(handler.MaxNewFileBodyBytes)).Post("/{owner}/{repo}/new/{ref}/*", h.SubmitNewFile)
	r.With(authMW).Get("/{owner}/{repo}/upload/{ref}", h.PageUpload)
	r.With(authMW).Get("/{owner}/{repo}/upload/{ref}/*", h.PageUpload)
	r.With(authMW, middleware.MaxBodySize(handler.MaxUploadBodyBytes)).Post("/{owner}/{repo}/upload/{ref}", h.SubmitUpload)
	r.With(authMW, middleware.MaxBodySize(handler.MaxUploadBodyBytes)).Post("/{owner}/{repo}/upload/{ref}/*", h.SubmitUpload)
	r.With(authMW, middleware.MaxBodySize(handler.MaxUploadCheckBytes)).Post("/{owner}/{repo}/upload-check/{ref}", h.UploadCheck)
	r.With(authMW, middleware.MaxBodySize(handler.MaxUploadCheckBytes)).Post("/{owner}/{repo}/upload-check/{ref}/*", h.UploadCheck)
	r.With(authMW, middleware.MaxBodySize(handler.MaxEditFileBodyBytes)).Post("/{owner}/{repo}/new-preview/{ref}", h.NewFilePreview)
	r.With(authMW, middleware.MaxBodySize(handler.MaxEditFileBodyBytes)).Post("/{owner}/{repo}/new-preview/{ref}/*", h.NewFilePreview)
	r.With(authMW).Get("/{owner}/{repo}/edit/{ref}/*", h.PageEditFile)
	r.With(authMW, middleware.MaxBodySize(handler.MaxEditFileBodyBytes)).Post("/{owner}/{repo}/edit/{ref}/*", h.SubmitEditFile)
	r.With(authMW, middleware.MaxBodySize(handler.MaxEditFileBodyBytes)).Post("/{owner}/{repo}/edit-preview/{ref}/*", h.EditPreview)
	r.With(authMW).Post("/{owner}/{repo}/delete/{ref}/*", h.DeleteFile)
	r.With(optAuthMW).Get("/{owner}/{repo}/archive/{ref}", h.DownloadArchive)
	r.With(optAuthMW).Get("/{owner}/{repo}/archive/{ref}/*", h.DownloadArchive)
	r.With(optAuthMW).Get("/{owner}/{repo}/compare", h.PageCompare)
	r.With(optAuthMW).Get("/{owner}/{repo}/compare/*", h.PageCompare)
	r.With(optAuthMW).Get("/{owner}/{repo}/commits", h.PageCommitsRedirect)
	r.With(optAuthMW).Get("/{owner}/{repo}/commits/{ref}", h.PageCommits)
	r.With(optAuthMW).Get("/{owner}/{repo}/commits/{ref}/*", h.PageCommits)
	r.With(optAuthMW).Get("/{owner}/{repo}/commit/{sha}", h.PageCommit)
	r.With(optAuthMW).Get("/{owner}/{repo}/commit/{sha}.patch", h.RawCommitPatch)
	r.With(optAuthMW).Get("/{owner}/{repo}/commit/{sha}.diff", h.RawCommitPatch)
	r.With(optAuthMW).Get("/{owner}/{repo}/pulse", h.PagePulse)
	r.With(optAuthMW).Get("/{owner}/{repo}/graphs/contributors", h.PageContributors)
	r.With(optAuthMW).Get("/{owner}/{repo}/network/dependencies", h.PageDependencies)
	r.With(optAuthMW).Get("/{owner}/{repo}/wiki", h.PageWikiHome)
	r.With(authMW).Get("/{owner}/{repo}/wiki/new", h.PageWikiNew)
	r.With(optAuthMW).Get("/{owner}/{repo}/wiki/{slug}", h.PageWikiPage)
	r.With(authMW).Get("/{owner}/{repo}/wiki/{slug}/edit", h.PageWikiEdit)
	r.With(optAuthMW).Get("/{owner}/{repo}/wiki/{slug}/history", h.PageWikiHistory)
	r.With(optAuthMW).Get("/{owner}/{repo}/wiki/{slug}/history/{sha}", h.PageWikiRevision)
	r.With(optAuthMW).Get("/{owner}/{repo}/projects", h.PageProjects)
	r.With(optAuthMW).Get("/{owner}/{repo}/projects/{id}", h.PageProjectDetail)
	r.With(optAuthMW).Get("/{owner}/{repo}/discussions", h.PageDiscussions)
	r.With(authMW).Get("/{owner}/{repo}/discussions/new", h.PageNewDiscussion)
	r.With(authMW).Post("/{owner}/{repo}/discussions/new", h.PageNewDiscussionSubmit)
	r.With(optAuthMW).Get("/{owner}/{repo}/discussions/{number}", h.PageDiscussionDetail)
	r.With(optAuthMW).Get("/{owner}/{repo}/checks", h.PageChecks)
	// optAuthMW, not authMW: a signed-out visitor must get the missing-repo 404, not a login redirect.
	r.With(optAuthMW).Get("/{owner}/{repo}/security/rules", h.PageSecretRules)
	r.With(authMW).Post("/{owner}/{repo}/settings/secret-scanning/modes", h.SaveRepoSecretModes)
	r.With(authMW).Post("/{owner}/{repo}/settings/secret-scanning/paths", h.SaveRepoSecretPaths)
	r.With(authMW).Post("/{owner}/{repo}/settings/secret-scanning/rules", h.SaveRepoSecretRule)
	r.With(authMW).Post("/{owner}/{repo}/settings/secret-scanning/rules/try", h.TryRepoSecretRule)
	r.With(authMW).Post("/{owner}/{repo}/settings/secret-scanning/rules/delete", h.DeleteRepoSecretRule)
	r.With(authMW).Post("/{owner}/{repo}/security/scan", h.ScanSecretsAgain)
	r.With(optAuthMW).Get("/{owner}/{repo}/security/secrets", h.PageSecurityAlerts)
	r.With(optAuthMW).Get("/{owner}/{repo}/security/secrets/{number}", h.PageSecurityAlert)
	r.With(optAuthMW).Post("/{owner}/{repo}/security/secrets/{number}/close", h.CloseSecretAlert)
	r.With(optAuthMW).Post("/{owner}/{repo}/security/secrets/{number}/reopen", h.ReopenSecretAlert)
	r.With(optAuthMW).Post("/{owner}/{repo}/security/secrets/{number}/allow", h.AllowSecretAlert)

	r.Get("/auth/google", h.GoogleOAuthBegin)
	// Link mode needs the session; login mode ignores it.
	r.With(optAuthMW).Get("/auth/google/callback", h.GoogleOAuthCallback)

	r.With(middleware.RateLimit(loginAttemptLimit, loginAttemptWindow)).Post("/auth/ldap", h.LDAPLogin)
	r.Get("/auth/saml", h.InitiateSAML)
	r.Post("/auth/saml/callback", h.SAMLCallback)
	r.Get("/auth/saml/metadata", h.SAMLMetadata)
	r.Get("/auth/saml/return", h.SAMLReturn)

	r.Route("/api/v1/auth", func(r chi.Router) {
		r.Use(apiBodyLimit)
		r.With(middleware.RateLimit(loginAttemptLimit, loginAttemptWindow)).Post("/login", h.Login)
		r.With(optAuthMW).Post("/logout", h.Logout)
		r.With(middleware.NoStore, middleware.RateLimit(deviceCodeLimit, deviceCodeWindow)).Post("/device/code", h.DeviceCode)
		r.With(middleware.NoStore).Post("/device/token", h.DeviceToken)
	})

	r.With(authMW).Get("/api/v1/user", h.GetCurrentUser)
	r.With(authMW, apiBodyLimit).Post("/api/v1/user/rename", h.RenameUser)
	r.With(authMW, apiBodyLimit).Post("/api/v1/user/held-names/{name}/stop-redirect", h.StopUsernameRedirect)
	r.With(authMW, apiBodyLimit).Post("/api/v1/user/held-names/{name}/release", h.ReleaseUsername)

	r.Route("/api/v1/users", func(r chi.Router) {
		r.Use(optAuthMW)
		r.Get("/{username}", h.GetUser)
		r.Get("/{username}/repos", h.ListUserRepos)
		r.With(authMW).Post("/{id}/pinned-repos/{repoID}", h.PinRepo)
		r.With(authMW).Delete("/{id}/pinned-repos/{repoID}", h.UnpinRepo)
		r.With(authMW).Post("/{username}/follow", h.FollowUser)
		r.With(authMW).Delete("/{username}/follow", h.UnfollowUser)
	})

	r.Route("/api/v1/orgs", func(r chi.Router) {
		r.Use(optAuthMW, apiBodyLimit)
		r.With(authMW).Post("/", h.CreateOrg)
		r.Get("/{org}", h.GetOrg)
		r.With(authMW).Get("/{org}/members", h.ListOrgMembers)
		r.With(authMW).Post("/{org}/members", h.AddOrgMember)
		r.With(authMW).Delete("/{org}/members/{username}", h.RemoveOrgMember)
		r.With(authMW).Post("/{org}/members/{username}/role", h.UpdateOrgMemberRole)
		r.With(authMW).Post("/{org}/repos", h.CreateOrgRepo)
		r.With(authMW).Post("/{org}/transfer", h.TransferOrg)
		r.With(authMW).Post("/{org}/profile", h.UpdateOrgProfile)
		r.With(authMW).Post("/{org}/repo-defaults", h.UpdateOrgRepoDefaults)
		r.With(authMW).Post("/{org}/rename", h.RenameOrg)
		r.With(authMW).Post("/{org}/delete", h.DeleteOrg)
		r.Route("/{org}/teams", func(r chi.Router) {
			r.Use(authMW)
			r.Get("/", h.ListTeams)
			r.Post("/", h.CreateTeam)
			r.Post("/{slug}", h.UpdateTeam)
			r.Delete("/{slug}", h.DeleteTeam)
			r.Get("/{slug}/members", h.ListTeamMembers)
			r.Post("/{slug}/members", h.AddTeamMember)
			r.Delete("/{slug}/members/{username}", h.RemoveTeamMember)
			r.Get("/{slug}/repos", h.ListTeamRepos)
			r.Post("/{slug}/repos", h.GrantTeamRepo)
			r.Delete("/{slug}/repos/{repo}", h.RevokeTeamRepo)
		})
		r.Route("/{org}/hooks", func(r chi.Router) {
			r.Use(authMW)
			r.Get("/", h.ListOrgWebhooks)
			r.Post("/", h.CreateOrgWebhook)
			r.Delete("/{id}", h.DeleteOrgWebhook)
			r.Get("/{id}/deliveries", h.ListOrgWebhookDeliveries)
			r.Patch("/{id}", h.UpdateOrgWebhook)
			r.Post("/{id}/redeliver", h.RedeliverOrgWebhook)
		})
	})

	// Not under /api/v1/repos: GET /api/v1/repos/import/{id} would shadow /api/v1/repos/{owner}/{repo} for a user named "import".
	r.With(authMW, apiBodyLimit).Post("/api/v1/imports", h.StartImport)
	r.With(authMW).Get("/api/v1/imports/{id}", h.GetImportJob)
	r.With(authMW, apiBodyLimit).Post("/api/v1/imports/{id}/cancel", h.CancelImportJob)
	r.With(authMW, apiBodyLimit).Post("/api/v1/imports/{id}/retry", h.RetryImportJob)

	// Outside /api/v1/repos, whose group applies the 1 MB JSON cap.
	r.With(authMW, middleware.MaxBodySize(cfg.Release.MaxAssetBytes+handler.ReleaseAssetBodyOverhead)).
		Post("/api/v1/repos/{owner}/{repo}/releases/{id}/assets", h.UploadReleaseAsset)

	// Outside /api/v1/repos for the same reason; a Basic PAT is read by the handler, not by auth.
	r.With(optAuthMW, middleware.MaxBodySize(cfg.Packages.MaxFileBytes+handler.GenericUploadBodyOverhead)).
		Put("/api/v1/repos/{owner}/{repo}/packages/generic/{name}/{version}/{filename}", h.UploadGenericFile)

	r.Route("/api/v1/repos", func(r chi.Router) {
		r.Use(optAuthMW, apiBodyLimit)
		r.Get("/{owner}/{repo}/packages", h.ListPackages)
		r.Get("/{owner}/{repo}/packages/generic/{name}", h.GetGenericPackage)
		r.Get("/{owner}/{repo}/packages/container/*", h.GetContainerPackage)
		r.Delete("/{owner}/{repo}/packages/container/*", h.DeleteContainerPackage)
		r.Delete("/{owner}/{repo}/packages/generic/{name}", h.DeleteGenericPackage)
		r.Post("/{owner}/{repo}/packages/relink", h.RelinkPackage)
		r.Delete("/{owner}/{repo}/packages/generic/{name}/{version}", h.DeleteGenericVersion)
		r.Delete("/{owner}/{repo}/packages/generic/{name}/{version}/{filename}", h.DeleteGenericFile)
		r.Get("/", h.ListRepos)
		r.With(authMW).Post("/", h.CreateRepo)
		r.Get("/{owner}/{repo}", h.GetRepo)
		r.With(authMW).Patch("/{owner}/{repo}", h.UpdateRepo)
		if cfg.CI.Enabled {
			r.Get("/{owner}/{repo}/actions/runs", h.ListWorkflowRuns)
			r.Get("/{owner}/{repo}/actions/runs/{number}", h.GetWorkflowRun)
			r.With(authMW).Post("/{owner}/{repo}/actions/runs/{number}/cancel", h.CancelWorkflowRun)
			r.With(authMW).Post("/{owner}/{repo}/actions/runs/{number}/rerun", h.RerunWorkflowRun)
			r.With(authMW).Post("/{owner}/{repo}/actions/dispatch", h.DispatchWorkflowRun)
			r.Get("/{owner}/{repo}/actions/runs/{number}/jobs/{jobID}/logs", h.GetWorkflowJobLog)
			r.With(logSearchLimit).Get("/{owner}/{repo}/actions/runs/{number}/jobs/{jobID}/logs/search", h.GetWorkflowJobLogSearch)
			r.Get("/{owner}/{repo}/actions/runs/{number}/artifacts", h.ListWorkflowArtifacts)
		}

		r.Route("/{owner}/{repo}/issues", func(r chi.Router) {
			r.Get("/", h.ListIssues)
			r.With(authMW).Post("/", h.CreateIssue)
			r.Get("/{number}", h.GetIssue)
			r.With(authMW).Patch("/{number}", h.UpdateIssue)
			r.With(authMW).Post("/{number}/state", h.SubmitIssueState)
			r.With(authMW).Patch("/{number}/pin", h.PinIssue)
			r.With(authMW).Patch("/{number}/lock", h.LockIssue)
			r.With(authMW).Post("/{number}/priority", h.SetIssuePriority)
			r.Get("/{number}/title", h.IssueTitleSection)
			r.With(authMW).Patch("/{number}/title", h.EditIssueTitle)
			r.Get("/{number}/body", h.IssueBodySection)
			r.With(authMW).Patch("/{number}/body", h.EditIssueBody)
			r.With(authMW).Patch("/{number}/edit", h.EditIssueTitleAndBody)
			r.With(authMW).Post("/{number}/linked-pulls/{pullNumber}", h.LinkIssuePull)
			r.With(authMW).Delete("/{number}/linked-pulls/{pullNumber}", h.UnlinkIssuePull)
			r.Get("/{number}/comments", h.ListIssueComments)
			r.With(authMW).Post("/{number}/comments", h.CreateIssueComment)
			r.With(authMW).Patch("/{number}/comments/{commentID}", h.UpdateComment)
			r.With(authMW).Delete("/{number}/comments/{commentID}", h.DeleteComment)
		})

		r.Route("/{owner}/{repo}/labels", func(r chi.Router) {
			r.Get("/", h.ListLabels)
			r.With(authMW).Post("/", h.CreateLabel)
			r.With(authMW).Delete("/{id}", h.DeleteLabel)
		})

		r.With(authMW).Post("/{owner}/{repo}/issues/{number}/labels/{labelID}", h.AddIssueLabel)
		r.With(authMW).Delete("/{owner}/{repo}/issues/{number}/labels/{labelID}", h.RemoveIssueLabel)

		r.With(authMW, h.VisiblePull).Post("/{owner}/{repo}/pulls/{number}/labels/{labelID}", h.AddPullLabel)
		r.With(authMW, h.VisiblePull).Delete("/{owner}/{repo}/pulls/{number}/labels/{labelID}", h.RemovePullLabel)

		r.With(authMW).Put("/{owner}/{repo}/issues/{number}/subscription", h.SetIssueSubscription)
		r.With(authMW, h.VisiblePull).Put("/{owner}/{repo}/pulls/{number}/subscription", h.SetPullSubscription)
		r.With(authMW).Put("/{owner}/{repo}/discussions/{number}/subscription", h.SetDiscussionSubscription)

		r.With(authMW, h.VisiblePull).Post("/{owner}/{repo}/pulls/{number}/linked-issues/{issueNumber}", h.LinkPullIssue)
		r.With(authMW, h.VisiblePull).Delete("/{owner}/{repo}/pulls/{number}/linked-issues/{issueNumber}", h.UnlinkPullIssue)

		r.With(authMW).Post("/{owner}/{repo}/issues/{number}/assignees", h.AddIssueAssignee)
		r.With(authMW).Delete("/{owner}/{repo}/issues/{number}/assignees", h.RemoveIssueAssignee)
		r.With(authMW, h.VisiblePull).Post("/{owner}/{repo}/pulls/{number}/assignees", h.AddPullAssignee)
		r.With(authMW, h.VisiblePull).Delete("/{owner}/{repo}/pulls/{number}/assignees", h.RemovePullAssignee)

		r.With(authMW).Post("/{owner}/{repo}/star", h.StarRepo)
		r.With(authMW).Delete("/{owner}/{repo}/star", h.UnstarRepo)
		r.With(optAuthMW).Get("/{owner}/{repo}/stargazers", h.ListStargazers)

		r.With(authMW).Put("/{owner}/{repo}/watch", h.WatchRepo)
		r.With(authMW).Delete("/{owner}/{repo}/watch", h.UnwatchRepo)
		r.With(optAuthMW).Get("/{owner}/{repo}/watch", h.GetWatchButton)

		r.With(authMW).Get("/{owner}/{repo}/mirror", h.GetMirror)
		r.With(authMW).Patch("/{owner}/{repo}/mirror", h.UpdateMirror)
		r.With(authMW).Delete("/{owner}/{repo}/mirror", h.StopMirror)
		r.With(authMW).Post("/{owner}/{repo}/mirror/sync", h.SyncMirror)
		r.With(authMW).Get("/{owner}/{repo}/push-mirrors", h.ListPushMirrors)
		r.With(authMW).Post("/{owner}/{repo}/push-mirrors", h.CreatePushMirror)
		r.With(authMW).Patch("/{owner}/{repo}/push-mirrors/{id}", h.UpdatePushMirror)
		r.With(authMW).Delete("/{owner}/{repo}/push-mirrors/{id}", h.DeletePushMirror)
		r.With(authMW).Post("/{owner}/{repo}/push-mirrors/{id}/sync", h.SyncPushMirror)
		r.Get("/{owner}/{repo}/branches", h.ListBranches)
		r.Get("/{owner}/{repo}/branches/*", h.GetBranch)
		r.Get("/{owner}/{repo}/tags", h.ListTags)
		r.Get("/{owner}/{repo}/commits", h.ListCommits)
		r.Get("/{owner}/{repo}/commits/{sha}", h.GetCommit)
		r.With(authMW).Post("/{owner}/{repo}/commits/{sha}/revert", h.RevertCommit)
		r.With(authMW).Post("/{owner}/{repo}/commits/{sha}/cherry-pick", h.CherryPickCommit)
		r.Get("/{owner}/{repo}/contents", h.GetContents)
		r.Get("/{owner}/{repo}/contents/*", h.GetContents)
		r.Get("/{owner}/{repo}/compare/*", h.Compare)
		r.With(authMW).Post("/{owner}/{repo}/branches", h.CreateBranch)
		r.With(authMW).Delete("/{owner}/{repo}/branches", h.DeleteBranch)
		r.With(authMW, middleware.RefuseOAuthApps).Post("/{owner}/{repo}/branches/make-private", h.MakeBranchPrivate)
		r.Route("/{owner}/{repo}/invite-lists", func(r chi.Router) {
			r.Use(authMW, middleware.RefuseOAuthApps)
			r.Get("/", h.ListInviteLists)
			r.Get("/{id}", h.GetInviteList)
			r.Put("/{id}/members/{username}", h.InviteToList)
			r.Delete("/{id}/members/{username}", h.RemoveFromList)
			r.Post("/{id}/make-visible", h.MakeListVisible)
		})
		r.With(authMW).Post("/{owner}/{repo}/tags", h.CreateTag)
		r.With(authMW).Delete("/{owner}/{repo}/tags", h.DeleteTag)

		r.Route("/{owner}/{repo}/pulls", func(r chi.Router) {
			r.Get("/", h.ListPulls)
			r.With(authMW).Post("/", h.CreatePull)
			r.Group(func(r chi.Router) {
				r.Use(h.VisiblePull)
				r.With(authMW, middleware.RefuseOAuthApps).Post("/{number}/reveal", h.RevealPull)
				r.Get("/{number}", h.GetPull)
				r.With(authMW).Patch("/{number}", h.UpdatePull)
				r.Get("/{number}/stack", h.GetPullStack)
				r.Get("/{number}/reviews", h.ListReviews)
				r.With(authMW).Post("/{number}/reviews", h.SubmitReview)
				r.With(authMW).Delete("/{number}/reviews/pending", h.DiscardPendingReview)
				r.With(authMW).Post("/{number}/reviews/{reviewID}/dismiss", h.DismissReview)
				r.With(authMW).Post("/{number}/update-branch", h.UpdatePullBranch)
				r.With(authMW).Post("/{number}/queue", h.AddToMergeQueue)
				r.With(authMW).Delete("/{number}/queue", h.RemoveFromMergeQueue)
				r.With(authMW).Post("/{number}/restack", h.RestackPull)
				r.With(authMW).Post("/{number}/restack/resolve", h.ResolveRestack)
				r.With(authMW).Post("/{number}/resolve-conflicts", h.ResolvePullConflicts)
				r.With(authMW).Delete("/{number}/head-branch", h.DeletePullHeadBranch)
				r.With(authMW).Post("/{number}/head-branch", h.RestorePullHeadBranch)
				r.With(authMW).Post("/{number}/revert", h.RevertPull)
				r.With(authMW).Post("/{number}/reviewers", h.AddPullReviewer)
				r.With(authMW).Delete("/{number}/reviewers", h.RemovePullReviewer)
				r.With(authMW).Post("/{number}/comments", h.CreatePullComment)
				r.With(authMW).Patch("/{number}/comments/{commentID}", h.UpdateComment)
				r.With(authMW).Delete("/{number}/comments/{commentID}", h.DeleteComment)
				r.With(authMW).Post("/{number}/comments/{commentID}/resolve", h.ResolveConversation)
				r.With(authMW).Post("/{number}/comments/{commentID}/unresolve", h.UnresolveConversation)
				r.Get("/{number}/line_comments", h.ListLineComments)
				r.With(authMW).Post("/{number}/line_comments", h.CreateLineComment)
				r.With(authMW).Get("/{number}/line_comments/form", h.GetLineCommentForm)
				r.With(authMW).Patch("/{number}/line_comments/{id}", h.UpdateLineComment)
				r.With(authMW).Delete("/{number}/line_comments/{id}", h.DeleteLineComment)
				r.With(authMW).Post("/{number}/line_comments/{id}/apply", h.ApplySuggestion)
				r.With(authMW).Post("/{number}/suggestions/apply", h.ApplySuggestionBatch)
				r.With(authMW).Post("/{number}/review_threads/{id}/resolve", h.ResolveReviewThread)
				r.With(authMW).Post("/{number}/review_threads/{id}/unresolve", h.UnresolveReviewThread)
				r.With(authMW).Post("/{number}/visit", h.VisitPull)
				r.With(authMW).Post("/{number}/comments/{commentID}/seen", h.SeeConversation)
				r.With(authMW).Post("/{number}/review_threads/{id}/seen", h.SeeReviewThread)
				r.With(authMW).Put("/{number}/viewed_files", h.MarkFileViewed)
				r.With(authMW).Delete("/{number}/viewed_files", h.UnmarkFileViewed)
			})
		})

		r.Get("/{owner}/{repo}/queue", h.GetMergeQueue)
		r.With(authMW).Post("/{owner}/{repo}/stacks", h.SubmitStack)

		r.Route("/{owner}/{repo}/hooks", func(r chi.Router) {
			r.Use(optAuthMW)
			r.Get("/", h.ListWebhooks)
			r.With(authMW).Post("/", h.CreateWebhook)
			r.With(authMW).Delete("/{id}", h.DeleteWebhook)
			r.With(authMW).Get("/{id}/deliveries", h.ListWebhookDeliveries)
			r.With(authMW).Patch("/{id}", h.UpdateWebhook)
			r.With(authMW).Post("/{id}/redeliver", h.RedeliverWebhook)
		})

		r.Route("/{owner}/{repo}/collaborators", func(r chi.Router) {
			r.Use(optAuthMW)
			r.Get("/", h.ListCollaborators)
			r.With(authMW).Post("/", h.AddCollaborator)
			r.With(authMW).Delete("/", h.RemoveCollaborator)
		})

		r.Route("/{owner}/{repo}/releases", func(r chi.Router) {
			r.Get("/", h.ListReleases)
			r.With(authMW).Post("/", h.CreateRelease)
			r.Get("/latest", h.GetLatestRelease)
			r.Get("/{id}", h.GetRelease)
			r.With(authMW).Patch("/{id}", h.UpdateRelease)
			r.With(authMW).Delete("/{id}", h.DeleteRelease)
			r.Get("/{id}/title", h.ReleaseTitleSection)
			r.With(authMW).Patch("/{id}/title", h.EditReleaseTitle)
			r.Get("/{id}/body", h.ReleaseBodySection)
			r.With(authMW).Patch("/{id}/body", h.EditReleaseBody)
			r.With(authMW).Patch("/{id}/prerelease", h.EditReleasePrerelease)
			r.With(authMW).Patch("/{id}/publish", h.PublishRelease)
			r.With(authMW).Delete("/{id}/assets/{assetID}", h.DeleteReleaseAsset)
		})

		r.With(authMW).Post("/{owner}/{repo}/statuses/{sha}", h.CreateStatus)
		r.Get("/{owner}/{repo}/statuses/{sha}", h.ListStatuses)
		r.Get("/{owner}/{repo}/commits/{sha}/status", h.GetCombinedStatus)

		r.Route("/{owner}/{repo}/milestones", func(r chi.Router) {
			r.Get("/", h.ListMilestones)
			r.With(authMW).Post("/", h.CreateMilestone)
			r.Get("/{number}", h.GetMilestone)
			r.With(authMW).Patch("/{number}", h.UpdateMilestone)
			r.With(authMW).Delete("/{number}", h.DeleteMilestone)
			r.Get("/{number}/title", h.MilestoneTitleSection)
			r.With(authMW).Patch("/{number}/title", h.EditMilestoneTitle)
			r.Get("/{number}/body", h.MilestoneBodySection)
			r.With(authMW).Patch("/{number}/body", h.EditMilestoneBody)
			r.Get("/{number}/due", h.MilestoneDueSection)
			r.With(authMW).Patch("/{number}/due", h.EditMilestoneDue)
		})

		r.With(authMW).Post("/{owner}/{repo}/issues/{number}/milestone", h.SetIssueMilestone)
		r.With(authMW, h.VisiblePull).Post("/{owner}/{repo}/pulls/{number}/milestone", h.SetPullMilestone)

		r.With(authMW).Post("/{owner}/{repo}/fork", h.ForkRepo)

		r.With(authMW).Post("/{owner}/{repo}/transfer", h.TransferRepo)
		r.With(authMW).Delete("/{owner}/{repo}/transfer", h.CancelRepoTransfer)

		r.With(authMW).Post("/{owner}/{repo}/restore", h.RestoreRepo)

		r.With(authMW).Post("/{owner}/{repo}/archive", h.ArchiveRepo)
		r.With(authMW).Post("/{owner}/{repo}/unarchive", h.UnarchiveRepo)

		r.With(authMW).Post("/{owner}/{repo}/delete", h.DeleteRepo)

		r.With(authMW).Patch("/{owner}/{repo}/template", h.SetRepoTemplate)

		r.With(authMW).Post("/from-template", h.CreateFromTemplate)

		r.Route("/{owner}/{repo}/keys", func(r chi.Router) {
			r.Use(optAuthMW)
			r.Get("/", h.ListDeployKeys)
			r.With(authMW).Post("/", h.AddDeployKey)
			r.With(authMW).Delete("/{id}", h.DeleteDeployKey)
		})

		r.With(optAuthMW).Get("/{owner}/{repo}/comments/{id}/reactions", h.ListReactions)
		r.With(authMW).Post("/{owner}/{repo}/comments/{id}/reactions", h.ToggleReaction)

		r.Route("/{owner}/{repo}/branches/protections", func(r chi.Router) {
			r.Use(optAuthMW)
			r.Get("/", h.ListBranchProtections)
			r.With(authMW).Post("/", h.CreateBranchProtection)
			r.With(authMW).Patch("/{id}", h.UpdateBranchProtection)
			r.With(authMW).Delete("/{id}", h.DeleteBranchProtection)
		})

		r.Route("/{owner}/{repo}/tag-protections", func(r chi.Router) {
			r.Use(authMW)
			r.Get("/", h.ListTagProtections)
			r.Post("/", h.CreateTagProtection)
			r.Patch("/{id}", h.UpdateTagProtection)
			r.Delete("/{id}", h.DeleteTagProtection)
		})
		r.With(authMW).Get("/{owner}/{repo}/push-rules", h.GetPushRules)
		r.With(authMW).Put("/{owner}/{repo}/push-rules", h.UpdatePushRules)

		r.Route("/{owner}/{repo}/projects", func(r chi.Router) {
			r.With(authMW).Post("/", h.CreateProject)
			r.With(authMW).Patch("/{id}", h.UpdateProject)
			r.With(authMW).Delete("/{id}", h.DeleteProject)
			r.With(authMW).Post("/{id}/columns", h.CreateColumn)
			r.With(authMW).Delete("/{id}/columns/{colID}", h.DeleteColumn)
			r.With(authMW).Post("/{id}/cards", h.CreateCard)
			r.With(authMW).Patch("/{id}/cards/{cardID}", h.MoveCard)
			r.With(authMW).Patch("/{id}/cards/{cardID}/details", h.UpdateCardDetails)
			r.With(authMW).Patch("/{id}/cards/{cardID}/fields", h.UpdateCardFields)
			r.With(authMW).Post("/{id}/cards/{cardID}/convert", h.ConvertCard)
			r.With(authMW).Delete("/{id}/cards/{cardID}", h.DeleteCard)
			r.With(authMW).Get("/{id}/card-targets", h.SearchCardTargets)
		})

		r.With(authMW).Post("/{owner}/{repo}/wiki/order", h.WikiSetPageOrder)
		r.With(authMW).Post("/{owner}/{repo}/wiki/{slug}", h.CreateOrUpdateWikiPage)
		r.With(authMW).Delete("/{owner}/{repo}/wiki/{slug}", h.DeleteWikiPage)

		r.With(authMW).Put("/{owner}/{repo}/topics", h.SetTopics)
		r.With(optAuthMW).Get("/{owner}/{repo}/topics", h.GetTopicsFragment)

		r.Route("/{owner}/{repo}/discussions", func(r chi.Router) {
			r.With(authMW).Post("/", h.CreateDiscussion)
			r.With(authMW).Post("/{number}/replies", h.CreateReply)
			r.With(authMW).Patch("/{number}", h.MarkAnswer)
			r.With(authMW).Delete("/{number}/replies/{id}", h.DeleteDiscussionReply)
			r.With(authMW).Post("/{number}/labels/{labelID}", h.AddDiscussionLabel)
			r.With(authMW).Delete("/{number}/labels/{labelID}", h.RemoveDiscussionLabel)
			r.With(authMW).Post("/{number}/reactions", h.ToggleDiscussionReaction)
			r.With(authMW).Post("/{number}/replies/{id}/reactions", h.ToggleDiscussionReplyReaction)
		})
	})

	// Outside the group below, whose superadminMW refuses every token: the handler has its own check.
	r.With(authMW).Get("/api/v1/admin/audit-log", h.ListAuditLogAPI)
	r.Route("/api/v1/admin", func(r chi.Router) {
		r.Use(authMW, superadminMW, apiBodyLimit)
		r.Post("/settings", h.UpdateSiteSetting)
		r.Post("/terms", h.UpdateTerms)
		r.Post("/recovery-contact", h.UpdateRecoveryContact)
		r.Post("/signing-key/rotate", h.RotateInstanceSigningKey)
		r.Post("/invitations", h.CreateInvitation)
		r.Delete("/invitations/{id}", h.DeleteInvitation)
		r.Post("/users", h.AdminCreateUser)
		r.Post("/users/verify-email", h.AdminVerifyEmail)
		r.Post("/users/{username}/suspend", h.AdminSuspendUser)
		r.Post("/users/{username}/unsuspend", h.AdminUnsuspendUser)
		r.Post("/users/{username}/promote", h.AdminPromoteUser)
		r.Post("/users/{username}/demote", h.AdminDemoteUser)
		r.Post("/users/{username}/reset-2fa", h.AdminResetUserTOTP)
		r.Post("/users/{username}/remove-passkeys", h.AdminRemoveUserPasskeys)
		r.Post("/users/{username}/revoke-credentials", h.AdminRevokeUserCredentials)
		r.Post("/users/{username}/password-reset-link", h.AdminIssuePasswordResetLink)
		r.Post("/users/{username}/delete", h.AdminDeleteUser)
		r.Post("/users/{username}/rename", h.AdminRenameUser)
		r.Post("/users/{username}/unlink", h.AdminUnlinkUser)
		r.Post("/held-names/{name}/release", h.AdminReleaseUsername)
		r.Post("/orgs/{org}/owners", h.AdminAddOrgOwner)
		r.Post("/sso/{provider}/enabled", h.SetSSOEnabled)
		r.Post("/sso/groups/settings", h.SaveGroupSyncSettings)
		r.Post("/sso/groups/mappings", h.AddGroupMapping)
		r.Post("/sso/groups/mappings/{id}/delete", h.DeleteGroupMapping)
		r.Post("/scim/enabled", h.SetSCIMEnabled)
		r.Post("/scim/settings", h.SaveSCIMSettings)
		r.Post("/scim/tokens", h.CreateSCIMToken)
		r.Post("/scim/tokens/{id}/delete", h.DeleteSCIMToken)
		r.Post("/scim/conflicts/link", h.LinkSCIMConflicts)
		r.Post("/scim/conflicts/{id}/approve", h.ApproveSCIMConflict)
		r.Post("/scim/conflicts/{id}/rename", h.RenameSCIMConflict)
		r.Post("/ip-allowlist", h.AddIPAllowlistRule)
		r.Post("/ip-allowlist/{id}/enable", h.EnableIPAllowlistRule)
		r.Post("/ip-allowlist/{id}/disable", h.DisableIPAllowlistRule)
		r.Post("/ip-allowlist/{id}/delete", h.DeleteIPAllowlistRule)
	})

	r.Route("/api/v1/notifications", func(r chi.Router) {
		r.Use(authMW, apiBodyLimit)
		r.Post("/read-all", h.MarkAllNotificationsRead)
		r.Post("/done", h.MarkNotificationsDone)
		r.Post("/unread", h.MarkNotificationsUnread)
		r.Post("/unsubscribe", h.UnsubscribeNotifications)
		r.Post("/save", h.SaveNotifications)
		r.Post("/unsave", h.UnsaveNotifications)
		r.Patch("/{id}", h.MarkNotificationRead)
		r.Get("/unread-count", h.GetUnreadCount)
	})

	r.Route("/fragments", func(r chi.Router) {
		r.Use(optAuthMW)
		r.Get("/{owner}/{repo}/issues/{number}/comments", h.IssueCommentsFragment)
		r.Get("/{owner}/{repo}/issues/delete", h.BulkDeletionDialog(model.ThreadKindIssue))
		r.Get("/{owner}/{repo}/pulls/delete", h.BulkDeletionDialog(model.ThreadKindPull))
		r.Get("/{owner}/{repo}/issues/{number}/delete", h.DeletionDialog(model.ThreadKindIssue))
		r.Get("/{owner}/{repo}/issues/{number}/deletion-request", h.AskForDeletionDialog(model.ThreadKindIssue))
		r.Get("/{owner}/{repo}/issues/{number}/deletion-request/decline", h.DeclineDeletionDialog(model.ThreadKindIssue))
		r.Get("/{owner}/{repo}/pulls/{number}/delete", h.DeletionDialog(model.ThreadKindPull))
		r.Get("/{owner}/{repo}/pulls/{number}/deletion-request", h.AskForDeletionDialog(model.ThreadKindPull))
		r.Get("/{owner}/{repo}/pulls/{number}/deletion-request/decline", h.DeclineDeletionDialog(model.ThreadKindPull))
		r.Get("/{owner}/{repo}/discussions/{number}/delete", h.DeletionDialog(model.ThreadKindDiscussion))
		r.Get("/{owner}/{repo}/discussions/{number}/deletion-request", h.AskForDeletionDialog(model.ThreadKindDiscussion))
		r.Get("/{owner}/{repo}/discussions/{number}/deletion-request/decline", h.DeclineDeletionDialog(model.ThreadKindDiscussion))
		r.Get("/{owner}/{repo}/tree/{ref}/*", h.FileTreeChildrenFragment)
		r.With(h.VisiblePull).Get("/{owner}/{repo}/pulls/{number}/expand", h.PullDiffExpandFragment)
		r.With(h.VisiblePull).Get("/{owner}/{repo}/pulls/{number}/revert", h.RevertPullDialog)
		r.Get("/{owner}/{repo}/commits/{sha}/revert", h.RevertCommitDialog)
		r.Get("/{owner}/{repo}/commits/{sha}/cherry-pick", h.CherryPickCommitDialog)
		r.With(middleware.PersonRateLimit(expansionsPerMinute, time.Minute, h.RateLimited)).Get("/{owner}/{repo}/commit/{sha}/expand", h.CommitDiffExpandFragment)
	})

	r.With(authMW, apiBodyLimit).Post("/api/v1/markdown/preview", h.MarkdownPreview)

	r.Route("/api/v1/user/keys", func(r chi.Router) {
		r.Use(authMW, apiBodyLimit)
		r.Get("/", h.ListSSHKeys)
		r.Post("/", h.AddSSHKey)
		r.Delete("/{id}", h.DeleteSSHKey)
	})

	r.Route("/api/v1/user/gpg_keys", func(r chi.Router) {
		r.Use(authMW, apiBodyLimit)
		r.Get("/", h.ListGPGKeys)
		r.Post("/", h.AddGPGKey)
		r.Delete("/{id}", h.DeleteGPGKey)
		r.Post("/{id}/revoke", h.RevokeGPGKey)
		r.Post("/{id}/restore", h.RestoreGPGKey)
	})
	r.Route("/api/v1/user/ssh_signing_keys", func(r chi.Router) {
		r.Use(authMW, apiBodyLimit)
		r.Get("/", h.ListSSHSigningKeys)
		r.Post("/", h.AddSSHSigningKey)
		r.Delete("/{id}", h.DeleteSSHSigningKey)
		r.Post("/{id}/revoke", h.RevokeSSHSigningKey)
		r.Post("/{id}/restore", h.RestoreSSHSigningKey)
	})

	r.Route("/api/v1/user/passkeys", func(r chi.Router) {
		r.Use(authMW, apiBodyLimit)
		r.Post("/options", h.PasskeyAddOptions)
		r.Post("/confirm-options", h.PasskeyConfirmOptions)
		r.Post("/", h.AddPasskey)
		r.Patch("/{id}", h.RenamePasskey)
		r.Post("/{id}/remove", h.RemovePasskey)
	})

	r.Route("/api/v1/user/transfers", func(r chi.Router) {
		r.Use(authMW, apiBodyLimit)
		r.Get("/", h.ListRepoTransfers)
		r.Post("/{id}/accept", h.AcceptRepoTransfer)
		r.Post("/{id}/decline", h.DeclineRepoTransfer)
	})

	r.Route("/api/v1/user/tokens", func(r chi.Router) {
		r.Use(authMW, apiBodyLimit)
		r.Post("/", h.CreateToken)
		r.Delete("/{id}", h.DeleteToken)
	})

	r.Route("/api/v1/oauth", func(r chi.Router) {
		r.Use(authMW, apiBodyLimit)
		r.Post("/apps", h.CreateOAuthApp)
		r.Delete("/apps/{id}", h.DeleteOAuthApp)
		r.Delete("/authorizations/{id}", h.RevokeOAuthAuthorization)
	})

	r.Route("/api/v1/user/replies", func(r chi.Router) {
		r.Use(authMW, apiBodyLimit)
		r.Get("/", h.ListSavedRepliesFragment)
		r.Post("/", h.CreateSavedReply)
		r.Patch("/{id}", h.UpdateSavedReply)
		r.Delete("/{id}", h.DeleteSavedReply)
	})

	r.With(authMW).Post("/settings/security/setup", h.SetupTOTP)
	r.With(authMW).Post("/api/v1/user/totp/enable", h.EnableTOTP)
	r.With(authMW).Post("/api/v1/user/totp/disable", h.DisableTOTP)

	// No auth: these read the cz_totp_pending cookie.
	r.Get("/auth/2fa", h.PageTOTPVerify)
	r.Post("/auth/2fa/verify", h.VerifyTOTP)
	r.With(middleware.NoStore, apiBodyLimit, passkeyLimit).Post("/api/v1/auth/passkey/2fa-options", h.PasskeySecondFactorOptions)

	// No auth middleware: the handlers check the runner's own tokens.
	if cfg.CI.Enabled {
		r.Route("/api/runner", func(r chi.Router) {
			r.Use(middleware.NoStore)
			r.With(apiBodyLimit).Post("/register", h.RunnerRegister)
			r.With(apiBodyLimit).Post("/claim", h.RunnerClaim)
			r.With(apiBodyLimit).Post("/jobs/{id}/heartbeat", h.RunnerHeartbeat)
			r.With(apiBodyLimit).Post("/jobs/{id}/steps/{position}", h.RunnerStep)
			r.With(apiBodyLimit).Post("/jobs/{id}/finish", h.RunnerFinish)
			// The log body is read under its own cap; the artifact body is an archive, capped past the limit so the
			// service can refuse it by name.
			r.Post("/jobs/{id}/log", h.RunnerPostLog)
			r.With(middleware.MaxBodySize(cfg.CI.MaxArtifactBytes+handler.ReleaseAssetBodyOverhead)).
				Post("/jobs/{id}/artifacts", h.RunnerUploadArtifact)
			r.With(apiBodyLimit).Post("/jobs/{id}/cache/restore", h.RunnerRestoreCache)
			r.With(apiBodyLimit).Post("/jobs/{id}/actions/{index}", h.RunnerAction)
			r.With(middleware.MaxBodySize(cfg.CI.MaxCacheBytes+handler.ReleaseAssetBodyOverhead)).
				Post("/jobs/{id}/cache", h.RunnerSaveCache)
		})
	}

	r.Route("/api/scim/v2", func(r chi.Router) {
		r.Use(middleware.NoStore, middleware.SCIMAuth(services.SCIM, service.ErrSCIMUnauthorized, handler.WriteSCIMError))
		r.NotFound(h.SCIMNotFound)
		r.MethodNotAllowed(h.SCIMMethodNotAllowed)
		r.Get("/ServiceProviderConfig", h.SCIMServiceProviderConfig)
		r.Get("/ResourceTypes", h.SCIMResourceTypes)
		r.Get("/ResourceTypes/{id}", h.SCIMResourceType)
		r.Get("/Schemas", h.SCIMSchemas)
		r.Get("/Schemas/{id}", h.SCIMSchema)
		r.Get("/Users", h.SCIMListUsers)
		r.Get("/Users/{id}", h.SCIMGetUser)
		r.Delete("/Users/{id}", h.SCIMDeleteUser)
		r.Get("/Groups", h.SCIMListGroups)
		r.Get("/Groups/{id}", h.SCIMGetGroup)
		r.Delete("/Groups/{id}", h.SCIMDeleteGroup)
		r.Group(func(r chi.Router) {
			r.Use(middleware.MaxBodySize(handler.MaxSCIMBodyBytes))
			r.Post("/Users", h.SCIMCreateUser)
			r.Put("/Users/{id}", h.SCIMReplaceUser)
			r.Patch("/Users/{id}", h.SCIMPatchUser)
			r.Post("/Groups", h.SCIMCreateGroup)
			r.Put("/Groups/{id}", h.SCIMReplaceGroup)
			r.Patch("/Groups/{id}", h.SCIMPatchGroup)
		})
	})

	// DECISION(csrf): Git and LFS routes drop cookies, so that a session can never act here, because they skip the CSRF
	// check. Remove only if they stop skipping it.
	noCookieGitMW := func(next http.HandlerFunc) http.Handler {
		authed := gitAuthMW(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Del("Cookie")
			authed.ServeHTTP(w, r)
		})
	}
	// DECISION(git-route-patterns): these patterns and the CSRF exemptions, isGitEndpoint and isLFSPath in
	// internal/middleware, must match. Remove only together with the exemptions.
	r.Handle("GET /{owner}/{repo}/info/refs", noCookieGitMW(h.GitInfoRefs))
	r.Handle("POST /{owner}/{repo}/git-upload-pack", noCookieGitMW(h.GitUploadPack))
	r.Handle("POST /{owner}/{repo}/git-receive-pack", noCookieGitMW(h.GitReceivePack))

	r.Handle("POST /{owner}/{repo}/info/lfs/objects/batch", noCookieGitMW(h.LFSBatch))
	r.Handle("GET /{owner}/{repo}/lfs/objects/{oid}", noCookieGitMW(h.LFSDownload))
	r.Handle("PUT /{owner}/{repo}/lfs/objects/{oid}", noCookieGitMW(h.LFSUpload))
	// git-lfs reads 404 here as "this server has no locking" and pushes normally.
	r.HandleFunc("/{owner}/{repo}/info/lfs/locks", h.LFSNotFound)
	r.HandleFunc("/{owner}/{repo}/info/lfs/locks/*", h.LFSNotFound)

	// /v2 is not in RequireSetup's allow-list: before setup it redirects to /setup, as git transport does.
	if cfg.Registry.Enabled {
		registryMW := middleware.RegistryAuth(services.Registry, services.Registry.Realm(), services.Registry.Service())
		r.Get("/v2/token", h.RegistryToken)
		r.With(registryMW).HandleFunc("/v2", h.Registry)
		r.With(registryMW).HandleFunc("/v2/*", h.Registry)
	} else {
		r.HandleFunc("/v2", h.RegistryDisabled)
		r.HandleFunc("/v2/*", h.RegistryDisabled)
	}

	// Explicit prefixes, so chi's radix tree prefers these over the parameterized /{owner}/{repo} routes.
	staticFS, _ := fs.Sub(frontend, "frontend")
	staticAssets, err := assets.New(staticFS)
	if err != nil {
		return nil, err
	}
	assets.SetDefault(staticAssets)
	r.Handle("/static/*", staticAssets)
	r.Handle("/htmx.min.js", staticAssets)
	r.Handle("/alpine.min.js", staticAssets)

	// Some browsers and bots request /favicon.ico even when <link rel="icon"> is declared.
	faviconBytes, _ := fs.ReadFile(staticFS, "static/favicon.svg")
	r.Get("/favicon.ico", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(faviconBytes)
	})

	return &probeMux{Mux: r, probes: withDevProbes(map[string]http.HandlerFunc{
		HealthzPath: h.Healthz,
		ReadyzPath:  h.Readyz,
	})}, nil
}

const (
	HealthzPath = "/healthz"
	ReadyzPath  = "/readyz"
)

// ProbePaths are answered outside chi, so the route walk can't see them to check they're reserved.
func ProbePaths() []string { return []string{HealthzPath, ReadyzPath} }

// Answers probes ahead of all middleware: no log line, cookie, setup redirect, auth or rate limit.
type probeMux struct {
	*chi.Mux
	probes map[string]http.HandlerFunc
}

func (m *probeMux) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	probe, ok := m.probes[r.URL.Path]
	if !ok {
		m.Mux.ServeHTTP(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}
	probe(w, r)
}
