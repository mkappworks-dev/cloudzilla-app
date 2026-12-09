package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/storage/storagetest"
)

type migrateInstance struct {
	root, config string
}

// newMigrateInstance keeps storage.backend local: the copy runs before the switch.
func newMigrateInstance(t *testing.T, endpoint, bucket, prefix string) migrateInstance {
	t.Helper()
	m := migrateInstance{root: filepath.Join(t.TempDir(), "storage"), config: filepath.Join(t.TempDir(), "config.yaml")}
	writeFile(t, m.config, fmt.Sprintf("storage:\n  backend: local\n  local:\n    root: %q\n"+
		"  s3:\n    endpoint: %q\n    bucket: %q\n    prefix: %q\n    path_style: true\n"+
		"    access_key_id: test\n    secret_access_key: test\n", m.root, endpoint, bucket, prefix))
	return m
}

func (m migrateInstance) write(t *testing.T, key, body string) {
	t.Helper()
	writeFile(t, filepath.Join(m.root, key), body)
}

func (m migrateInstance) run(t *testing.T) (stdout, stderr string, err error) {
	t.Helper()
	return runAdmin(t, migrateStorageCmd(), m.config, nil)
}

func assertObject(t *testing.T, srv *storagetest.FakeS3, key, want string) {
	t.Helper()
	if got, ok := srv.Object(key); !ok || string(got) != want {
		t.Errorf("object %s = %q, %v; want %q", key, got, ok, want)
	}
}

func TestMigrateStorageCmd_CopiesEveryObjectUnderThePrefix(t *testing.T) {
	srv := storagetest.NewFakeS3(t, "media")
	m := newMigrateInstance(t, srv.URL, "media", "one")
	m.write(t, "avatars/user/1/a.png", "PNG")
	m.write(t, "registry/abc", "BLOB")

	stdout, stderr, err := m.run(t)
	if err != nil {
		t.Fatalf("migrate-storage: %v\n%s", err, stderr)
	}
	assertObject(t, srv, "one/avatars/user/1/a.png", "PNG")
	assertObject(t, srv, "one/registry/abc", "BLOB")
	assertOutput(t, "stdout", stdout, "2 copied (7 B)", "0 already there", "0 failed")
	if b, err := os.ReadFile(filepath.Join(m.root, "registry", "abc")); err != nil || string(b) != "BLOB" {
		t.Errorf("local file = %q, %v; want it untouched", b, err)
	}
}

func TestMigrateStorageCmd_ARerunUploadsOnlyMissingOrDifferingObjects(t *testing.T) {
	srv := storagetest.NewFakeS3(t, "media")
	m := newMigrateInstance(t, srv.URL, "media", "")
	m.write(t, "ci/same", "same")
	m.write(t, "ci/damaged", "good")
	if _, _, err := m.run(t); err != nil {
		t.Fatal(err)
	}
	srv.SetObject("ci/damaged", []byte("bad!"))
	m.write(t, "ci/new", "new")

	stdout, _, err := m.run(t)
	if err != nil {
		t.Fatal(err)
	}
	assertOutput(t, "stdout", stdout, "2 copied", "1 already there")
	assertObject(t, srv, "ci/damaged", "good")
	assertObject(t, srv, "ci/new", "new")
	if n := srv.Puts("ci/same"); n != 1 {
		t.Errorf("uploads of the unchanged object = %d, want 1", n)
	}
}

func TestMigrateStorageCmd_OneFailureDoesNotStopTheRun(t *testing.T) {
	srv := storagetest.NewFakeS3(t, "media")
	m := newMigrateInstance(t, srv.URL, "media", "")
	m.write(t, "a/refused", "x")
	m.write(t, "b/fine", "y")
	srv.RefusePut("a/refused")

	stdout, stderr, err := m.run(t)
	if err == nil {
		t.Fatal("err = nil, want a failure")
	}
	assertOutput(t, "stderr", stderr, "a/refused")
	assertOutput(t, "stdout", stdout, "1 copied", "1 failed")
	assertObject(t, srv, "b/fine", "y")
}

func TestMigrateStorageCmd_SkipsTempFilesSilentlyAndReportsOtherUnusableFiles(t *testing.T) {
	srv := storagetest.NewFakeS3(t, "media")
	m := newMigrateInstance(t, srv.URL, "media", "")
	m.write(t, "ci/.tmp-0011", "partial")
	m.write(t, "ci/Not A Key", "x")
	m.write(t, "ci/ok", "ok")
	if err := os.Symlink("ok", filepath.Join(m.root, "ci", "link")); err != nil {
		t.Fatal(err)
	}

	stdout, stderr, err := m.run(t)
	if err != nil {
		t.Fatal(err)
	}
	assertOutput(t, "stdout", stdout, "1 copied", "2 skipped")
	assertOutput(t, "stderr", stderr, "ci/Not A Key", "ci/link")
	if _, ok := srv.Object("ci/.tmp-0011"); ok {
		t.Error("temp file was copied")
	}
}

func TestMigrateStorageCmd_FailsBeforeCopying(t *testing.T) {
	srv := storagetest.NewFakeS3(t, "media")
	t.Run("missing bucket", func(t *testing.T) {
		m := newMigrateInstance(t, srv.URL, "nope", "")
		m.write(t, "ci/ok", "ok")
		stdout, _, err := m.run(t)
		if err == nil {
			t.Fatal("err = nil, want a failure")
		}
		assertOutput(t, "error", err.Error(), "NoSuchBucket")
		if stdout != "" {
			t.Errorf("stdout = %q, want no summary", stdout)
		}
	})
	t.Run("missing root", func(t *testing.T) {
		m := newMigrateInstance(t, srv.URL, "media", "")
		_, _, err := m.run(t)
		if err == nil {
			t.Fatal("err = nil, want a failure")
		}
		assertOutput(t, "error", err.Error(), m.root)
		if _, err := os.Stat(m.root); err == nil {
			t.Error("the missing root was created")
		}
	})
}

// Against a real server such as the compose file's versitygw, when TEST_S3_* is set.
func TestMigrateStorageCmd_RealServer(t *testing.T) {
	endpoint := os.Getenv("TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("TEST_S3_ENDPOINT not set; skipping real S3 test")
	}
	t.Setenv("CZ_STORAGE_S3_ACCESS_KEY_ID", os.Getenv("TEST_S3_ACCESS_KEY_ID"))
	t.Setenv("CZ_STORAGE_S3_SECRET_ACCESS_KEY", os.Getenv("TEST_S3_SECRET_ACCESS_KEY"))
	m := newMigrateInstance(t, endpoint, os.Getenv("TEST_S3_BUCKET"), fmt.Sprintf("migrate-%d", os.Getpid()))
	m.write(t, "avatars/user/1/a.png", "PNG")
	m.write(t, "registry/abc", "BLOB")
	for _, want := range []string{"2 copied", "2 already there"} {
		stdout, stderr, err := m.run(t)
		if err != nil {
			t.Fatalf("migrate-storage: %v\n%s", err, stderr)
		}
		assertOutput(t, "stdout", stdout, want)
	}
}
