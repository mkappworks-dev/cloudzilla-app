package view

import "time"

type RunnerRow struct {
	ID            int64
	Name          string
	Labels        []string
	Version       string
	Status        string
	LastContact   *time.Time
	CurrentJob    string
	CurrentJobURL string
}

type RunnersFragData struct {
	Rows        []RunnerRow
	Base        string
	Description string
	Fleet       bool
}

type RunnerTokenFragData struct {
	Token    string
	Command  string
	Instance bool
	Org      string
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
