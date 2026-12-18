package handler_test

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/mkappworks-dev/cloudzilla-app/internal/handler"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// testUpload is one file of an Upload files form: its part's file name, the file_path sent with it ("" for none) and
// its bytes.
type testUpload struct {
	name, path string
	data       []byte
}

func upFile(name, path, data string) testUpload { return testUpload{name, path, []byte(data)} }

// uploadBody encodes the Upload files form as upload-files.js sends it: lead (in order), the fields, a file_path for
// each file that has one, then the files.
func uploadBody(t *testing.T, lead [][2]string, fields url.Values, files ...testUpload) (contentType string, body []byte) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	write := func(name, value string) {
		if err := mw.WriteField(name, value); err != nil {
			t.Fatalf("write field %s: %v", name, err)
		}
	}
	for _, f := range lead {
		write(f[0], f[1])
	}
	for name, values := range fields {
		for _, v := range values {
			write(name, v)
		}
	}
	for _, f := range files {
		if f.path != "" {
			write("file_path", f.path)
		}
	}
	for _, f := range files {
		fw, err := mw.CreateFormFile("file", f.name)
		if err != nil {
			t.Fatalf("create file part: %v", err)
		}
		if _, err := fw.Write(f.data); err != nil {
			t.Fatalf("write file part: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart body: %v", err)
	}
	return mw.FormDataContentType(), b.Bytes()
}

// postFiles posts the Upload files form with a Bearer token.
func postFiles(t *testing.T, h http.Handler, token, path string, fields url.Values, files ...testUpload) *httptest.ResponseRecorder {
	t.Helper()
	contentType, body := uploadBody(t, nil, fields, files...)
	return postMultipart(h, token, path, contentType, body)
}

func postMultipart(h http.Handler, token, path, contentType string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+token)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

// postBrowserFiles posts the form as a signed-in browser does: session and CSRF cookies, the token as the first part
// and no X-CSRF-Token header. It reports how many body bytes were read.
func postBrowserFiles(t *testing.T, api http.Handler, r raceRepo, files ...testUpload) (*httptest.ResponseRecorder, int) {
	t.Helper()
	const csrfToken = "browser-csrf-token"
	contentType, form := uploadBody(t, [][2]string{{"csrf_token", csrfToken}}, nil, files...)
	body := &countingReader{r: bytes.NewReader(form)}
	req := httptest.NewRequest(http.MethodPost, r.path+"/upload/main", body)
	req.Header.Set("Content-Type", contentType)
	req.AddCookie(&http.Cookie{Name: testCookieName, Value: r.owner.token})
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: csrfToken})
	rr := httptest.NewRecorder()
	api.ServeHTTP(rr, req)
	return rr, body.n
}

func mainCommit(t *testing.T, r raceRepo) *object.Commit {
	t.Helper()
	c, err := r.git.CommitObject(branchHash(t, r.git, "main"))
	if err != nil {
		t.Fatalf("load main: %v", err)
	}
	return c
}

func wantFiles(t *testing.T, c *object.Commit, files map[string]string) {
	t.Helper()
	for path, want := range files {
		f, err := c.File(path)
		if err != nil {
			t.Errorf("find %s: %v", path, err)
			continue
		}
		if got, err := f.Contents(); err != nil || got != want {
			t.Errorf("%s = %q (%v), want %q", path, got, err, want)
		}
	}
}

func TestSubmitUpload_CommitsEveryFileAsOneCommit(t *testing.T) {
	r := seedEditRepo(t)
	before := branchHash(t, r.git, "main")

	rr := postFiles(t, r.api, r.owner.token, r.path+"/upload/main", url.Values{"path": {"docs/"}},
		upFile("a.txt", "a.txt", "a\n"), upFile("b.txt", "img/b.txt", "b\n"), upFile("c.txt", "img/sub/c.txt", "c\r\n"))

	if want := r.path + "/tree/main/docs"; rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != want {
		t.Fatalf("want 303 to %s, got %d %q: %.300s", want, rr.Code, rr.Header().Get("Location"), rr.Body.String())
	}
	tip := mainCommit(t, r.raceRepo)
	if len(tip.ParentHashes) != 1 || tip.ParentHashes[0] != before {
		t.Errorf("parents = %v, want just %s", tip.ParentHashes, before)
	}
	if tip.Message != "Add 3 files" {
		t.Errorf("message = %q, want Add 3 files", tip.Message)
	}
	wantFiles(t, tip, map[string]string{"docs/a.txt": "a\n", "docs/img/b.txt": "b\n", "docs/img/sub/c.txt": "c\r\n", "docs/guide.md": "guide\n"})
	r.waitForPushEvents(t, 1)
}

