package view

import "github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"

type SecretModeOption struct {
	Value, Label string
	Selected     bool
}

type SecretModeGroup struct {
	Label   string
	Options []SecretModeOption
}

type SecretRuleRow struct {
	// Name is the form field, empty for a rule this scope cannot change.
	Name        string
	Label       string
	Matches     string
	Expression  string
	Badge       string
	OpenAlerts  int
	AlertsURL   string
	ModeOptions []SecretModeGroup
	// Shown in place of the options when there is nothing to choose.
	ModeText string
}

// SecretRuleForm fills the dialog that edits a custom rule; its keys are the dialog's fields.
type SecretRuleForm struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Pattern     string `json:"pattern"`
	Mode        string `json:"mode"`
	// The pattern last tried, which alone may block.
	Tried string `json:"tried"`
}

type SecretCustomRuleRow struct {
	SecretRuleRow
	Form SecretRuleForm
}

type SecretRuleTrialData struct {
	Pattern        string
	Where          string
	Matches, Files int
	First          []SecretRuleTrialMatch
	Incomplete     bool
}

type SecretRuleTrialMatch struct{ Location, Hint string }

type SecretRulesData struct {
	// The forms post to paths below it.
	ActionURL      string
	SecurityURL    string
	Instance       bool
	ReadOnly       bool
	PushProtection bool
	Rechecking     bool
	RecheckText    string
	RecheckClosed  int
	Rules          []SecretRuleRow
	CustomRules    []SecretCustomRuleRow
	MaxCustomRules int
	AlertPaths     []string
	OffPaths       []string
	// The instance's lists, for a repository that may opt out of them.
	InstanceAlertPaths []string
	InstanceOffPaths   []string
	UsesInstancePaths  bool
}

type SecretRulesPageData struct {
	BasePage
	Owner, RepoName string
	Rules           SecretRulesData
}

type AdminSecretScanningData struct {
	BasePage
	Rules SecretRulesData
}

func SecretModeLabel(m secretscan.Mode) string {
	switch m {
	case secretscan.Block:
		return "Block"
	case secretscan.Alert:
		return "Alert only"
	}
	return "Off"
}
