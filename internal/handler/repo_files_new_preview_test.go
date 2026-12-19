package handler_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestNewFilePreview_ShowsAnAllAdditionsDiff(t *testing.T) {
	r := seedEditRepo(t)
	tip := branchHash(t, r.git, "main")
	rr := send(t, r.api, http.MethodPost, r.owner.token, r.path+"/new-preview/main",
		url.Values{"path": {"docs/new.txt"}, "content": {crlf("one\ntwo\n")}}, true)
	if rr.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %.300s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	for _, want := range []string{"docs/new.txt", "@@ -0,0 +1,2 @@", "one", "two"} {
		if !strings.Contains(body, want) {
			t.Errorf("preview lacks %q:\n%s", want, body)
		}
	}
	if got := branchHash(t, r.git, "main"); got != tip {
		t.Errorf("main = %s, want the preview to leave it at %s", got, tip)
	}
}

func TestNewFilePreview_EmptyContentHasNothingToPreview(t *testing.T) {
	r := seedEditRepo(t)
	rr := send(t, r.api, http.MethodPost, r.owner.token, r.path+"/new-preview/main",
		url.Values{"path": {"empty.txt"}, "content": {""}}, true)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "The file is empty") {
		t.Errorf("want 200 with the empty-file message, got %d: %.300s", rr.Code, rr.Body.String())
	}
}

func TestNewFilePreview_RefusalsAreJSON(t *testing.T) {
	r := seedEditRepo(t)
	r.commitMain(t, "taken.txt", "x\n")
	reader := seedSignedInUser(t, r.db)
	tests := []struct {
		name, token string
		form        url.Values
		status      int
	}{
		{"reader", reader.token, url.Values{"path": {"a.txt"}, "content": {"x"}}, http.StatusForbidden},
		{"no file name", r.owner.token, url.Values{"path": {"docs/"}, "content": {"x"}}, http.StatusUnprocessableEntity},
		{"invalid path", r.owner.token, url.Values{"path": {"../x"}, "content": {"x"}}, http.StatusUnprocessableEntity},
		{"path taken", r.owner.token, url.Values{"path": {"taken.txt"}, "content": {"x"}}, http.StatusConflict},
		{"content over the cap", r.owner.token, url.Values{"path": {"a.txt"}, "content": {strings.Repeat("a", editCap+1)}}, http.StatusRequestEntityTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := send(t, r.api, http.MethodPost, tt.token, r.path+"/new-preview/main", tt.form, true)
			if rr.Code != tt.status {
				t.Fatalf("want %d, got %d: %.200s", tt.status, rr.Code, rr.Body.String())
			}
			if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Errorf("want a JSON error, got %q", ct)
			}
		})
	}
}

func TestNewFilePage_HasTheTabsAndTheStayingTextarea(t *testing.T) {
	r := seedEditRepo(t)
	body := send(t, r.api, http.MethodGet, r.owner.token, r.path+"/new/main", nil, false).Body.String()
	for _, want := range []string{
		`role="tablist"`,
		`hx-post="` + r.path + `/new-preview/main"`,
		`id="nf-content"`,
		`id="nf-preview"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
}

func TestNewFilePage_FilenameStartsThePathInTheFolder(t *testing.T) {
	r := seedEditRepo(t)
	body := send(t, r.api, http.MethodGet, r.owner.token, r.path+"/new/main/.cloudzilla/workflows?filename=ci.yml", nil, false).Body.String()
	if !strings.Contains(body, `value=".cloudzilla/workflows/ci.yml"`) {
		t.Error("the path does not start as .cloudzilla/workflows/ci.yml")
	}
	// A name that climbs out of the folder is ignored.
	body = send(t, r.api, http.MethodGet, r.owner.token, r.path+"/new/main/docs?filename=../x", nil, false).Body.String()
	if !strings.Contains(body, `value="docs/"`) {
		t.Error("a filename with a slash changed the path")
	}
}
