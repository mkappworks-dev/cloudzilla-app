package service

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/attachment"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func onePixel(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func serveBytes(b []byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(b) })
}

func TestImport_CopiesTheSourcesImages(t *testing.T) {
	const upload = "/uploads/0123456789abcdef0123456789abcdef/shot.png"
	f := newImportFixture(t, localImports)
	src := gitlabThings(t)
	pixel := onePixel(t)
	var elsewhere, files []http.Header
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { elsewhere = append(elsewhere, r.Header) }))
	t.Cleanup(other.Close)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		files = append(files, r.Header)
		_, _ = w.Write(pixel)
	}))
	t.Cleanup(host.Close)
	src.Handle(glRepo+upload, serveBytes(pixel))
	// An older GitLab has no such API, so its web address is asked.
	src.Handle("/octo/rocket/uploads/ffffffffffffffffffffffffffffffff/", serveBytes(pixel))
	src.Handle("/octo/rocket/raw/moved.png", http.RedirectHandler(host.URL+"/x.png", http.StatusFound))
	src.Handle("/octo/rocket/raw/notes.png", serveBytes([]byte("just text")))
	src.Handle("/octo/rocket/raw/huge.png", serveBytes(append(pixel, make([]byte, attachment.MaxBytes)...)))
	body := strings.Join([]string{
		"![a](" + upload + ")", "![b](" + upload + ")", "![c](/uploads/ffffffffffffffffffffffffffffffff/old.png)",
		"![d](" + src.URL + "/octo/rocket/raw/moved.png)", "![e](" + src.URL + "/octo/rocket/raw/notes.png)",
		"![f](" + src.URL + "/octo/rocket/raw/huge.png)", "![g](" + other.URL + "/track.png)", "![h](/uploads/eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee/gone.png)",
	}, "\n")
	src.Set(glRepo+"/issues", []obj{{
		"iid": 5, "title": "Shots", "description": body, "state": "opened", "author": glUser(1, "octo-alice"), "created_at": day(5), "updated_at": day(5),
		"web_url": src.URL + "/octo/rocket/-/issues/5",
	}})
	repo := f.importAll(t, src, model.ImportProviderGitLab, nil)

	got := strings.Split(rows(t, f.db, `SELECT body FROM issues WHERE repo_id = $1`, repo)[0], "\n")
	for i, want := range []string{
		"![a](/attachments/", "![b](/attachments/", "![c](/attachments/", "![d](/attachments/", "![e](" + src.URL + "/octo/rocket/raw/notes.png)",
		"![f](" + src.URL + "/octo/rocket/raw/huge.png)", "![g](" + other.URL + "/track.png)",
		"![h](" + src.URL + "/octo/rocket/uploads/eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee/gone.png)",
	} {
		if !strings.HasPrefix(got[i], want) {
			t.Errorf("line %d: %s, want %s", i, got[i], want)
		}
	}
	if got[0][4:] != got[1][4:] {
		t.Error("one image was stored twice")
	}
	if len(elsewhere) != 0 {
		t.Error("an image on another site was requested")
	}
	if len(files) != 1 || hasCredential(files[0]) {
		t.Errorf("the file host got %v", files)
	}
	for _, r := range src.Requests() {
		if strings.Contains(r.Path, "/raw/") && hasCredential(r.Header) {
			t.Errorf("%s, an address from a text, was fetched with the token", r.Path)
		}
	}
	wantRows(t, "problems", rows(t, f.db, `SELECT reason, source_url FROM import_items WHERE repo_id = $1 AND kind = 'image' ORDER BY reason`, repo),
		"An image couldn't be fetched, so it still links to the source. | "+src.URL+"/octo/rocket/-/issues/5",
		"An image is larger than 10 MB, so it still links to the source. | "+src.URL+"/octo/rocket/-/issues/5",
		"An image is not a PNG, JPEG, GIF or WebP file that can be stored here, so it still links to the source. | "+src.URL+"/octo/rocket/-/issues/5")

	ageAttachments(t, f, repo)
	if _, err := f.attachments.Sweep(context.Background(), AttachmentGrace); err != nil {
		t.Fatal(err)
	}
	if n := rows(t, f.db, `SELECT COUNT(*) FROM attachments WHERE repo_id = $1`, repo)[0]; n != "3" {
		t.Errorf("%s attachments after the sweep, want 3", n)
	}
}

func ageAttachments(t *testing.T, f *importFixture, repo int64) {
	t.Helper()
	if _, err := f.db.Exec(`UPDATE attachments SET created_at = $2 WHERE repo_id = $1`, repo, time.Now().Add(-2*AttachmentGrace)); err != nil {
		t.Fatal(err)
	}
}

