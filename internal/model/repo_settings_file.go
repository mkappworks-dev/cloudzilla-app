package model

const RepoSettingsFileVersion = 1

type RepoSettingsFile struct {
	Version      int                   `json:"version"`
	Features     *FeatureSettings      `json:"features,omitempty"`
	PullRequests *PullRequestSettings  `json:"pull_requests,omitempty"`
	Labels       []LabelSettings       `json:"labels,omitzero"`
	BranchRules  []BranchRuleSettings  `json:"branch_rules,omitzero"`
	TagRules     []TagRuleSettings     `json:"tag_rules,omitzero"`
	PushRules    *PushRuleSettings     `json:"push_rules,omitempty"`
	Environments []EnvironmentSettings `json:"environments,omitzero"`

	Contributions *ContributionFileSettings `json:"contributions,omitempty"`
}

type ContributionFileSettings struct {
	PullRequests         ContributionLevel `json:"pull_requests"`
	Issues               ContributionLevel `json:"issues"`
	Discussions          ContributionLevel `json:"discussions"`
	Comments             ContributionLevel `json:"comments"`
	DeletionRequests     bool              `json:"deletion_requests"`
	ApprovedContributors []string          `json:"approved_contributors"`
}

type FeatureSettings struct {
	Issues         bool `json:"issues"`
	Discussions    bool `json:"discussions"`
	Projects       bool `json:"projects"`
	Wiki           bool `json:"wiki"`
	CodeNavigation bool `json:"code_navigation"`
}

type PullRequestSettings struct {
	AllowFastForward    bool `json:"allow_fast_forward"`
	AllowMergeCommit    bool `json:"allow_merge_commit"`
	AllowSquashMerge    bool `json:"allow_squash_merge"`
	AllowRebaseMerge    bool `json:"allow_rebase_merge"`
	DeleteBranchOnMerge bool `json:"delete_branch_on_merge"`
}

type LabelSettings struct {
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
}

type BranchRuleSettings struct {
	Pattern                string   `json:"pattern"`
	RequireReviewCount     int      `json:"require_review_count"`
	RequireStatusChecks    []string `json:"require_status_checks"`
	BlockForcePush         bool     `json:"block_force_push"`
	RequirePullRequest     bool     `json:"require_pull_request"`
	IgnoreStaleApprovals   bool     `json:"ignore_stale_approvals"`
	RequireResolvedThreads bool     `json:"require_resolved_threads"`
	RequireSignedCommits   bool     `json:"require_signed_commits"`
	RequireCodeOwnerReview bool     `json:"require_code_owner_review"`
	AllowAdminBypass       bool     `json:"allow_admin_bypass"`
	MergeQueue             bool     `json:"merge_queue"`
	MergeQueueBuilds       int      `json:"merge_queue_builds"`
	MergeQueueTimeout      int      `json:"merge_queue_timeout_minutes"`
	RestrictPushes         bool     `json:"restrict_pushes"`
	PushAllowlist          []string `json:"push_allowlist"`
	RestrictMerges         bool     `json:"restrict_merges"`
	MergeAllowlist         []string `json:"merge_allowlist"`
}

type TagRuleSettings struct {
	Pattern          string   `json:"pattern"`
	RestrictCreation bool     `json:"restrict_creation"`
	CreateAllowlist  []string `json:"create_allowlist"`
	AllowWorkflows   bool     `json:"allow_workflows"`
	MoveAllowlist    []string `json:"move_allowlist"`
	AllowAdminBypass bool     `json:"allow_admin_bypass"`
}

type PushRuleSettings struct {
	MaxFileBytes         int64    `json:"max_file_bytes"`
	ProtectedPaths       []string `json:"protected_paths"`
	Allowlist            []string `json:"allowlist"`
	CommitMessagePattern string   `json:"commit_message_pattern"`
	AllowAdminBypass     bool     `json:"allow_admin_bypass"`
}

type EnvironmentSettings struct {
	Name              string   `json:"name"`
	WaitMinutes       int      `json:"wait_minutes"`
	RequireReview     bool     `json:"require_review"`
	Reviewers         []string `json:"reviewers"`
	BlockSelfApproval bool     `json:"block_self_approval"`
	AllowAdminBypass  bool     `json:"allow_admin_bypass"`
	RestrictRefs      bool     `json:"restrict_refs"`
	BranchPatterns    []string `json:"branch_patterns"`
	TagPatterns       []string `json:"tag_patterns"`
}

type SettingsChange string

const (
	SettingsChangeNew       SettingsChange = "New"
	SettingsChangeChanged   SettingsChange = "Changed"
	SettingsChangeUnchanged SettingsChange = "Unchanged"
	SettingsChangeNotInFile SettingsChange = "Not in file"
	SettingsChangeRemoved   SettingsChange = "Removed"
)

type SettingsPlan struct {
	Sections []SettingsPlanSection
	Changes  int
	Removals int
	Digest   string
}

type SettingsPlanSection struct {
	Key       string
	Title     string
	Removable string
	Items     []SettingsPlanItem
}

type SettingsPlanItem struct {
	Name     string
	Change   SettingsChange
	Details  []string
	Warnings []string
}

func (s SettingsPlanSection) Count(c SettingsChange) int {
	n := 0
	for _, it := range s.Items {
		if it.Change == c {
			n++
		}
	}
	return n
}
