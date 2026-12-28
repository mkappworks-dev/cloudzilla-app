package view

import "time"

type DeletedPageData struct {
	BasePage
	Owner, RepoName   string
	Noun              string
	Number            int
	ListURL, ListName string
	DeletedAt         time.Time
	DeletedBy         string
	WasHidden         bool
	CanManage         bool
}
