package view

import (
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// In the order pages list them; the ids are the scanner's rule types. Backticks in Matches mark code.
var SecretTypes = []struct{ ID, Label, Matches string }{
	{"private_key", "Private key", "RSA, EC, OpenSSH, PGP and PKCS#8 keys, with their key material."},
	{"aws_access_key_id", "AWS access key ID", "`AKIA` and `ASIA` IDs, except the ones in the AWS documentation."},
	{"github_token", "GitHub token", "`ghp_`, `gho_`, `ghu_`, `ghs_`, `ghr_` and `github_pat_`."},
	{"gitlab_token", "GitLab token", "`glpat-`."},
	{"slack_token", "Slack token", "`xoxb-` and `xoxp-`."},
	{"stripe_key", "Stripe live key", "`sk_live_` and `rk_live_`."},
	{"google_api_key", "Google API key", "`AIza`."},
	{"jwt_secret", "JWT signing secret", "A literal of 16 or more characters assigned to a name like `JWT_SECRET`."},
	{"generic_api_key", "Generic API key", "A random-looking value assigned to a name like `api_key` or `token`. Expect false positives."},
	{"cloudzilla_token", "Cloudzilla access token", "A live token of this instance. It is deleted as soon as it is found, on every path, so this rule can't be changed."},
}

type SecretBlock struct {
	TypeLabel, Path string
	Line, More      int
	Revoked         bool
	AlertURL        string
}

func SecretTypeLabel(id string) string {
	for _, t := range SecretTypes {
		if t.ID == id {
			return t.Label
		}
	}
	return id
}

func SecretResolutionLabel(resolution string) string {
	switch resolution {
	case model.SecretResolutionRevoked:
		return "Revoked"
	case model.SecretResolutionFalsePositive:
		return "False positive"
	case model.SecretResolutionUsedInTests:
		return "Used in tests"
	case model.SecretResolutionRuleChanged:
		return "Rule change"
	}
	return resolution
}

func SecretHintDisplay(secretType, hint string) string {
	if secretType == "private_key" {
		if hint == "PRIVATE" {
			return "-----BEGIN PRIVATE KEY-----"
		}
		return "-----BEGIN " + hint + " PRIVATE KEY-----"
	}
	if r := []rune(hint); len(r) == 8 {
		return string(r[:4]) + "…" + string(r[4:])
	}
	return hint
}

type SecretTypeOption struct {
	Value, Label string
	Selected     bool
}

type SecretAlertRow struct {
	Number          int
	URL             string
	TypeLabel       string
	Hint            string
	Closed          bool
	Blocked         bool
	AutoRevoked     bool
	Incomplete      bool
	ResolutionLabel string
	Location        string
	CommitShort     string
	CommitURL       string
	Pusher          string
	DetectedAt      time.Time
	ClosedBy        string
	ClosedAt        time.Time
}

type SecretAlertsData struct {
	BasePage
	Owner, RepoName string
	State           string
	Type            string
	// OpenCount is the open alerts a ref reaches, the number the repository's Security tab shows; BlockedCount is the
	// open ones no ref reaches yet.
	OpenCount         int
	BlockedCount      int
	ClosedCount       int
	HistoryScanning   bool
	HistoryFailed     bool
	HistoryIncomplete bool
	// Zero unless the last scan covered everything.
	HistoryCheckedAt time.Time
	CanScan          bool
	ScanURL          string
	PushProtection   bool
	RulesURL         string
	TypeOptions      []SecretTypeOption
	Rows             []SecretAlertRow
	OpenTabURL       string
	BlockedTabURL    string
	ClosedTabURL     string
	Page             int
	PrevURL          string
	NextURL          string
}

type SecretSnippetView struct {
	Path        string
	CommitShort string
	FileURL     string
	Lines       []SecretSnippetViewLine
	Gone        bool
	NoCommit    bool
}

type SecretSnippetViewLine struct {
	Number              int
	Secret              bool
	Before, Mask, After string
}

type SecretEventView struct {
	Kind        string
	Actor       string
	ActorURL    string
	CommitShort string
	CommitURL   string
	Ref         string
	Detail      string
	When        time.Time
	Count       int
}

func FoldBlockedEvents(events []SecretEventView) []SecretEventView {
	out := make([]SecretEventView, 0, len(events))
	for _, ev := range events {
		if ev.Kind != model.SecretEventBlocked {
			out = append(out, ev)
			continue
		}
		if n := len(out); n > 0 {
			prev := &out[n-1]
			if prev.Kind == model.SecretEventBlocked && prev.Actor == ev.Actor && prev.Ref == ev.Ref {
				prev.Count++
				if ev.When.After(prev.When) {
					prev.When = ev.When
				}
				continue
			}
		}
		ev.Count = 1
		out = append(out, ev)
	}
	return out
}

type SecretLocationView struct {
	Text        string
	CommitShort string
	CommitURL   string
}

type SecretAlertData struct {
	BasePage
	Owner, RepoName  string
	ListURL          string
	ActionURL        string
	Number           int
	TypeID           string
	TypeLabel        string
	Hint             string
	Closed           bool
	Blocked          bool
	AutoRevoked      bool
	Incomplete       bool
	CanAllow         bool
	CanReopen        bool
	RulesURL         string
	ResolutionLabel  string
	CommitShort      string
	CommitURL        string
	Pusher           string
	Ref              string
	BlockedBy        string
	BlockedAt        time.Time
	DetectedAt       time.Time
	Snippet          SecretSnippetView
	HowToFix         []string
	Events           []SecretEventView
	Locations        []SecretLocationView
	OnDefaultBranch  bool
	DefaultBranch    string
	DefaultCommit    string
	DefaultCommitURL string
}

func SecretHowToFix(secretType string, committed bool) []string {
	stays := func(what string) string {
		if committed {
			return "Deleting the file doesn't help: the " + what + " stays in history and in every clone."
		}
		return "The edit was refused, so the " + what + " never reached the repository, but it may be saved wherever it was copied from."
	}
	switch secretType {
	case "cloudzilla_token":
		return []string{
			"Cloudzilla deleted this token when it found it, so it no longer works. Create a new one under Settings if you still need it.",
			"Move the new token out of the repository, for example into a pipeline secret.",
		}
	case "private_key":
		return []string{
			"Remove the key from every server and account that trusts it, and generate a new pair. " + stays("key"),
			"Keep the new private key out of the repository.",
			"Close this alert as Revoked.",
		}
	case "aws_access_key_id":
		return []string{
			"Deactivate the key in AWS IAM and issue a new one. " + stays("key"),
			"Move the new key out of the repository, for example into a pipeline secret.",
			"Close this alert as Revoked.",
		}
	}
	return []string{
		"Rotate the secret with whatever issued it. " + stays("value"),
		"Move the new value out of the repository, for example into a pipeline secret.",
		"Close this alert as Revoked.",
	}
}

func ShortSHA(sha string) string {
	return sha[:min(len(sha), 7)]
}
