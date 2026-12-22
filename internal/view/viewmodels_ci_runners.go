package view

import "time"

type RunnerRow struct {
	ID          int64
	Name        string
	Labels      []string
	Version     string
	Status      string // online, offline or revoked
	LastContact *time.Time
	// CurrentJob is empty when the runner is idle; CurrentJobURL is the Run's page.
	CurrentJob    string
	CurrentJobURL string
}

type RunnersFragData struct {
	Rows []RunnerRow
	// Base is the path the card's forms post to: /admin/runners, /{owner}/{repo}/settings/runners or /orgs/{org}/settings/runners.
	Base        string
	Description string
	// Fleet adds the version and current Job columns, which the repo view leaves out.
	Fleet bool
}

type RunnerTokenFragData struct {
	Token   string
	Command string
	// Instance says the runner will serve every repository.
	Instance bool
	// Org is the organization whose repositories the runner will serve; empty for any other scope.
	Org string
}

type CILimit struct {
	Label string
	Key   string
	Value string
}

type AdminRunnersData struct {
	BasePage
	Runners   RunnersFragData
	Limits    []CILimit
	ServerURL string
}

type RunnerDialogData struct {
	Base     string
	Title    string
	Instance bool
}
