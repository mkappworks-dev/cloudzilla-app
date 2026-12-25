package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const relURL = "/api/v1/repos/ada/demo/releases"

func assetJSON(name, content string) string {
	sum := sha256.Sum256([]byte(content))
	return fmt.Sprintf(`{"name":%q,"size":%d,"sha256":%q,"download_url":"/ada/demo/releases/download/v1.2/%s"}`, name, len(content), hex.EncodeToString(sum[:]), name)
}

func releaseJSON(id int, tag, more string, assets ...string) string {
	return fmt.Sprintf(`{"id":%d,"tag_name":%q,"name":"The %s","created_at":"2026-12-25T10:00:00Z","published_at":"2026-12-25T10:00:00Z"%s,"assets":[%s]}`, id, tag, tag, more, strings.Join(assets, ","))
}

type releaseHarness struct {
	*repoHarness
	routes map[string]func(http.ResponseWriter, *http.Request)
	dir    string
}

func newReleaseHarness(t *testing.T) *releaseHarness {
	t.Helper()
	h := &releaseHarness{dir: t.TempDir()}
	h.routes = map[string]func(http.ResponseWriter, *http.Request){
		"GET /api/v1/repos/ada/demo/tags": reply(200, `[{"name":"v1.2","sha":"abc"}]`),
		"POST " + relURL:                  reply(201, releaseJSON(5, "v1.2", `,"is_draft":true`)),
		"GET " + relURL + "/5":            reply(200, releaseJSON(5, "v1.2", "")),
		"PATCH " + relURL + "/5/publish":  reply(200, releaseJSON(5, "v1.2", "")),
		"POST " + relURL + "/5/assets":    reply(201, assetJSON("a.txt", "aaa")),
	}
	h.repoHarness = newRepoHarness(t, h.routes)
	h.app.stdoutTTY = true
	return h
}