func TestSubmitUpload_OneFileRedirectsToItsBlob(t *testing.T) {
	r := seedEditRepo(t)

	rr := postFiles(t, r.api, r.owner.token, r.path+"/upload/main", url.Values{"path": {"notes"}}, upFile("upload.bin", "", "x\n"))

	if want := r.path + "/blob/main/notes/upload.bin"; rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != want {
		t.Fatalf("want 303 to %s, got %d %q: %.300s", want, rr.Code, rr.Header().Get("Location"), rr.Body.String())
	}
	if msg := mainCommit(t, r.raceRepo).Message; msg != "Add upload.bin" {
		t.Errorf("message = %q, want Add upload.bin", msg)
	}
}

func TestSubmitUpload_FolderRule(t *testing.T) {
	tests := []struct{ name, folder, filePath, want string }{
		{"existing folder", "docs/", "", "docs/upload.bin"},
		{"new folder", "notes/2026", "", "notes/2026/upload.bin"},
		{"root as a slash", "/", "", "upload.bin"},
		{"blank root", "  ", "", "upload.bin"},
		{"relative path from a chosen folder", "docs", "img/upload.bin", "docs/img/upload.bin"},
		{"relative path at the root", "", "img/upload.bin", "img/upload.bin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := seedEditRepo(t)

			rr := postFiles(t, r.api, r.owner.token, r.path+"/upload/main", url.Values{"path": {tt.folder}, "message": {"Upload it"}},
				upFile("upload.bin", tt.filePath, "uploaded\r\n"))

			if want := r.path + "/blob/main/" + tt.want; rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != want {
				t.Fatalf("want 303 to %s, got %d %q: %.300s", want, rr.Code, rr.Header().Get("Location"), rr.Body.String())
			}
			tip := mainCommit(t, r.raceRepo)
			if tip.Message != "Upload it" {
				t.Errorf("message = %q, want Upload it", tip.Message)
			}
			wantFiles(t, tip, map[string]string{tt.want: "uploaded\r\n", "docs/guide.md": "guide\n"})
		})
	}
}

func TestSubmitUpload_ReadsFieldsAfterTheFiles(t *testing.T) {
	r := seedEditRepo(t)
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	fw, _ := mw.CreateFormFile("file", "late.txt")
	_, _ = fw.Write([]byte("late\n"))
	_, _ = mw.CreateFormFile("file", "")
	_ = mw.WriteField("message", "Fields last")
	_ = mw.WriteField("target", "direct")
	_ = mw.Close()

	rr := postMultipart(r.api, r.owner.token, r.path+"/upload/main", mw.FormDataContentType(), b.Bytes())

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("want 303, got %d: %.300s", rr.Code, rr.Body.String())
	}
	tip := mainCommit(t, r.raceRepo)
	if tip.Message != "Fields last" {
		t.Errorf("message = %q, want Fields last", tip.Message)
	}
	wantFiles(t, tip, map[string]string{"late.txt": "late\n"})
}

