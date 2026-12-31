package router_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var filesTabCount = regexp.MustCompile(`Files<span class="sr-only"> changed</span></span>\s*<span[^>]*>(\d+)`)

var fileSection = regexp.MustCompile(`<section id="diff-\d+"`)

// stalledClient stops reading at the first byte of the page.
type stalledClient struct {
	*httptest.ResponseRecorder
	writing chan<- struct{}
	resume  <-chan struct{}
}

func (c stalledClient) Write(b []byte) (int, error) {
	select {
	case c.writing <- struct{}{}:
	default:
	}
	<-c.resume
	return len(b), nil
}

func (c stalledClient) WriteString(s string) (int, error) { return c.Write([]byte(s)) }

func TestPagesOfALargeDiff(t *testing.T) {
	h, svc, db := newVerificationRouter(t, config.SMTPConfig{})
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	owner := "testuser_" + suffix
	ctx := context.Background()
	repo, err := svc.Repo.Create(ctx, ownerID, owner, "src", "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	var git *gogit.Repository
	keep := func(g *gogit.Repository, _, _ plumbing.Hash) error { git = g; return nil }
	view, author := service.FullView(repo), service.GitAuthor{Name: "Tester", Email: "tester@example.com"}
	main, err := svc.Code.CommitFile(ctx, view, "main", "a.txt", []byte("one\ntwo\nthree\n"), author, "Add a", keep)
	if err != nil {
		t.Fatal(err)
	}
	base := "/" + owner + "/src"
	open := func(branch string, lines int) (commit, pull string) {
		client := testutil.NewPushClient(t, git)
		files := map[string]string{"long.txt": strings.Repeat("x\n", lines), "small.txt": "s\n", "a.txt": "", "moved.txt": "one\ntwo\nthree\n"}
		head := client.Commit(main.New, files, "Add "+branch)
		if err := packfile.UpdateObjectStorage(git.Storer, bytes.NewReader(client.Pack())); err != nil {
			t.Fatal(err)
		}
		if err := git.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(branch), head)); err != nil {
			t.Fatal(err)
		}
		pr, err := svc.Pull.Create(ctx, owner, "src", ownerID, branch, "", branch, "main", false, nil)
		if err != nil {
			t.Fatal(err)
		}
		return head.String(), fmt.Sprintf("%s/pulls/%d", base, pr.Number)
	}
	get := func(path string) string {
		rr := serve(h, httptest.NewRequest(http.MethodGet, path, nil))
		if rr.Code != http.StatusOK {
			t.Errorf("%s: %d", path, rr.Code)
		}
		return rr.Body.String()
	}
	shownCommit, shownPull := open("shown", 25_000)
	hiddenCommit, hiddenPull := open("hidden", 100_001)

	for path, want := range map[string]string{
		base + "/commit/" + hiddenCommit:                    "This commit changes too much to show here",
		base + "/compare/main...hidden":                     "These branches differ too much to show the changes here",
		hiddenPull + "/files":                               "This pull request changes too much to show here",
		base + "/compare/main...shown":                      "moved.txt",
		"/api/v1/repos" + base + "/compare/main...hidden":   `"additions":100002`,
		"/api/v1/repos" + base + "/commits/" + hiddenCommit: `"additions":100002`,
	} {
		if body := get(path); !strings.Contains(body, want) {
			t.Errorf("%s is without %q", path, want)
		}
	}
	for _, pull := range []string{shownPull, hiddenPull} {
		for _, tab := range []string{"", "/commits", "/checks", "/files"} {
			if m := filesTabCount.FindStringSubmatch(get(pull + tab)); m == nil || m[1] != "3" {
				t.Errorf("%s: files tab shows %q, want 3", pull+tab, m)
			}
		}
	}
	if n := len(fileSection.FindAllString(get(shownPull+"/files"), -1)); n != 3 {
		t.Errorf("the files page has %d files, want 3", n)
	}

	resume := make(chan struct{})
	writing, finished := make(chan struct{}, 4), make(chan struct{})
	pages := []string{shownPull + "/files", base + "/commit/" + shownCommit}
	for _, path := range pages {
		go func() {
			h.ServeHTTP(stalledClient{httptest.NewRecorder(), writing, resume}, httptest.NewRequest(http.MethodGet, path, nil))
			finished <- struct{}{}
		}()
	}
	for range pages {
		<-writing
	}
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	rr := serve(h, httptest.NewRequest(http.MethodGet, shownPull+"/files", nil).WithContext(reqCtx))
	if !strings.Contains(rr.Body.String(), "long.txt") {
		t.Errorf("a page of a large diff waited for clients that don't read: %d", rr.Code)
	}
	close(resume)
	for range pages {
		<-finished
	}
}
