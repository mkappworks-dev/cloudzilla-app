package router_test

import (
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e *adminListEnv) page(t *testing.T, path string, cookies ...*http.Cookie) string {
	t.Helper()
	rr := serve(e.h, browserRequest(http.MethodGet, path, e.admin, nil), cookies...)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET %s: got %d", path, rr.Code)
	}
	return html.UnescapeString(rr.Body.String())
}

func mustContain(t *testing.T, body string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(body, w) {
			t.Errorf("page lacks %q", w)
		}
	}
}

func mustNotContain(t *testing.T, body string, bad ...string) {
	t.Helper()
	for _, w := range bad {
		if strings.Contains(body, w) {
			t.Errorf("page has %q", w)
		}
	}
}

func TestAdminLists_AreForSuperadmins(t *testing.T) {
	e := newAdminListEnv(t)
	for _, path := range []string{"/admin/repositories", "/admin/organizations"} {
		if rr := serve(e.h, browserRequest(http.MethodGet, path, e.owner, nil)); rr.Code == http.StatusOK {
			t.Errorf("%s: a user got 200", path)
		}
		if rr := serve(e.h, browserRequest(http.MethodGet, path, "", nil)); rr.Code == http.StatusOK {
			t.Errorf("%s: anonymous got 200", path)
		}
		e.page(t, path)
	}
}

func TestPageAdminRepos_OutsideAdminModeShowsOnlyWhatIsAllowed(t *testing.T) {
	e := newAdminListEnv(t)
	repo := e.repo(t, "hidden", true)
	full := e.ownerName + "/hidden"
	list := "/admin/repositories?q=" + e.ownerName

	out := e.page(t, list)
	mustContain(t, out, full, "/admin/mode?next=%2Fadmin%2Frepositories%3F")
	mustNotContain(t, out, repo.Description, `href="/`+full+`"`, "/api/v1/repos/"+full+"/")

	in := e.page(t, list, e.mode)
	mustContain(t, in, `href="/`+full+`"`, "/api/v1/repos/"+full+"/transfer", "/api/v1/repos/"+full+"/archive", "/api/v1/repos/"+full+"/delete")
	mustNotContain(t, in, repo.Description, "/admin/mode?next=%2Fadmin%2Frepositories")
}

func TestPageAdminRepos_FiltersSortsAndPages(t *testing.T) {
	e := newAdminListEnv(t)
	if _, err := e.db.Exec(`INSERT INTO repositories (owner_id, owner_name, name, description, private, size_bytes, is_archived)
		VALUES ($1, $2, 'aaa', '', true, 5000, false), ($1, $2, 'bbb', '', false, 10, true), ($1, $2, 'ccc', '', false, NULL, false)`, e.ownerID, e.ownerName); err != nil {
		t.Fatal(err)
	}
	names := func(query string) string {
		out := e.page(t, "/admin/repositories?q="+e.ownerName+"&"+query)
		var got []string
		for _, part := range strings.Split(out, `wrap-anywhere">`+e.ownerName+"/")[1:] {
			got = append(got, part[:3])
		}
		return strings.Join(got, " ")
	}
	for query, want := range map[string]string{
		"sort=name&dir=asc":                    "aaa bbb ccc",
		"sort=size&dir=desc":                   "aaa bbb ccc",
		"sort=size&dir=asc":                    "bbb aaa ccc",
		"sort=name&dir=asc&state=active":       "aaa ccc",
		"state=archived":                       "bbb",
		"state=deleted":                        "",
		"visibility=private":                   "aaa",
		"visibility=public&sort=name&dir=desc": "ccc bbb",
		"visibility=public&state=active":       "ccc",
		// Past the end answers with the last page.
		"sort=name&dir=asc&page=9": "aaa bbb ccc",
		"sort=name&dir=asc&page=0": "aaa bbb ccc",
	} {
		if got := names(query); got != want {
			t.Errorf("%s: got %q, want %q", query, got, want)
		}
	}
	mustContain(t, e.page(t, "/admin/repositories?q="+e.ownerName), "Not measured")
}

