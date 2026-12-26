package pages

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

const (
	adminTransferRepoDialog = "admin-transfer-repo"
	adminArchiveRepoDialog  = "admin-archive-repo"
	adminDeleteRepoDialog   = "admin-delete-repo"
	adminOrgOwnerDialog     = "admin-org-owner"
	adminDeleteOrgDialog    = "admin-delete-org"
)

func adminListURL(path string, page int, sort string, desc bool, filters map[string]string) string {
	q := url.Values{"page": {strconv.Itoa(page)}, "sort": {sort}, "dir": {sortDir(desc)}}
	for k, v := range filters {
		if v != "" {
			q.Set(k, v)
		}
	}
	return path + "?" + q.Encode()
}

func adminReposURL(f model.AdminRepoFilter, page int) string {
	return adminListURL("/admin/repositories", page, f.Sort, f.Desc, map[string]string{"q": f.Query, "state": f.State, "visibility": f.Visibility})
}

func adminReposSortURL(f model.AdminRepoFilter, key string) string {
	f.Sort, f.Desc = key, model.AdminRepoSort.Toggle(f.Sort, f.Desc, key)
	return adminReposURL(f, 1)
}

func adminReposSortLinks(f model.AdminRepoFilter) []components.SortStripLink {
	var out []components.SortStripLink
	for _, c := range [][2]string{{"Name", "name"}, {"Size", "size"}, {"Updated", "updated"}, {"Created", "created"}} {
		out = append(out, components.SortStripLink{Label: c[0], Href: adminReposSortURL(f, c[1]), Dir: ariaSort(f.Sort, c[1], f.Desc)})
	}
	return out
}

func adminOrgsURL(f model.AdminOrgFilter, page int) string {
	return adminListURL("/admin/organizations", page, f.Sort, f.Desc, map[string]string{"q": f.Query, "owners": f.Owners})
}

func adminOrgsSortURL(f model.AdminOrgFilter, key string) string {
	f.Sort, f.Desc = key, model.AdminOrgSort.Toggle(f.Sort, f.Desc, key)
	return adminOrgsURL(f, 1)
}

func adminOrgsSortLinks(f model.AdminOrgFilter) []components.SortStripLink {
	var out []components.SortStripLink
	for _, c := range [][2]string{{"Name", "name"}, {"Members", "members"}, {"Repositories", "repos"}, {"Size", "size"}, {"Created", "created"}} {
		out = append(out, components.SortStripLink{Label: c[0], Href: adminOrgsSortURL(f, c[1]), Dir: ariaSort(f.Sort, c[1], f.Desc)})
	}
	return out
}

func adminModeHref(next string) string {
	return "/admin/mode?" + url.Values{"next": {next}}.Encode()
}

func adminReposNeedMode(data view.AdminReposData) bool {
	if data.AdminMode != nil {
		return false
	}
	for _, r := range data.Repos {
		if r.DeletedAt == nil && !r.Owned {
			return true
		}
	}
	return false
}

func adminOrgsNeedMode(data view.AdminOrgsData) bool {
	if data.AdminMode != nil {
		return false
	}
	for _, o := range data.Orgs {
		if !o.Owned {
			return true
		}
	}
	return false
}

func adminRepoAPI(r model.AdminRepoRow, action string) string {
	return "/api/v1/repos/" + url.PathEscape(r.OwnerName) + "/" + url.PathEscape(r.Name) + "/" + action
}

// A private repository the viewer can't open is named but not linked, since the link would answer 404.
func adminRepoLink(data view.AdminReposData, r model.AdminRepoRow) string {
	if r.DeletedAt != nil || r.Private && !data.MayManage(r) {
		return ""
	}
	return "/" + r.OwnerName + "/" + r.Name
}

func adminRepoSize(r model.AdminRepoRow) string {
	if r.SizeBytes == nil {
		return "Not measured"
	}
	return service.FormatBytes(*r.SizeBytes)
}

func adminMenuTrigger(label string) templ.Attributes {
	return templ.Attributes{
		"aria-label": label,
		"class":      "inline-grid h-8 w-8 place-items-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground focus-visible:outline-hidden focus-visible:ring-2 focus-visible:ring-ring",
	}
}

const adminDangerItem = "text-[13px] text-destructive hover:bg-destructive/10 hover:text-destructive focus:bg-destructive/10 focus:text-destructive"

func jsonAttr(m map[string]string) string {
	b, _ := json.Marshal(m)
	return string(b)
}

func adminDialogItem(dialog, class, post, name, confirmName string, extra map[string]string) templ.Attributes {
	fill := map[string]string{"post": post, "name": name, "pattern": regexp.QuoteMeta(confirmName)}
	for k, v := range extra {
		fill[k] = v
	}
	return templ.Attributes{"class": class, "data-admin-dialog": dialog, "data-fill": jsonAttr(fill)}
}

func adminPostItem(post, toast string, vals map[string]string) templ.Attributes {
	return templ.Attributes{
		"class": "text-[13px]", "hx-post": post, "hx-swap": "none", "hx-vals": jsonAttr(vals),
		"hx-on::after:request": stashToast(toast),
	}
}

func adminOrgOwnersText(o model.AdminOrgRow) string {
	if o.OwnerCount == 0 {
		return "None"
	}
	s := strings.Join(o.Owners, ", ")
	if more := o.OwnerCount - len(o.Owners); more > 0 {
		s += " +" + strconv.Itoa(more)
	}
	return s
}

func adminOrgDeletedNote(o model.AdminOrgRow) string {
	if o.DeletedRepos == 0 {
		return "It has no repositories."
	}
	return "Its " + components.Count(o.DeletedRepos, "deleted repository", "deleted repositories") + " can't be restored after this."
}