func TestSubmitUpload_RefusesTheWholeBatch(t *testing.T) {
	over := testUpload{name: "big.bin", data: bytes.Repeat([]byte("a"), 25<<20+1)}
	many := make([]testUpload, 101)
	for i := range many {
		many[i] = upFile(fmt.Sprintf("f%d.txt", i), "", "x")
	}
	tests := []struct {
		name   string
		folder string
		files  []testUpload
		status int
		want   []string
	}{
		{"a file listed twice", "docs", []testUpload{upFile("x.txt", "x.txt", "1"), upFile("x.txt", "x.txt", "2")}, http.StatusUnprocessableEntity,
			[]string{"docs/x.txt is listed twice"}},
		{"a file and a folder", "", []testUpload{upFile("a", "a", "1"), upFile("b", "a/b", "2")}, http.StatusUnprocessableEntity,
			[]string{"a is both a file and a folder in this upload"}},
		{"a .git path", "", []testUpload{upFile("ok.txt", "ok.txt", "1"), upFile("x", ".git/hooks/x", "2")}, http.StatusUnprocessableEntity,
			[]string{".git/hooks/x &#34;.git&#34; is reserved for Git&#39;s own data"}},
		{"a climbing path", "docs", []testUpload{upFile("x", "../x", "1")}, http.StatusUnprocessableEntity,
			[]string{"../x isn&#39;t a valid path"}},
		{"a .git folder", ".git/hooks", []testUpload{upFile("x", "", "1")}, http.StatusUnprocessableEntity,
			[]string{".git/hooks &#34;.git&#34; is reserved"}},
		{"a folder over a file", "a.txt", []testUpload{upFile("x", "", "1")}, http.StatusUnprocessableEntity,
			[]string{"1 file wasn’t added", "a.txt is a file on this branch"}},
		{"a file over the cap", "docs", []testUpload{upFile("ok.txt", "", "1"), over}, http.StatusRequestEntityTooLarge,
			[]string{"docs/big.bin is larger than 25 MB"}},
		{"more than 100 files", "", many, http.StatusRequestEntityTooLarge, []string{"more than 100 files were chosen"}},
		{"identical contents", "", []testUpload{upFile("a.txt", "", "one\ntwo\n")}, http.StatusUnprocessableEntity,
			[]string{"Nothing to commit: every file is the same as on main."}},
		{"no files", "docs", nil, http.StatusBadRequest, []string{"Choose at least one file to upload."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := testutil.OpenTestDB(t)
			reposRoot := t.TempDir()
			api := newAPIRouterAt(t, db, reposRoot)
			r := seedRaceRepo(t, db, reposRoot)
			before := allRefs(t, r)

			rr := postFiles(t, api, r.owner.token, r.path+"/upload/main", url.Values{"path": {tt.folder}, "message": {"my commit note"}}, tt.files...)

			body := rr.Body.String()
			if rr.Code != tt.status {
				t.Fatalf("want %d, got %d: %.500s", tt.status, rr.Code, body)
			}
			for _, want := range append([]string{`role="alert"`, `value="` + tt.folder + `"`}, tt.want...) {
				if !strings.Contains(body, want) {
					t.Errorf("body lacks %q", want)
				}
			}
			if tt.status != http.StatusRequestEntityTooLarge && !strings.Contains(body, `value="my commit note"`) {
				t.Error("body lacks the commit message")
			}
			if len(tt.files) > 0 && tt.status != http.StatusRequestEntityTooLarge && !strings.Contains(body, "Choose these again: ") {
				t.Error("body doesn't ask for the files again")
			}
			after := allRefs(t, r)
			for name, ref := range before {
				if after[name] != ref {
					t.Errorf("%s = %s, want %s", name, after[name], ref)
				}
			}
		})
	}
}

func TestSubmitUpload_NamesEveryCollisionWithTheBranch(t *testing.T) {
	r := seedEditRepo(t)
	tip := branchHash(t, r.git, "main")

	rr := postFiles(t, r.api, r.owner.token, r.path+"/upload/main", nil,
		upFile("g", "docs", "1"), upFile("ok.txt", "ok.txt", "2"), upFile("y", "crlf.txt/y", "3"))

	body := rr.Body.String()
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d: %.300s", rr.Code, body)
	}
	for _, want := range []string{"2 files weren’t added, so nothing was committed.", "docs is a folder on this branch", "crlf.txt is a file on this branch"} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q", want)
		}
	}
	if got := branchHash(t, r.git, "main"); got != tip {
		t.Errorf("main = %s, want %s", got, tip)
	}
}