func TestAdminRepoActions_ReturnToTheList(t *testing.T) {
	e := newAdminListEnv(t)
	e.repo(t, "back", false)
	base := "/api/v1/repos/" + e.ownerName + "/back"
	list := "/admin/repositories?page=2&q=back&sort=name"
	for _, tc := range []struct {
		name, returnTo, want string
	}{
		{"list", list, list},
		{"elsewhere", "https://evil.example/admin/repositories", ""},
		{"scheme relative", "//evil.example/admin/repositories", ""},
		{"another page", "/admin/users", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := e.post(e.admin, base+"/archive", url.Values{"confirm_name": {"back"}, "return_to": {tc.returnTo}}, e.mode)
			got := rr.Header().Get("HX-Redirect")
			if tc.want != "" && got != tc.want {
				t.Errorf("archive went to %q (%d), want %q", got, rr.Code, tc.want)
			}
			if tc.want == "" && got != "/"+e.ownerName+"/back/settings" {
				t.Errorf("archive went to %q (%d), want the repository's settings", got, rr.Code)
			}
			e.post(e.admin, base+"/unarchive", url.Values{}, e.mode)
		})
	}
}

func TestAdminRepoRestore_RestoresTheChosenOne(t *testing.T) {
	testutil.Parallel(t)
	e := newAdminListEnv(t)
	// Only an organization's repositories can share a name once deleted.
	org := e.org(t)
	base := "/api/v1/repos/" + org.Name + "/twice"
	deleted := func() *model.Repository {
		repo, err := e.svc.Org.CreateRepo(t.Context(), org.ID, e.ownerID, "twice", "", false, service.RepoInitOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if rr := e.post(e.owner, base+"/delete", url.Values{"confirm_name": {"twice"}, "password": {adminPassword}}); rr.Code != http.StatusNoContent {
			t.Fatalf("delete: %d %s", rr.Code, rr.Body)
		}
		return repo
	}
	first := deleted()
	// The trash directory is named after the second it was deleted in.
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)))
	second := deleted()

	out := e.page(t, "/admin/repositories?state=deleted&q="+org.Name)
	id := func(n int64) string { return `"repo_id":"` + strconv.FormatInt(n, 10) + `"` }
	mustContain(t, out, id(first.ID), id(second.ID), " by @"+e.ownerName)

	// Without admin mode.
	rr := e.post(e.admin, base+"/restore",
		url.Values{"repo_id": {strconv.FormatInt(first.ID, 10)}, "return_to": {"/admin/repositories?state=deleted"}})
	if got := rr.Header().Get("HX-Redirect"); got != "/admin/repositories?state=deleted" {
		t.Fatalf("restore went to %q (%d %s)", got, rr.Code, rr.Body)
	}
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM repositories WHERE id = $1 AND deleted_at IS NULL`, first.ID); n != 1 {
		t.Error("the chosen repository is still deleted")
	}
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM repositories WHERE id = $1 AND deleted_at IS NOT NULL`, second.ID); n != 1 {
		t.Error("the other repository came back")
	}
}

