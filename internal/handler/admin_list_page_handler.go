package handler

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

const adminListPerPage = 50

func adminListPage(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil {
		return 1
	}
	return n
}

func (h *Handler) PageAdminRepos(w http.ResponseWriter, r *http.Request) {
	claims, _ := middleware.ClaimsFromContext(r.Context())
	q := r.URL.Query()
	f := model.AdminRepoFilter{Query: strings.TrimSpace(q.Get("q")), State: q.Get("state"), Visibility: q.Get("visibility")}
	f.Sort, f.Desc = model.AdminRepoSort.Resolve(q.Get("sort"), q.Get("dir"))
	list, err := h.Services.Repo.ListForAdmin(r.Context(), claims.UserID, f, adminListPage(r), adminListPerPage)
	if err != nil {
		slog.Error("list repositories for admin", "error", err)
		h.ServerError(w, r)
		return
	}
	h.render(w, r, pages.AdminRepos(view.AdminReposData{
		BasePage: basePage(r, h.Services),
		Repos:    list.Rows, Filter: f, TotalCount: list.Total, Page: list.Page, PerPage: adminListPerPage,
		Confirm: h.confirmFactors(r, claims.UserID),
	}))
}

func (h *Handler) PageAdminOrgs(w http.ResponseWriter, r *http.Request) {
	claims, _ := middleware.ClaimsFromContext(r.Context())
	q := r.URL.Query()
	f := model.AdminOrgFilter{Query: strings.TrimSpace(q.Get("q")), Owners: q.Get("owners")}
	f.Sort, f.Desc = model.AdminOrgSort.Resolve(q.Get("sort"), q.Get("dir"))
	list, err := h.Services.Org.ListForAdmin(r.Context(), claims.UserID, f, adminListPage(r), adminListPerPage)
	if err != nil {
		slog.Error("list organizations for admin", "error", err)
		h.ServerError(w, r)
		return
	}
	h.render(w, r, pages.AdminOrgs(view.AdminOrgsData{
		BasePage: basePage(r, h.Services),
		Orgs:     list.Rows, Filter: f, TotalCount: list.Total, Page: list.Page, PerPage: adminListPerPage,
		Confirm: h.confirmFactors(r, claims.UserID),
	}))
}