func TestSubmitUpload_RefusesUnpairedPaths(t *testing.T) {
	r := seedEditRepo(t)
	tip := branchHash(t, r.git, "main")

	rr := postFiles(t, r.api, r.owner.token, r.path+"/upload/main", nil, upFile("a.txt", "x/a.txt", "a"), upFile("b.txt", "", "b"))

	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "didn&#39;t name a path for each file") {
		t.Errorf("want 400 naming the pairing, got %d: %.300s", rr.Code, rr.Body.String())
	}
	if got := branchHash(t, r.git, "main"); got != tip {
		t.Errorf("main = %s, want %s", got, tip)
	}
}

func TestSubmitUpload_BlockedSecretStopsTheBatch(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)

	rr := postFiles(t, e.h, e.r.owner.token, e.r.path+"/upload/main", url.Values{"path": {"config"}},
		upFile("readme.txt", "", "hello\n"), upFile("deploy.env", "", keyLine), upFile("prod.env", "", "x\n"+keyLine))

	body := rr.Body.String()
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("want 422, got %d: %.300s", rr.Code, body)
	}
	for _, want := range []string{
		"2 files weren’t added, so nothing was committed.",
		"config/deploy.env holds a secret: AWS access key ID on line 1",
		"config/prod.env holds a secret: AWS access key ID on line 2",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q", want)
		}
	}
	// One key is one alert, seen in both files.
	if n := strings.Count(body, `href="`+e.r.path+`/security/secrets/1"`); n != 2 {
		t.Errorf("links to alert 1 = %d, want 2", n)
	}
	if strings.Contains(body, "config/readme.txt holds") {
		t.Error("the clean file is listed as blocked")
	}
	if branchHash(t, e.r.git, "main") != e.r.mainTip {
		t.Error("main moved")
	}
}

func TestSubmitUpload_NewBranchChoice(t *testing.T) {
	r := seedEditRepo(t)
	tip := branchHash(t, r.git, "main")

	rr := postFiles(t, r.api, r.owner.token, r.path+"/upload/main",
		url.Values{"path": {"docs"}, "target": {"branch"}, "new_branch": {"alice-uploads"}},
		upFile("a.txt", "", "a\n"), upFile("b.txt", "", "b\n"))

	if want := "/" + r.owner.name + "/" + r.name + "/pulls/new?base=main&head=alice-uploads"; rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != want {
		t.Fatalf("want 303 to %s, got %d %q: %.300s", want, rr.Code, rr.Header().Get("Location"), rr.Body.String())
	}
	if got := branchHash(t, r.git, "main"); got != tip {
		t.Errorf("main = %s, want it left at %s", got, tip)
	}
	c, err := r.git.CommitObject(branchHash(t, r.git, "alice-uploads"))
	if err != nil {
		t.Fatalf("load alice-uploads: %v", err)
	}
	if len(c.ParentHashes) != 1 || c.ParentHashes[0] != tip {
		t.Errorf("parents = %v, want just main's tip %s", c.ParentHashes, tip)
	}
	wantFiles(t, c, map[string]string{"docs/a.txt": "a\n", "docs/b.txt": "b\n"})
}

func TestSubmitUpload_ProtectedBranch(t *testing.T) {
	r := seedEditRepo(t)
	r.requirePullRequest(t, "main")
	tip := branchHash(t, r.git, "main")

	page := send(t, r.api, http.MethodGet, r.owner.token, r.path+"/upload/main", nil, false).Body.String()
	if !strings.Contains(page, `x-data="uploadFiles({ target: &#39;branch&#39;`) {
		t.Error("the page doesn't preselect the new branch on a protected branch")
	}

	rr := postFiles(t, r.api, r.owner.token, r.path+"/upload/main", url.Values{"target": {"direct"}}, upFile("a.txt", "", "a\n"))
	if rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), "pull request") {
		t.Fatalf("direct: want 422 naming the rule, got %d: %.300s", rr.Code, rr.Body.String())
	}
	if got := branchHash(t, r.git, "main"); got != tip {
		t.Errorf("main = %s, want it left at %s", got, tip)
	}

	rr = postFiles(t, r.api, r.owner.token, r.path+"/upload/main",
		url.Values{"target": {"branch"}, "new_branch": {"proposal"}}, upFile("a.txt", "", "a\n"))
	if rr.Code != http.StatusSeeOther || !strings.Contains(rr.Header().Get("Location"), "head=proposal") {
		t.Errorf("branch: want 303 to the pull request form, got %d %q", rr.Code, rr.Header().Get("Location"))
	}
}

