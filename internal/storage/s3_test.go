package storage_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage/storagetest"
)

func fakeBackend(t *testing.T, endpoint, prefix string) storage.Backend {
	t.Helper()
	b, err := storage.New(context.Background(), config.StorageConfig{Backend: "s3", S3: config.S3StorageConfig{
		Endpoint: endpoint, Region: "us-east-1", Bucket: "avatars",
		AccessKeyID: "test", SecretAccessKey: "test", PathStyle: true, Prefix: prefix,
	}})
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	return b
}

func TestS3Backend_Conformance_FakeServer(t *testing.T) {
	srv := storagetest.NewFakeS3(t, "avatars")
	storagetest.Run(t, fakeBackend(t, srv.URL, "instance-a"), "suite")
}

func TestS3Backend_PrefixIsolation(t *testing.T) {
	srv := storagetest.NewFakeS3(t, "avatars")
	a := fakeBackend(t, srv.URL, "instance-a")
	b := fakeBackend(t, srv.URL, "instance-b")
	ctx := context.Background()
	if err := a.Put(ctx, "avatars/user/1/x.png", bytes.NewReader([]byte("a")), 1); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if ok, err := b.Exists(ctx, "avatars/user/1/x.png"); err != nil || ok {
		t.Errorf("other prefix sees the object: %v, %v", ok, err)
	}
	if ok, err := a.Exists(ctx, "avatars/user/1/x.png"); err != nil || !ok {
		t.Errorf("own prefix misses the object: %v, %v", ok, err)
	}
}

// Runs against a real S3-compatible server, such as the compose file's
// versitygw service, when TEST_S3_* is set.
func TestS3Backend_Conformance_RealServer(t *testing.T) {
	endpoint := os.Getenv("TEST_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("TEST_S3_ENDPOINT not set; skipping real S3 test")
	}
	b, err := storage.New(context.Background(), config.StorageConfig{Backend: "s3", S3: config.S3StorageConfig{
		Endpoint:        endpoint,
		Region:          envOr("TEST_S3_REGION", "us-east-1"),
		Bucket:          os.Getenv("TEST_S3_BUCKET"),
		AccessKeyID:     os.Getenv("TEST_S3_ACCESS_KEY_ID"),
		SecretAccessKey: os.Getenv("TEST_S3_SECRET_ACCESS_KEY"),
		PathStyle:       os.Getenv("TEST_S3_PATH_STYLE") != "false",
	}})
	if err != nil {
		t.Fatalf("storage.New: %v", err)
	}
	storagetest.Run(t, b, fmt.Sprintf("storagetest-%d", time.Now().UnixNano()))
}

func envOr(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}