func testImporter(t *testing.T, source, provider string) *recordImporter {
	t.Helper()
	s := &ImportService{}
	run := &importRun{job: model.Import{SourceURL: source, Provider: provider, SourcePrivate: true, Issues: true, Pulls: true, NumberFloor: 50}}
	src, err := s.source(run)
	if err != nil {
		t.Fatal(err)
	}
	origin, err := sourceOrigin(source)
	if err != nil {
		t.Fatal(err)
	}
	path, err := sourceRepoPath(source, provider)
	if err != nil {
		t.Fatal(err)
	}
	return &recordImporter{s: s, run: run, src: src, origin: origin, sourcePath: "/" + path, localPath: "/me/rocket"}
}

func TestImport_ImageAddress(t *testing.T) {
	hub, lab := testImporter(t, "https://github.com/octo/rocket", "github"), testImporter(t, "https://gitlab.com/octo/sub/rocket.git", "gitlab")
	const secret = "0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		r        *recordImporter
		in, want string
	}{
		{hub, "https://github.com/user-attachments/assets/1", "https://github.com/user-attachments/assets/1"},
		{hub, "https://user-images.githubusercontent.com/1/a.png", "https://user-images.githubusercontent.com/1/a.png"},
		{hub, "https://raw.githubusercontent.com/octo/rocket/main/a.png", ""},
		{hub, "http://user-images.githubusercontent.com/1/a.png", ""},
		{hub, "https://github.com.evil.example/a.png", ""},
		{hub, "https://github.com@evil.example/a.png", ""},
		{hub, "https://me:secret@github.com/a.png", ""},
		{hub, "/uploads/" + secret + "/a.png", ""},
		{hub, "docs/a.png", ""},
		{hub, "http://169.254.169.254/latest", ""},
		{lab, "/uploads/" + secret + "/a b.png", "https://gitlab.com/api/v4/projects/octo%2Fsub%2Frocket/uploads/" + secret + "/a%20b.png"},
		{lab, "https://gitlab.com/octo/sub/rocket/uploads/" + secret + "/a.png", "https://gitlab.com/api/v4/projects/octo%2Fsub%2Frocket/uploads/" + secret + "/a.png"},
		{lab, "https://gitlab.com/octo/other/uploads/" + secret + "/a.png", "https://gitlab.com/octo/other/uploads/" + secret + "/a.png"},
		{lab, "https://gitlab.com/api/v4/projects/7/repository/files/a.png/raw", "https://gitlab.com/api/v4/projects/7/repository/files/a.png/raw"},
		{lab, "https://user-images.githubusercontent.com/1/a.png", ""},
	} {
		got, upload, ok := tc.r.imageAddress(tc.in)
		if !ok {
			got = ""
		}
		if got != tc.want || upload != strings.Contains(tc.want, "/projects/octo%2Fsub%2Frocket/uploads/") {
			t.Errorf("%s: %q, own upload %v; want %q", tc.in, got, upload, tc.want)
		}
	}
}

func TestImport_PrivateImagesComeFromTheRenderedBody(t *testing.T) {
	const id = "0a1b2c3d-0000-4000-8000-0123456789ab"
	src := fakeProject(t, model.ImportProviderGitHub, true)
	src.Set(ghRepo+"/issues/3", obj{"body_html": `<p><a href="x"><img src="https://private-user-images.githubusercontent.com/1/2-` + id + `.png?jwt=a&amp;b=c" alt=""></a></p>`})
	r := testImporter(t, src.URL+"/octo/rocket", model.ImportProviderGitHub)
	c, _, ctx := testSourceClient(t, src.URL, model.ImportProviderGitHub)
	r.src = &githubSource{sourceClient: c, owner: "octo", repo: "rocket"}
	images := &imageCopier{r: r, in: importWords{apiURL: src.URL + ghRepo + "/issues/3"}}
	for in, want := range map[string]string{
		"https://github.com/user-attachments/assets/" + id:                                "https://private-user-images.githubusercontent.com/1/2-" + id + ".png?jwt=a&b=c",
		"https://github.com/user-attachments/assets/ffffffff-0000-4000-8000-0123456789ab": "https://github.com/user-attachments/assets/ffffffff-0000-4000-8000-0123456789ab",
	} {
		if got, err := images.privateAddress(ctx, in); err != nil || got != want {
			t.Errorf("%s: %q, %v", in, got, err)
		}
	}
	if n := len(src.Requests()); n != 1 {
		t.Errorf("%d requests for one text", n)
	}
}
