package storage_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
)

type recorder struct{ requests []*http.Request }

func (r *recorder) Do(req *http.Request) (*http.Response, error) {
	r.requests = append(r.requests, req)
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
}

// signedAcceptEncoding reports, per operation, whether Accept-Encoding was sent and whether it was signed.
func signedAcceptEncoding(t *testing.T, endpoint string) (sent, signed []bool) {
	t.Helper()
	rec := &recorder{}
	b, err := storage.NewS3(context.Background(), config.S3StorageConfig{
		Endpoint: endpoint, Bucket: "media", AccessKeyID: "test", SecretAccessKey: "test", PathStyle: true,
	}, func(o *s3.Options) { o.HTTPClient = rec })
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := b.Put(ctx, "k", strings.NewReader("x"), 1); err != nil {
		t.Fatal(err)
	}
	r, err := b.Get(ctx, "k")
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	if _, err := b.Exists(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if err := b.Delete(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	for _, req := range rec.requests {
		_, headers, _ := strings.Cut(req.Header.Get("Authorization"), "SignedHeaders=")
		headers, _, _ = strings.Cut(headers, ",")
		sent = append(sent, req.Header.Get("Accept-Encoding") != "")
		signed = append(signed, strings.Contains(headers, "accept-encoding"))
	}
	return sent, signed
}

// GCS rewrites Accept-Encoding in transit, so a signature covering it never matches.
func TestS3Backend_GCSDoesNotSignAcceptEncoding(t *testing.T) {
	sent, signed := signedAcceptEncoding(t, "https://storage.googleapis.com")
	for i := range signed {
		if signed[i] || !sent[i] {
			t.Errorf("request %d: sent=%v signed=%v, want sent and unsigned", i, sent[i], signed[i])
		}
	}
	if len(signed) != 4 {
		t.Fatalf("requests = %d, want 4", len(signed))
	}
}

func TestS3Backend_OtherEndpointsSignAcceptEncoding(t *testing.T) {
	_, signed := signedAcceptEncoding(t, "https://s3.example.com")
	for i, s := range signed {
		if !s {
			t.Errorf("request %d: Accept-Encoding not signed", i)
		}
	}
}