func TestAdminRepoRestore_RefusesAnIDOfAnotherRepository(t *testing.T) {
	e := newAdminListEnv(t)
	other := e.repo(t, "other", false)
	e.repo(t, "named", false)
	for _, name := range []string{"other", "named"} {
		e.post(e.owner, "/api/v1/repos/"+e.ownerName+"/"+name+"/delete", url.Values{"confirm_name": {name}, "password": {adminPassword}})
	}
	rr := e.post(e.admin, "/api/v1/repos/"+e.ownerName+"/named/restore", url.Values{"repo_id": {strconv.FormatInt(other.ID, 10)}})
	if rr.Code != http.StatusNotFound {
		t.Errorf("got %d, want 404", rr.Code)
	}
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM repositories WHERE id = $1 AND deleted_at IS NOT NULL`, other.ID); n != 1 {
		t.Error("restoring one name restored another repository")
	}
}

func TestPageAdminOrgs_ListsOwnersAndActions(t *testing.T) {
	e := newAdminListEnv(t)
	org := e.org(t)
	list := "/admin/organizations?q=" + org.Name
	api := "/api/v1/orgs/" + org.Name + "/delete"

	out := e.page(t, list)
	mustContain(t, out, org.Name, e.ownerName, "/api/v1/admin/orgs/"+org.Name+"/owners", "/admin/mode?next=%2Fadmin%2Forganizations%3F")
	mustNotContain(t, out, api, `href="/orgs/`+org.Name+`/settings"`)

	in := e.page(t, list, e.mode)
	mustContain(t, in, api, "It has no repositories.", `href="/orgs/`+org.Name+`/settings"`)

	repo := e.repo(t, "orgs-own", false)
	if _, err := e.db.Exec(`UPDATE repositories SET owner_id = NULL, org_id = $2, owner_name = $3 WHERE id = $1`, repo.ID, org.ID, org.Name); err != nil {
		t.Fatal(err)
	}
	live := e.page(t, list, e.mode)
	mustContain(t, live, "Delete or transfer its 1 repository first.")
	mustNotContain(t, live, api)

	if _, err := e.db.Exec(`UPDATE repositories SET deleted_at = NOW() WHERE id = $1`, repo.ID); err != nil {
		t.Fatal(err)
	}
	mustContain(t, e.page(t, list, e.mode), api, "Its 1 deleted repository can't be restored after this.")
}

func TestPageAdminOrgs_FindsOnesWithNoActiveOwner(t *testing.T) {
	e := newAdminListEnv(t)
	org := e.org(t)
	list := "/admin/organizations?owners=none&q=" + org.Name
	mustContain(t, e.page(t, list), "No organizations match.")
	if _, err := e.db.Exec(`UPDATE users SET suspended_at = NOW() WHERE id = $1`, e.ownerID); err != nil {
		t.Fatal(err)
	}
	mustContain(t, e.page(t, list), `href="/`+org.Name+`"`, "No active owner")

	rr := e.post(e.admin, "/api/v1/admin/orgs/"+org.Name+"/owners",
		url.Values{"username": {e.adminName}, "password": {adminPassword}, "return_to": {list}})
	if got := rr.Header().Get("HX-Redirect"); got != list {
		t.Fatalf("add owner went to %q (%d %s)", got, rr.Code, rr.Body)
	}
	mustContain(t, e.page(t, list), "No organizations match.")
}

func TestTransferRepo_OnlySuperadminsLearnAnAccountIsSuspended(t *testing.T) {
	e := newAdminListEnv(t)
	e.repo(t, "offer", false)
	suffix := testutil.UniqueSuffix(t) + "s"
	id := testutil.SeedUser(t, e.db, suffix)
	if _, err := e.db.Exec(`UPDATE users SET suspended_at = NOW() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	try := func(session, to string, cookies ...*http.Cookie) string {
		rr := e.post(session, "/api/v1/repos/"+e.ownerName+"/offer/transfer", url.Values{"new_owner": {to}, "password": {adminPassword}}, cookies...)
		return strconv.Itoa(rr.Code) + rr.Body.String()
	}
	suspended, unknown := try(e.owner, "testuser_"+suffix), try(e.owner, "nobody_"+suffix)
	if suspended != unknown || !strings.Contains(suspended, "can receive this repository") {
		t.Errorf("an owner can tell a suspended account from an unknown one:\n%s\n%s", suspended, unknown)
	}
	mustContain(t, try(e.admin, "testuser_"+suffix, e.mode), "That account is suspended.")
}

func TestPageAdminRepos_APrivateRepositorysOfferNeedsAdminMode(t *testing.T) {
	e := newAdminListEnv(t)
	recipient := "testuser_" + testutil.UniqueSuffix(t) + "r"
	recipientID := testutil.SeedUser(t, e.db, strings.TrimPrefix(recipient, "testuser_"))
	private, public := e.repo(t, "offer-private", true), e.repo(t, "offer-public", false)
	for _, repo := range []*model.Repository{private, public} {
		testutil.Exec(t, e.db, `INSERT INTO repo_transfers (repo_id, requester_id, recipient_id, expires_at) VALUES ($1, $2, $3, NOW() + INTERVAL '1 day')`, repo.ID, e.ownerID, recipientID)
	}
	list := "/admin/repositories?q=" + e.ownerName + "/offer-"
	offers := func(cookies ...*http.Cookie) int {
		return strings.Count(e.page(t, list, cookies...), "Transfer offered to @"+recipient)
	}
	if got := offers(); got != 1 {
		t.Errorf("outside admin mode: %d offers shown, want the public one", got)
	}
	if got := offers(e.mode); got != 2 {
		t.Errorf("in admin mode: %d offers shown, want 2", got)
	}
}

func TestPageAdminRepos_PagesKeepTheFilters(t *testing.T) {
	e := newAdminListEnv(t)
	testutil.Exec(t, e.db, `INSERT INTO repositories (owner_id, owner_name, name, description, private)
		SELECT $1, $2, 'r' || lpad(n::text, 2, '0'), '', n > 55 FROM generate_series(1, 60) n`, e.ownerID, e.ownerName)
	list := "/admin/repositories?q=" + e.ownerName + "&visibility=public&sort=name&dir=asc"
	name := func(n string) string { return `wrap-anywhere">` + e.ownerName + "/" + n + "<" }

	first := e.page(t, list)
	mustContain(t, first, name("r01"), name("r50"), "55 repositories", "page=2&q="+e.ownerName+"&sort=name&visibility=public")
	mustNotContain(t, first, name("r51"))
	second := e.page(t, list+"&page=2")
	mustContain(t, second, name("r51"), name("r55"))
	mustNotContain(t, second, name("r50"), name("r56"))
}

