package view

import (
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

type AdminReposData struct {
	BasePage
	Repos      []model.AdminRepoRow
	Filter     model.AdminRepoFilter
	TotalCount int
	Page       int
	PerPage    int
	Confirm    components.ConfirmFactors
}

func (d AdminReposData) MayManage(r model.AdminRepoRow) bool { return r.Owned || d.AdminMode != nil }

type AdminOrgsData struct {
	BasePage
	Orgs       []model.AdminOrgRow
	Filter     model.AdminOrgFilter
	TotalCount int
	Page       int
	PerPage    int
	Confirm    components.ConfirmFactors
}

func (d AdminOrgsData) MayManage(o model.AdminOrgRow) bool { return o.Owned || d.AdminMode != nil }
