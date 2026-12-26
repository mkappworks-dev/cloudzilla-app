package model

const (
	ScopeRepoRead    = "repo:read"
	ScopeRepoWrite   = "repo:write"
	ScopeIssuesWrite = "issues:write"
	ScopePullsWrite  = "pulls:write"
)

var Scopes = []string{ScopeRepoRead, ScopeRepoWrite, ScopeIssuesWrite, ScopePullsWrite}

var scopeDescriptions = map[string]string{
	ScopeRepoRead:    "Read repositories, issues, pull requests and releases you can access",
	ScopeRepoWrite:   "Create and update repository content: issues, pull requests, releases, branches, pushes",
	ScopeIssuesWrite: "Create and update issues and issue comments",
	ScopePullsWrite:  "Create and update pull requests, reviews and comments",
}

// Not in Scopes, which is also the OAuth consent list: only personal access tokens and device logins can hold these.
const (
	ScopePackagesRead  = "packages:read"
	ScopePackagesWrite = "packages:write"
)

var PackageScopes = []string{ScopePackagesRead, ScopePackagesWrite}

var packageScopeDescriptions = map[string]string{
	ScopePackagesRead:  "Pull container images and download package files from repositories you can read",
	ScopePackagesWrite: "Push and delete container images and package files in repositories you can write to",
}

func ScopeDescription(scope string) string {
	if d, ok := scopeDescriptions[scope]; ok {
		return d
	}
	if scope == ScopeAuditRead {
		return "Read the instance's audit log, with IP addresses and emails. Needs an expiry within a year, and works only while you are a superadmin"
	}
	return packageScopeDescriptions[scope]
}

// Lets a personal access token administer repositories and organizations without a confirmation prompt. OAuth apps
// can't be granted it.
const ScopeRepoAdmin = "repo:admin"

// Opens the audit log API and nothing else. Only a superadmin's personal access token can hold it.
const ScopeAuditRead = "audit:read"

func IsKnownScope(scope string) bool {
	_, ok := scopeDescriptions[scope]
	return ok
}

func IsDeviceScope(scope string) bool {
	_, pkg := packageScopeDescriptions[scope]
	return IsKnownScope(scope) || pkg
}

func IsTokenScope(scope string) bool {
	return IsDeviceScope(scope) || scope == ScopeRepoAdmin || scope == ScopeAuditRead
}