func (h *releaseHarness) file(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(h.dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func (h *releaseHarness) writes() []string {
	return slices.DeleteFunc(slices.Clone(h.reqs), func(r string) bool { return strings.HasPrefix(r, "GET ") })
}

func TestReleaseCreate_StaysADraftUntilTheLastUpload(t *testing.T) {
	h := newReleaseHarness(t)
	a, b := h.file(t, "a.txt", "aaa"), h.file(t, "b.txt", "bbb")
	if err := h.run("release", "create", "v1.2", a, b, "-R", "ada/demo", "-t", "Title", "-b", "Notes"); err != nil {
		t.Fatal(err)
	}
	if got, want := h.writes(), []string{"POST " + relURL, "POST " + relURL + "/5/assets", "POST " + relURL + "/5/assets", "PATCH " + relURL + "/5/publish"}; !slices.Equal(got, want) {
		t.Errorf("writes = %v", got)
	}
	if got, want := h.bodies[1], `{"tag_name":"v1.2","name":"Title","body":"Notes","is_prerelease":false,"is_draft":true}`; got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
	if got := h.bodies[3]; !strings.Contains(got, `name="file"; filename="b.txt"`) || !strings.Contains(got, "\r\n\r\nbbb\r\n--") {
		t.Errorf("upload = %q", got)
	}
	if got := h.out.String(); !strings.HasSuffix(got, "Published v1.2\n"+h.api.URL+"/ada/demo/releases/tag/v1.2\n") {
		t.Errorf("out = %s", got)
	}
}

func TestReleaseCreate_DraftFlagAndNoFiles(t *testing.T) {
	h := newReleaseHarness(t)
	if err := h.run("release", "create", "v1.2", h.file(t, "a.txt", "aaa"), "-R", "ada/demo", "-b", "", "--draft"); err != nil {
		t.Fatal(err)
	}
	if got := h.writes(); len(got) != 2 || !strings.Contains(h.out.String(), "Created the draft v1.2") {
		t.Errorf("writes = %v, out %s", got, h.out)
	}
	h.reqs, h.bodies = nil, nil
	if err := h.run("release", "create", "v1.2", "-R", "ada/demo", "-b", "", "--prerelease"); err != nil {
		t.Fatal(err)
	}
	if got := h.writes(); len(got) != 1 || !strings.Contains(h.bodies[1], `"is_prerelease":true,"is_draft":false`) {
		t.Errorf("writes = %v, bodies %v", got, h.bodies)
	}
}

func TestReleaseCreate_AFailedUploadSaysHowToFinish(t *testing.T) {
	h := newReleaseHarness(t)
	a, b := h.file(t, "a.txt", "aaa"), h.file(t, "it's b.txt", "bbb")
	uploads := 0
	h.routes["POST "+relURL+"/5/assets"] = func(w http.ResponseWriter, r *http.Request) {
		if uploads++; uploads == 1 {
			reply(201, assetJSON("a.txt", "aaa"))(w, r)
			return
		}
		reply(413, `{"error":"Assets can be at most 2 GiB."}`)(w, r)
	}
	err := h.run("release", "create", "v1.2", a, b, "-R", "ada/demo", "-b", "")
	want := "Assets can be at most 2 GiB.\nv1.2 is still a draft. To finish it:\n" +
		"  cz release upload v1.2 '" + h.dir + `/it'\''s b.txt' -R ada/demo` + "\n  cz release publish v1.2 -R ada/demo"
	if err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Errorf("err = %v\nwant …%s", err, want)
	}
	if slices.Contains(h.reqs, "PATCH "+relURL+"/5/publish") {
		t.Error("published after a failed upload")
	}
}

func TestReleaseCreate_RefusesBeforeAnythingIsCreated(t *testing.T) {
	h := newReleaseHarness(t)
	a := h.file(t, "a.txt", "aaa")
	other := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for want, args := range map[string][]string{
		"has no tag v1.2.O; push it first": {"v1.2.O"},
		"already exists, so --target":      {"v1.2", "--target", "main"},
		"no such file":                     {"v1.2", a, h.dir + "/missing"},
		"not a regular file":               {"v1.2", h.dir},
		"have the same name":               {"v1.2", a, other},
	} {
		if err := h.run(append([]string{"release", "create", "-R", "ada/demo", "-b", ""}, args...)...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: err = %v, want %q", args, err, want)
		}
	}
	if got := h.writes(); len(got) != 0 {
		t.Errorf("writes = %v", got)
	}
	h.routes["POST "+relURL] = reply(500, `{"error":"could not create release"}`)
	if err := h.run("release", "create", "v2", "--target", "nope", "-R", "ada/demo", "-b", ""); err == nil || !strings.Contains(err.Error(), "is --target nope a branch") {
		t.Errorf("err = %v", err)
	}
}

func TestReleaseUploadAndPublish(t *testing.T) {
	h := newReleaseHarness(t)
	h.routes["GET "+relURL] = reply(200, "["+releaseJSON(5, "v1.2", `,"is_draft":true`)+"]")
	h.routes["POST "+relURL+"/5/assets"] = reply(201, assetJSON("my-file.txt", "x"))
	if err := h.run("release", "upload", "v1.2", h.file(t, "my file.txt", "x"), "-R", "ada/demo"); err != nil {
		t.Fatal(err)
	}
	if got := h.out.String(); got != "Uploaded my-file.txt\n  (the server renamed it from my file.txt)\n" {
		t.Errorf("out = %q", got)
	}
	h.routes["POST "+relURL+"/5/assets"] = reply(409, `{"error":"This release already has an asset named a.txt."}`)
	if err := h.run("release", "upload", "v1.2", h.file(t, "a.txt", "aaa"), "-R", "ada/demo"); err == nil || !strings.Contains(err.Error(), "already has an asset named a.txt. (0 of 1 files uploaded)") {
		t.Errorf("err = %v", err)
	}
	if err := h.run("release", "publish", "v1.2", "-R", "ada/demo"); err != nil || !strings.HasPrefix(h.out.String(), "Published v1.2\n") {
		t.Errorf("publish: %q %v", h.out, err)
	}
	if err := h.run("release", "publish", "v9", "-R", "ada/demo"); err == nil || !strings.Contains(err.Error(), `no release for the tag "v9"`) {
		t.Errorf("err = %v", err)
	}
}

func TestReleaseList(t *testing.T) {
	h := newReleaseHarness(t)
	h.routes["GET "+relURL] = reply(200, "["+releaseJSON(7, "v2-rc", `,"is_draft":true,"is_prerelease":true`)+","+releaseJSON(5, "v1.2", "", assetJSON("a.txt", "aaa"))+"]")
	h.routes["GET "+relURL+"/latest"] = reply(200, releaseJSON(5, "v1.2", ""))
	if err := h.run("release", "list", "-R", "ada/demo"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"v2-rc  The v2-rc  draft, pre-release  0", "v1.2   The v1.2   latest              1"} {
		if !strings.Contains(h.out.String(), want) {
			t.Errorf("lacks %q:\n%s", want, h.out)
		}
	}
	h.app.stdoutTTY = false
	var got []json.RawMessage
	if err := h.run("release", "list", "-R", "ada/demo"); err != nil || json.Unmarshal(h.out.Bytes(), &got) != nil || len(got) != 2 {
		t.Errorf("JSON = %s (%v)", h.out, err)
	}
}

func (h *releaseHarness) download(args ...string) error {
	return h.run(append([]string{"release", "download", "-R", "ada/demo", "--dir", h.dir}, args...)...)
}

func (h *releaseHarness) names(t *testing.T) string {
	t.Helper()
	entries, err := os.ReadDir(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return strings.Join(names, " ")
}

func TestReleaseDownload(t *testing.T) {
	h := newReleaseHarness(t)
	h.dir = filepath.Join(h.dir, "new", "dir")
	latest := releaseJSON(5, "v1.2", "", assetJSON("a.txt", "aaa"), assetJSON("b.tgz", "bbb"))
	h.routes["GET "+relURL+"/latest"] = reply(200, latest)
	h.routes["GET "+relURL] = reply(200, "["+latest+"]")
	h.routes["GET /ada/demo/releases/download/v1.2/a.txt"] = reply(200, "aaa")
	h.routes["GET /ada/demo/releases/download/v1.2/b.tgz"] = reply(200, "bbb")

	if err := h.download("--pattern", "*.tgz"); err != nil {
		t.Fatal(err)
	}
	if got := h.names(t); got != "b.tgz" {
		t.Fatalf("files = %s", got)
	}
	if err := h.download("v1.2"); err == nil || !strings.Contains(err.Error(), "b.tgz exists; pass --clobber") {
		t.Errorf("err = %v", err)
	}
	if got := h.names(t); got != "b.tgz" {
		t.Errorf("a refused download left %s", got)
	}
	h.file(t, "b.tgz", "mine")
	if err := h.download("v1.2", "--clobber"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(h.dir, "b.tgz")); h.names(t) != "a.txt b.tgz" || string(got) != "bbb" {
		t.Errorf("files = %s, b.tgz = %s", h.names(t), got)
	}
	for want, args := range map[string][]string{
		"no file of v1.2 matches; it has: a.txt, b.tgz": {"-p", "*.zip"},
		"syntax error in pattern":                       {"-p", "["},
	} {
		if err := h.download(args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestReleaseDownload_KeepsNothingThatIsWrong(t *testing.T) {
	for name, route := range map[string]func(http.ResponseWriter, *http.Request){
		"other contents": reply(200, "xxx"),
		"too short":      reply(200, "aa"),
		"too long":       reply(200, "aaaa"),
		"cut off": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "3")
			_, _ = io.WriteString(w, "aa")
		},
		"refused": reply(404, "404 page not found"),
	} {
		t.Run(name, func(t *testing.T) {
			h := newReleaseHarness(t)
			h.file(t, "a.txt", "mine")
			h.routes["GET "+relURL+"/latest"] = reply(200, releaseJSON(5, "v1.2", "", assetJSON("a.txt", "aaa")))
			h.routes["GET /ada/demo/releases/download/v1.2/a.txt"] = route
			if err := h.download("--clobber"); err == nil || !strings.Contains(err.Error(), "downloading a.txt") {
				t.Errorf("err = %v", err)
			}
			if got, _ := os.ReadFile(filepath.Join(h.dir, "a.txt")); h.names(t) != "a.txt" || string(got) != "mine" {
				t.Errorf("files = %s, a.txt = %q", h.names(t), got)
			}
		})
	}
}

func TestReleaseDownload_NeverLeavesTheDirectory(t *testing.T) {
	for _, name := range []string{"../a", "a/b", `a\\b`, "..", ".", "", "/etc/x", "C:x"} {
		h := newReleaseHarness(t)
		h.routes["GET "+relURL+"/latest"] = reply(200, releaseJSON(5, "v1.2", "", fmt.Sprintf(`{"name":"%s","size":1,"download_url":"/x"}`, name)))
		if err := h.download("--clobber"); err == nil || !strings.Contains(err.Error(), "refusing the file name") {
			t.Errorf("%q: err = %v", name, err)
		}
		if len(h.reqs) != 1 {
			t.Errorf("%q: requests = %v", name, h.reqs)
		}
	}
}

func TestReleaseDownload_NoRelease(t *testing.T) {
	h := newReleaseHarness(t)
	h.routes["GET "+relURL+"/latest"] = reply(404, `{"error":"no release found"}`)
	h.routes["GET /api/v1/user"] = reply(200, `{}`)
	if err := h.download(); err == nil || !strings.Contains(err.Error(), "ada/demo has no published release") {
		t.Errorf("err = %v", err)
	}
}
