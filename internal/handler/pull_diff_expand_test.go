package handler_test

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var expandURL = regexp.MustCompile(`hx-get="(/fragments/[^"]*/expand\?[^"]*)"`)

func expandFile(edit map[int]string) []byte {
	var b strings.Builder
	for n := 1; n <= 60; n++ {
		if s, ok := edit[n]; ok {
			b.WriteString(s)
		} else {
			fmt.Fprintf(&b, "line %d", n)
		}
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// seedExpandPull opens feature → main on a 60-line app.txt whose line 30 feature edits, so the diff hides lines 1-26
// and 34-60.
func seedExpandPull(t *testing.T, private bool) (http.Handler, seededRepo, *service.CodeService) {
	t.Helper()
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	r := seedOwnedRepo(t, db, private)
	if _, err := gogit.PlainInit(filepath.Join(reposRoot, r.owner.name, r.name+".git"), true); err != nil {
		t.Fatalf("init bare repo: %v", err)
	}
	code := service.NewCodeService(config.GitConfig{ReposRoot: reposRoot})
	if _, err := code.CommitFile(context.Background(), r.owner.name, r.name, "main", "app.txt", expandFile(nil), raceAuthor, "Add app.txt"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if err := code.CreateBranch(context.Background(), r.owner.name, r.name, "feature", "main"); err != nil {
		t.Fatalf("create feature: %v", err)
	}
	if _, err := code.CommitFile(context.Background(), r.owner.name, r.name, "feature", "app.txt", expandFile(map[int]string{30: "edited"}), raceAuthor, "Edit"); err != nil {
		t.Fatalf("commit on feature: %v", err)
	}
	seedOpenPull(t, db, r)
	return newAPIRouterAt(t, db, reposRoot), r, code
}

// pageExpandURLs are the unified diff's expand URLs on the files page, by dir.
func pageExpandURLs(t *testing.T, h http.Handler, r seededRepo) map[string]string {
	t.Helper()
	rr := requestAPI(h, http.MethodGet, r.path+"/pulls/1/files", r.owner.token)
	if rr.Code != http.StatusOK {
		t.Fatalf("files page: %d", rr.Code)
	}
	urls := map[string]string{}
	for _, m := range expandURL.FindAllStringSubmatch(rr.Body.String(), -1) {
		u := html.UnescapeString(m[1])
		q, _ := url.ParseQuery(u[strings.Index(u, "?")+1:])
		if q.Get("layout") == "unified" {
			urls[q.Get("dir")+":"+q.Get("from")] = u
		}
	}
	return urls
}

func TestPullDiffExpand_RevealsHiddenLinesFromTheFilesPage(t *testing.T) {
	h, r, _ := seedExpandPull(t, false)
	urls := pageExpandURLs(t, h, r)
	up, down := urls["up:1"], urls["down:34"]
	if up == "" || down == "" {
		t.Fatalf("files page expand URLs = %v, want up from line 1 and down from line 34", urls)
	}

	rr := requestAPI(h, http.MethodGet, up, r.owner.token)
	if rr.Code != http.StatusOK {
		t.Fatalf("expand up: %d %s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	rest, first, last := strings.Index(body, "diff-expander"), strings.Index(body, "line 7"), strings.Index(body, "line 26")
	if rest < 0 || first < rest || last < first || strings.Contains(body, "line 6<") || strings.Contains(body, "line 27") {
		t.Errorf("expand up: want lines 7-26 below the rest of the gap:\n%s", body)
	}
	if !strings.Contains(body, "Show 6 hidden lines") {
		t.Errorf("expand up: the 6 lines left want one Show button:\n%s", body)
	}
	if strings.Contains(body, `<tr class="diff-line diff-expanded focus-visible`) {
		t.Errorf("expand up: a partial expansion keeps focus on the remaining row, not a line:\n%s", body)
	}

	restURL := expandURL.FindStringSubmatch(body)
	if restURL == nil {
		t.Fatalf("expand up: no URL on the remaining row:\n%s", body)
	}
	rr = requestAPI(h, http.MethodGet, html.UnescapeString(restURL[1]), r.owner.token)
	body = rr.Body.String()
	if rr.Code != http.StatusOK || strings.Contains(body, "diff-expander") || strings.Count(body, "data-focus-key") != 1 ||
		strings.Index(body, "data-focus-key") > strings.Index(body, "line 1<") {
		t.Errorf("expanding the rest: want lines 1-6 with the focus key on the first, got %d:\n%s", rr.Code, body)
	}

	rr = requestAPI(h, http.MethodGet, down, r.owner.token)
	body = rr.Body.String()
	if rr.Code != http.StatusOK || !strings.Contains(body, "line 34") || !strings.Contains(body, "line 53") || strings.Contains(body, "line 54") {
		t.Errorf("expand down: want lines 34-53, got %d:\n%s", rr.Code, body)
	}
	if strings.Index(body, "diff-expander") < strings.Index(body, "line 53") {
		t.Errorf("expand down: want the rest of the gap below the lines:\n%s", body)
	}
}

func TestPullDiffExpand_ShowAllRevealsAGapOverOneStep(t *testing.T) {
	h, r, _ := seedExpandPull(t, false)
	all := pageExpandURLs(t, h, r)["all:1"]
	if all == "" {
		t.Fatal("the 26-line gap from line 1 has no Show all button")
	}
	body := requestAPI(h, http.MethodGet, all, r.owner.token).Body.String()
	if strings.Contains(body, "diff-expander") || !strings.Contains(body, "line 1<") || !strings.Contains(body, "line 26") || strings.Contains(body, "line 27") {
		t.Errorf("Show all: want lines 1-26 and no row left:\n%s", body)
	}
}

func TestPullDiffExpand_UpDropsTheHeaderNamingAStartLineNowOnScreen(t *testing.T) {
	h, r, _ := seedExpandPull(t, false)
	urls := pageExpandURLs(t, h, r)
	page := requestAPI(h, http.MethodGet, r.path+"/pulls/1/files", r.owner.token).Body.String()
	if !strings.Contains(page, `>@@ -27,7 +27,7 @@</span>`) {
		t.Fatalf("the row above the hunk should show its header before any expansion:\n%s", page)
	}

	body := requestAPI(h, http.MethodGet, urls["up:1"], r.owner.token).Body.String()
	if strings.Contains(body, "@@ -27,7 +27,7 @@</span>") {
		t.Errorf("expand up: the remaining row still names the hunk's start line:\n%s", body)
	}
	restURL := expandURL.FindStringSubmatch(body)
	if restURL == nil || !strings.Contains(html.UnescapeString(restURL[1]), "detached=1") {
		t.Fatalf("expand up: the remaining row's URL should carry detached=1:\n%s", body)
	}

	down := requestAPI(h, http.MethodGet, urls["down:34"], r.owner.token).Body.String()
	if strings.Contains(down, "detached=1") {
		t.Errorf("expand down: the row after the revealed lines is still next to nothing above it, got detached:\n%s", down)
	}
}

func TestPullDiffExpand_RemainderButtonKeepsTheClickedFocusKey(t *testing.T) {
	h, r, _ := seedExpandPull(t, false)
	page := requestAPI(h, http.MethodGet, r.path+"/pulls/1/files", r.owner.token).Body.String()
	keyOf := regexp.MustCompile(`(?s)<button[^>]*hx-get="([^"]*dir=up[^"]*from=1[^"]*|[^"]*from=1[^"]*dir=up[^"]*)"[^>]*data-focus-key="([^"]*)"`)
	m := keyOf.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no up button for the gap from line 1 on the files page:\n%s", page)
	}
	clicked := html.UnescapeString(m[2])

	// 26 hidden lines: Up reveals 20 and leaves 6, which the row offers as one "Show 6 hidden lines" button.
	body := requestAPI(h, http.MethodGet, html.UnescapeString(m[1]), r.owner.token).Body.String()

	if !strings.Contains(body, "Show 6 hidden lines") || !strings.Contains(body, `data-focus-key="`+html.EscapeString(clicked)+`"`) {
		t.Errorf("the remaining button should carry the clicked key %q so focus stays on it:\n%s", clicked, body)
	}
	rest := html.UnescapeString(expandURL.FindStringSubmatch(body)[1])
	full := requestAPI(h, http.MethodGet, rest, r.owner.token).Body.String()
	if !strings.Contains(full, `data-focus-key="`+html.EscapeString(clicked)+`"`) {
		t.Errorf("expanding the remainder should put the same key on the first revealed row:\n%s", full)
	}
}

func TestPullDiffExpand_RefusesStaleUnreadableAndBadRequests(t *testing.T) {
	h, r, code := seedExpandPull(t, true)
	up := pageExpandURLs(t, h, r)["up:1"]
	if up == "" {
		t.Fatal("no expand URL on the files page")
	}

	stranger := seedSignedInUser(t, testutil.OpenTestDB(t))
	if rr := requestAPI(h, http.MethodGet, up, stranger.token); rr.Code != http.StatusNotFound {
		t.Errorf("a private repo the user can't read: want 404, got %d", rr.Code)
	}
	if rr := getAnonymous(h, up); rr.Code != http.StatusNotFound {
		t.Errorf("anonymous on a private repo: want 404, got %d", rr.Code)
	}

	for name, mod := range map[string]func(url.Values){
		"bad dir":        func(q url.Values) { q.Set("dir", "sideways") },
		"bad layout":     func(q url.Values) { q.Set("layout", "grid") },
		"bad blob":       func(q url.Values) { q.Set("blob", "nope") },
		"inverted range": func(q url.Values) { q.Set("from", "9"); q.Set("to", "3") },
		"past the end":   func(q url.Values) { q.Set("to", "99") },
	} {
		u, _ := url.Parse(up)
		q := u.Query()
		mod(q)
		u.RawQuery = q.Encode()
		if rr := requestAPI(h, http.MethodGet, u.String(), r.owner.token); rr.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d %s", name, rr.Code, rr.Body.String())
		}
	}

	if _, err := code.CommitFile(context.Background(), r.owner.name, r.name, "feature", "app.txt", expandFile(map[int]string{30: "edited", 31: "again"}), raceAuthor, "Edit again"); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if rr := requestAPI(h, http.MethodGet, up, r.owner.token); rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "Reload") {
		t.Errorf("after the branch moved: want 409 asking to reload, got %d %s", rr.Code, rr.Body.String())
	}
}
