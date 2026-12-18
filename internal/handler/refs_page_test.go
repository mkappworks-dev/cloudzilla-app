package handler_test

// Integration tests: the branches list on the refs page. All tests require TEST_DATABASE_DSN and skip otherwise.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// seedBranchRepo is seedCodeRepoWith plus feat-00..feat-24 at main, 27 branches with main and feature/x.
func seedBranchRepo(t *testing.T) (http.Handler, seededRepo) {
	t.Helper()
	h, r, code, _ := seedCodeRepoWith(t)
	for i := range 25 {
		if err := code.CreateBranch(context.Background(), r.owner.name, r.name, fmt.Sprintf("feat-%02d", i), "main"); err != nil {
			t.Fatalf("create feat-%02d: %v", i, err)
		}
	}
	return h, r
}

func asOwner(h http.Handler, r seededRepo, req *http.Request) *httptest.ResponseRecorder {
	if strings.HasPrefix(req.URL.Path, "/api/") {
		req.Header.Set("Authorization", "Bearer "+r.owner.token)
	} else {
		req.AddCookie(&http.Cookie{Name: testCookieName, Value: r.owner.token})
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func branchRowNames(body string) []string {
	var names []string
	for _, chunk := range strings.Split(body, "data-row")[1:] {
		start := strings.Index(chunk, `font-mono text-sm text-foreground hover:underline truncate">`)
		if start < 0 {
			continue
		}
		rest := chunk[start+len(`font-mono text-sm text-foreground hover:underline truncate">`):]
		names = append(names, rest[:strings.Index(rest, "<")])
	}
	return names
}

func TestRefsPage_PagesSearchesAndSorts(t *testing.T) {
	h, r := seedBranchRepo(t)
	tests := []struct {
		query      string
		rows       int
		first      string
		wantInHTML string
	}{
		{"", 20, "main", "Page 1 of 2"},
		{"?page=2", 7, "", "Page 2 of 2"},
		{"?page=99", 7, "", "Page 2 of 2"},
		{"?q=FEAT-1", 10, "feat-10", "10 branches"},
		{"?sort=name", 20, "main", `href="` + r.path + `/refs?page=2&amp;sort=name"`},
		{"?q=nothing", 0, "", "No branches match &ldquo;nothing&rdquo;."},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			rr := getAnonymous(h, r.path+"/refs"+tt.query)
			if rr.Code != http.StatusOK {
				t.Fatalf("want 200, got %d", rr.Code)
			}
			body := rr.Body.String()
			names := branchRowNames(body)
			if len(names) != tt.rows {
				t.Errorf("%d rows, want %d: %v", len(names), tt.rows, names)
			}
			if tt.first != "" && (len(names) == 0 || names[0] != tt.first) {
				t.Errorf("first row %v, want %s", names, tt.first)
			}
			if !strings.Contains(body, tt.wantInHTML) {
				t.Errorf("page lacks %q", tt.wantInHTML)
			}
		})
	}
	rr := getAnonymous(h, r.path+"/refs?sort=name")
	if names := branchRowNames(rr.Body.String()); len(names) < 3 || names[1] != "feat-00" || names[2] != "feat-01" {
		t.Errorf("sort=name rows start %v, want main, feat-00, feat-01", names)
	}
}

func TestRefsPage_RowsShowTheTipAndDivergence(t *testing.T) {
	h, r, code, _ := seedCodeRepoWith(t)
	if _, err := code.CommitFile(context.Background(), r.owner.name, r.name, "feature/x", "f.txt", []byte("f\n"), raceAuthor, "Feature work"); err != nil {
		t.Fatal(err)
	}
	body := getAnonymous(h, r.path+"/refs").Body.String()
	for _, want := range []string{"Default branch", "Feature work", raceAuthor.Name, `tabular-nums">1</span> <span class="text-muted-foreground">ahead`} {
		if !strings.Contains(body, want) {
			t.Errorf("refs page lacks %q", want)
		}
	}
}

func TestRefsPage_ReaderSeesNoWriteControls(t *testing.T) {
	h, r := seedBranchRepo(t)
	body := getAnonymous(h, r.path+"/refs").Body.String()
	for _, bad := range []string{"Delete branch", "new-branch-dialog", "New branch", "new-tag-dialog", "New tag", "Delete tag"} {
		if strings.Contains(body, bad) {
			t.Errorf("reader's refs page has %q", bad)
		}
	}
	owner := asOwner(h, r, httptest.NewRequest(http.MethodGet, r.path+"/refs", nil)).Body.String()
	for _, want := range []string{"new-branch-dialog", "new-tag-dialog", "A branch, tag or full commit SHA."} {
		if !strings.Contains(owner, want) {
			t.Errorf("owner's refs page lacks %q", want)
		}
	}
}

func TestDeleteBranch_KeepsTheSearchAndPage(t *testing.T) {
	h, r := seedBranchRepo(t)
	del := func(name, page string) string {
		req := httptest.NewRequest(http.MethodDelete, "/api/repos"+r.path+"/branches?"+url.Values{"name": {name}, "q": {"feat-"}, "sort": {"name"}, "page": {page}}.Encode(), nil)
		req.Header.Set("HX-Request", "true")
		rr := asOwner(h, r, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("delete %s: want 200, got %d %s", name, rr.Code, rr.Body.String())
		}
		return rr.Body.String()
	}
	// 25 feat branches: page 2 holds feat-20..feat-24.
	body := del("feat-00", "2")
	if names := branchRowNames(body); len(names) != 4 || names[0] != "feat-21" {
		t.Errorf("after deleting feat-00 on page 2: rows %v, want feat-21..feat-24", names)
	}
	if !strings.Contains(body, `value="feat-"`) || !strings.Contains(body, "Page 2 of 2") {
		t.Error("the re-rendered list lost the search or page")
	}
	for _, name := range []string{"feat-21", "feat-22", "feat-23"} {
		del(name, "2")
	}
	body = del("feat-24", "2")
	if names := branchRowNames(body); len(names) != 20 || !strings.Contains(body, `value="feat-"`) || strings.Contains(body, "Page 2") {
		t.Errorf("deleting the last row of page 2 shows %d rows; want page 1 of the same search", len(names))
	}
}

func TestCreateRefs_RefusalShowsInTheDialog(t *testing.T) {
	h, r := seedBranchRepo(t)
	for _, tc := range []struct{ path, slot string }{
		{"/branches", "#new-branch-error"},
		{"/tags", "#new-tag-error"},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/repos"+r.path+tc.path, strings.NewReader(url.Values{"name": {"bad..name"}, "from": {"main"}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		rr := asOwner(h, r, req)
		if rr.Code != http.StatusOK || rr.Header().Get("HX-Retarget") != tc.slot || !strings.Contains(rr.Body.String(), `role="alert"`) {
			t.Errorf("%s: want 200 retargeted to %s, got %d %q %s", tc.path, tc.slot, rr.Code, rr.Header().Get("HX-Retarget"), rr.Body.String())
		}
	}

	req := httptest.NewRequest(http.MethodPost, "/api/repos"+r.path+"/branches", strings.NewReader(url.Values{"name": {"feat-new"}, "from": {"main"}, "q": {"feat-n"}, "page": {"1"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	rr := asOwner(h, r, req)
	if names := branchRowNames(rr.Body.String()); rr.Code != http.StatusOK || len(names) != 1 || names[0] != "feat-new" {
		t.Errorf("create with q=feat-n: %d rows %v", rr.Code, names)
	}
}