func TestAdminTransfer_ThroughTheRoute(t *testing.T) {
	e := newAdminListEnv(t)
	org := e.org(t)
	repo := e.repo(t, "moving", true)
	path := "/api/v1/repos/" + e.ownerName + "/moving/transfer"
	form := url.Values{"new_owner": {org.Name}, "password": {adminPassword}, "return_to": {"/admin/repositories?q=moving"}}

	if rr := e.post(e.admin, path, form); rr.Code == http.StatusNoContent || rr.Header().Get("HX-Redirect") != "" {
		t.Fatalf("outside admin mode: got %d", rr.Code)
	}
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM repositories WHERE id = $1 AND owner_id = $2`, repo.ID, e.ownerID); n != 1 {
		t.Fatal("the repository moved outside admin mode")
	}

	rr := e.post(e.admin, path, form, e.mode)
	if got := rr.Header().Get("HX-Redirect"); got != "/admin/repositories?q=moving" {
		t.Fatalf("transfer went to %q (%d %s)", got, rr.Code, rr.Body)
	}
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM repositories WHERE id = $1 AND org_id = $2`, repo.ID, org.ID); n != 1 {
		t.Error("the repository isn't in the organization")
	}
	if meta := e.auditMeta(t, e.adminID, model.AuditActionRepoTransfer, repo.ID); meta["from"] != e.ownerName+"/moving" {
		t.Errorf("metadata = %v, want the former path", meta)
	}
	e.waitForAdminModeStatus(t, path, rr.Code)
}

func TestAdminOrgDelete_ThroughTheRoute(t *testing.T) {
	e := newAdminListEnv(t)
	org := e.org(t)
	path := "/api/v1/orgs/" + org.Name + "/delete"
	form := url.Values{"confirm_name": {org.Name}, "password": {adminPassword}, "return_to": {"/admin/organizations"}}

	e.post(e.admin, path, form)
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM organizations WHERE id = $1`, org.ID); n != 1 {
		t.Fatal("deleted outside admin mode")
	}
	rr := e.post(e.admin, path, form, e.mode)
	if got := rr.Header().Get("HX-Redirect"); got != "/admin/organizations" {
		t.Fatalf("delete went to %q (%d %s)", got, rr.Code, rr.Body)
	}
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM organizations WHERE id = $1`, org.ID); n != 0 {
		t.Error("the organization is still there")
	}
	e.waitForAdminModeStatus(t, path, rr.Code)
}

func TestAdminModeAudit_RecordsARefusalShownInTheForm(t *testing.T) {
	e := newAdminListEnv(t)
	e.repo(t, "refusing", false)
	base := "/api/v1/repos/" + e.ownerName + "/refusing"
	for _, tc := range []struct {
		name, route string
		form        url.Values
		want        int
	}{
		{"unknown recipient", "/transfer", url.Values{"new_owner": {"nobody-at-all"}, "password": {adminPassword}}, http.StatusUnprocessableEntity},
		{"wrong name", "/archive", url.Values{"confirm_name": {"other"}}, http.StatusUnprocessableEntity},
		{"wrong password", "/delete", url.Values{"confirm_name": {"refusing"}, "password": {"wrong"}}, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if rr := e.post(e.admin, base+tc.route, tc.form, e.mode); rr.Code != http.StatusOK || rr.Header().Get("HX-Retarget") == "" {
				t.Fatalf("got %d %s, want the error in the form", rr.Code, rr.Body)
			}
			e.waitForAdminModeStatus(t, base+tc.route, tc.want)
		})
	}
}

func (e *adminListEnv) waitForAdminModeStatus(t *testing.T, path string, want int) {
	t.Helper()
	var got int
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if err := e.db.QueryRow(`SELECT (metadata->>'status')::int FROM audit_log
			WHERE actor_id = $1 AND action = 'admin.mode.action' AND metadata->>'path' = $2`, e.adminID, path).Scan(&got); err == nil {
			break
		}
	}
	if got != want {
		t.Errorf("admin.mode.action status for %s = %d, want %d", path, got, want)
	}
}