func TestSubmitUpload_BrowserSessionPassesTheFormCaps(t *testing.T) {
	r := seedEditRepo(t)
	big := bytes.Repeat([]byte("a"), 25<<20)

	rr, _ := postBrowserFiles(t, r.api, r.raceRepo, testUpload{"one.bin", "", big}, testUpload{"two.bin", "", big})

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("want 303, got %d: %.300s", rr.Code, rr.Body.String())
	}
	tip := mainCommit(t, r.raceRepo)
	for _, name := range []string{"one.bin", "two.bin"} {
		f, err := tip.File(name)
		if err != nil || f.Size != 25<<20 {
			t.Errorf("%s: %v, want %d bytes", name, err, 25<<20)
		}
	}
}

func TestSubmitUpload_StopsReadingPastTheBodyCap(t *testing.T) {
	r := seedEditRepo(t)
	chunk := bytes.Repeat([]byte("a"), 21<<20)
	files := make([]testUpload, 5)
	for i := range files {
		files[i] = testUpload{fmt.Sprintf("f%d.bin", i), "", chunk}
	}
	tip := branchHash(t, r.git, "main")

	rr, read := postBrowserFiles(t, r.api, r.raceRepo, files...)

	if rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("want 413, got %d: %.300s", rr.Code, rr.Body.String())
	}
	if read > handler.MaxUploadBodyBytes+64<<10 {
		t.Errorf("read %d body bytes, want at most about %d", read, handler.MaxUploadBodyBytes)
	}
	if got := branchHash(t, r.git, "main"); got != tip {
		t.Errorf("main = %s, want %s", got, tip)
	}
}

func TestPageUpload_Renders(t *testing.T) {
	r := seedEditRepo(t)

	body := send(t, r.api, http.MethodGet, r.owner.token, r.path+"/upload/main/docs", nil, false).Body.String()

	for _, want := range []string{
		"<h1 id=\"upload-title\" class=\"text-2xl font-semibold tracking-tight\">Upload files</h1>",
		`action="` + r.path + `/upload/main"`,
		`enctype="multipart/form-data"`,
		`id="up-path" name="path" type="text" value="docs/"`,
		`name="file" type="file" multiple`,
		"webkitdirectory",
		"Up to 100 files and 100 MB, 25 MB each, in one commit. Files already on the branch are replaced.",
		`x-data="uploadFiles({ target: &#39;direct&#39;, maxBody: ` + fmt.Sprint(handler.MaxUploadBodyBytes) + ` })"`,
		`name="target" value="branch"`,
		"/static/upload-files.js",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, `role="alert" class`) && strings.Contains(body, "nothing was committed") {
		t.Error("a fresh page shows a refusal")
	}
}

func TestNewFilePage_HasNoUploadTab(t *testing.T) {
	r := seedEditRepo(t)

	body := send(t, r.api, http.MethodGet, r.owner.token, r.path+"/new/main/docs", nil, false).Body.String()

	for _, gone := range []string{"nf-tab-upload", `name="file"`, "max-w-5xl", "Choose file"} {
		if strings.Contains(body, gone) {
			t.Errorf("Add a file still has %q", gone)
		}
	}
	for _, want := range []string{"Create new file", "Preview changes", `data-upload-url="` + r.path + `/upload/main/docs"`} {
		if !strings.Contains(body, want) {
			t.Errorf("Add a file lacks %q", want)
		}
	}
}

