package view

type ActionsEnvironmentsData struct {
	BasePage
	Owner, RepoName string
	ActionsURL      string
	// Empty for a viewer who can't open the settings.
	SettingsURL  string
	Environments []EnvironmentStateView
}

type EnvironmentStateView struct {
	Name         string
	URL          string
	Live, Latest *DeploymentRow
}

type ActionsEnvironmentData struct {
	BasePage
	Owner, RepoName string
	ActionsURL      string
	ListURL         string
	SettingsURL     string
	Name            string
	Deleted         bool
	Deployments     []DeploymentRow
	Page            int
	PrevURL         string
	NextURL         string
}

type DeploymentRow struct {
	RunRow
	Job string
	// Where the environment answers, as the workflow's url said.
	Address   string
	Live      bool
	Decisions []DeploymentDecisionView
}
