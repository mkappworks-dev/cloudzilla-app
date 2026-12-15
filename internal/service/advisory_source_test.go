package service

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func fixtureZip(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entries, err := os.ReadDir(filepath.Join("testdata", "osv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join("testdata", "osv", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		w, err := zw.Create(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(data)
	}
	w, _ := zw.Create("broken.json")
	_, _ = w.Write([]byte("{not json"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func loadedIDs(r osvInput) []string {
	var ids []string
	for _, d := range r.docs {
		ids = append(ids, d.Advisory.OSVID)
	}
	sort.Strings(ids)
	return ids
}

func TestReadOSVInput_DirectoryZipAndURLAgree(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	for _, name := range []string{"go.json", "npm.json", "pypi.json", "crates.json", "rubygems.json", "withdrawn.json", "gitonly.json"} {
		data, _ := os.ReadFile(filepath.Join("testdata", "osv", name))
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{not json"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "README.txt"), []byte("ignored"), 0o600)

	zipBytes := fixtureZip(t)
	zipPath := filepath.Join(t.TempDir(), "all.zip")
	if err := os.WriteFile(zipPath, zipBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	fromDir, err := readOSVInput(ctx, dir, nil)
	if err != nil {
		t.Fatalf("dir: %v", err)
	}
	fromZip, err := readOSVInput(ctx, zipPath, nil)
	if err != nil {
		t.Fatalf("zip: %v", err)
	}
	fromURL, err := readOSVInput(ctx, srv.URL+"/npm/all.zip", srv.Client())
	if err != nil {
		t.Fatalf("url: %v", err)
	}

	want := "GHSA-0000-withdrawn GHSA-449p-3h89-pw88 GHSA-h5c8-rqwp-cp95 GHSA-jf85-cpcp-j695 GHSA-wq4h-7r42-5hrr OSV-2024-0001 RUSTSEC-2021-0003"
	for name, in := range map[string]osvInput{"dir": fromDir, "zip": fromZip, "url": fromURL} {
		if got := strings.Join(loadedIDs(in), " "); got != want {
			t.Errorf("%s: ids = %s", name, got)
		}
		if in.malformed != 1 {
			t.Errorf("%s: malformed = %d, want 1", name, in.malformed)
		}
	}
}

func TestReadOSVInput_RefusesPlainHTTP(t *testing.T) {
	if _, err := readOSVInput(context.Background(), "http://example.test/all.zip", nil); err == nil {
		t.Error("an http URL must be refused")
	}
}

func TestReadOSVInput_SizeCap(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte("x"), 2048))
	}))
	defer srv.Close()
	old := maxOSVDownloadBytes
	maxOSVDownloadBytes = 1024
	defer func() { maxOSVDownloadBytes = old }()
	if _, err := readOSVInput(context.Background(), srv.URL, srv.Client()); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("a download over the cap must fail, got %v", err)
	}
}