func TestAddFileMenu_LinksToTheUploadPage(t *testing.T) {
	r := seedEditRepo(t)
	for page, want := range map[string]string{
		"":                `href="` + r.path + `/upload/main"`,
		"/tree/main/docs": `href="` + r.path + `/upload/main/docs"`,
	} {
		body := send(t, r.api, http.MethodGet, r.owner.token, r.path+page, nil, false).Body.String()
		if !strings.Contains(body, want) {
			t.Errorf("%s: menu lacks %s", page, want)
		}
		if strings.Contains(body, "#upload") {
			t.Errorf("%s: still links to #upload", page)
		}
	}
}

func TestSubmitNewFile_IgnoresAFilePart(t *testing.T) {
	r := seedEditRepo(t)

	rr := postUpload(t, r.api, r.owner.token, r.path+"/new/main", url.Values{"path": {"typed.txt"}, "content": {"typed\n"}}, []byte("uploaded\n"))

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("want 303, got %d: %.300s", rr.Code, rr.Body.String())
	}
	if got := r.contents(t, "typed.txt"); got != "typed\n" {
		t.Errorf("typed.txt = %q, want the typed contents", got)
	}
}

var formFieldName = regexp.MustCompile(`name="([a-z_]+)"`)

// pageOrderBody encodes the Upload files form in the order the page's DOM gives its fields, as a browser posts it:
// values fills the named fields, and the files go where the file input is, each file_path before them when withPaths.
func pageOrderBody(t *testing.T, page string, values map[string]string, withPaths bool, files ...testUpload) (contentType string, body []byte) {
	t.Helper()
	start := strings.Index(page, `id="upload-form"`)
	end := strings.Index(page[start:], "</form>")
	if start < 0 || end < 0 {
		t.Fatal("page has no upload form")
	}
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	seen := map[string]bool{}
	for _, m := range formFieldName.FindAllStringSubmatch(page[start:start+end], -1) {
		name := m[1]
		if seen[name] {
			continue
		}
		seen[name] = true
		if name != "file" {
			if v, ok := values[name]; ok {
				_ = mw.WriteField(name, v)
			}
			continue
		}
		for _, f := range files {
			if withPaths {
				_ = mw.WriteField("file_path", cmpOr(f.path, f.name))
			}
		}
		for _, f := range files {
			fw, err := mw.CreateFormFile("file", f.name)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = fw.Write(f.data)
		}
	}
	if !seen["file"] {
		t.Fatal("upload form has no file input")
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return mw.FormDataContentType(), b.Bytes()
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func TestSubmitUpload_OversizedFirstFileKeepsTheForm(t *testing.T) {
	big := testUpload{name: "big.bin", data: bytes.Repeat([]byte("a"), 25<<20+1)}
	small := upFile("small.txt", "", "s\n")
	values := map[string]string{"message": "Keep this note", "target": "branch", "new_branch": "alice-big", "path": "docs"}
	tests := []struct {
		name      string
		withPaths bool
		chosen    string
	}{
		{"with file_path fields", true, "Choose these again: <span class=\"font-mono text-[12px] break-words\">big.bin, small.txt</span>."},
		{"without JavaScript", false, "Choose these again: <span class=\"font-mono text-[12px] break-words\">big.bin</span>, and any files chosen after them."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := seedEditRepo(t)
			before := allRefs(t, r.raceRepo)
			page := send(t, r.api, http.MethodGet, r.owner.token, r.path+"/upload/main", nil, false).Body.String()
			contentType, form := pageOrderBody(t, page, values, tt.withPaths, big, small)

			rr := postMultipart(r.api, r.owner.token, r.path+"/upload/main", contentType, form)

			body := rr.Body.String()
			if rr.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("want 413, got %d: %.300s", rr.Code, body)
			}
			for _, want := range []string{
				"docs/big.bin is larger than 25 MB",
				`value="Keep this note"`,
				`name="target" value="branch" x-model="target" checked`,
				`value="alice-big"`,
				`value="docs"`,
				tt.chosen,
			} {
				if !strings.Contains(body, want) {
					t.Errorf("body lacks %q", want)
				}
			}
			after := allRefs(t, r.raceRepo)
			if len(after) != len(before) {
				t.Errorf("refs = %v, want %v", after, before)
			}
		})
	}
}
