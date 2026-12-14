package view

import (
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// SecretTypes is the filter's order: the labels are the scanner's pattern ids, spelled for people.
var SecretTypes = []struct{ ID, Label string }{
	{"aws_access_key_id", "AWS access key ID"},
	{"private_key", "Private key"},
	{"cloudzilla_token", "Cloudzilla access token"},
	{"jwt_secret", "JWT signing secret"},
	{"generic_api_key", "Generic API key"},
}

// SecretBlock is a web commit refused by push protection, for the editor's alert.
type SecretBlock struct {
	TypeLabel, Path string
	Line, More      int
	// Revoked marks a Cloudzilla token the instance deleted: there is nothing to allow.
	Revoked  bool
	AlertURL string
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
	}
	return resolution
}

// SecretHintDisplay spells the stored hint: the first and last four characters get an ellipsis between them, and a
// private key's key kind becomes its header line.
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
	OpenCount    int
	BlockedCount int
	ClosedCount  int
	// HistoryScanning is true until the one-time scan of existing commits has finished; HistoryIncomplete, once it
	// stopped at its time or size budget and may have missed older commits.
	HistoryScanning   bool
	HistoryIncomplete bool
	// PushProtection is secret_scanning.push_protection: whether a push that adds a secret is refused.
	PushProtection bool
	TypeOptions    []SecretTypeOption
	Rows           []SecretAlertRow
	OpenTabURL     string
	BlockedTabURL  string
	ClosedTabURL   string
	Page           int
	PrevURL        string
	NextURL        string
}

type SecretSnippetView struct {
	Path        string
	CommitShort string
	FileURL     string
	Lines       []SecretSnippetViewLine
	// Gone is set when the commit or file is no longer in the repository.
	Gone bool
	// NoCommit is set for an alert from a web edit that was refused: there never was a commit.
	NoCommit bool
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
	// Detail is a resolution label or "history scan".
	Detail string
	When   time.Time
	// Count is how many consecutive rejections a folded blocked event stands for; 0 or 1 is a single one.
	Count int
}

// FoldBlockedEvents merges each run of adjacent blocked events by the same actor and ref into one event carrying the
// run's count and its latest time. Events keep their input order, so any other event splits a run.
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
	Owner, RepoName string
	ListURL         string
	ActionURL       string
	Number          int
	TypeID          string
	TypeLabel       string
	Hint            string
	Closed          bool
	Blocked         bool
	AutoRevoked     bool
	Incomplete      bool
	// CanAllow is false for a Cloudzilla token: it is revoked, not allowed.
	CanAllow         bool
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

// SecretHowToFix is the numbered list on the alert page. A token is revoked by the instance itself, so its steps differ.
// An edit refused before it was committed left nothing in history, so its steps don't warn about clones.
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
