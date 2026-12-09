package storagetest

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeS3 serves path-style PUT/GET/HEAD/DELETE for one bucket. It refuses an
// unsigned request and one carrying a flexible checksum, which several
// S3-compatible servers reject.
type fakeS3 struct {
	t       *testing.T
	bucket  string
	mu      sync.Mutex
	objects map[string][]byte
	puts    map[string]int
	refused string
}

// FakeS3 is an in-memory S3 server for one bucket.
type FakeS3 struct {
	*httptest.Server
	fake *fakeS3
}

// NewFakeS3 serves bucket until the test ends.
func NewFakeS3(t *testing.T, bucket string) *FakeS3 {
	f := &fakeS3{t: t, bucket: bucket, objects: map[string][]byte{}, puts: map[string]int{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return &FakeS3{Server: srv, fake: f}
}

// Object returns what is stored under the full key, prefix included.
func (s *FakeS3) Object(key string) ([]byte, bool) {
	s.fake.mu.Lock()
	defer s.fake.mu.Unlock()
	b, ok := s.fake.objects[key]
	return b, ok
}

// SetObject overwrites a stored object, as corruption would.
func (s *FakeS3) SetObject(key string, data []byte) {
	s.fake.mu.Lock()
	defer s.fake.mu.Unlock()
	s.fake.objects[key] = data
}

// Puts counts the uploads of the full key.
func (s *FakeS3) Puts(key string) int {
	s.fake.mu.Lock()
	defer s.fake.mu.Unlock()
	return s.fake.puts[key]
}

// RefusePut makes every upload of the full key fail.
func (s *FakeS3) RefusePut(key string) {
	s.fake.mu.Lock()
	defer s.fake.mu.Unlock()
	s.fake.refused = key
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
		f.t.Errorf("%s %s: missing SigV4 Authorization", r.Method, r.URL.Path)
		http.Error(w, "unsigned", http.StatusForbidden)
		return
	}
	for name := range r.Header {
		lower := strings.ToLower(name)
		if strings.HasPrefix(lower, "x-amz-checksum-") || lower == "x-amz-sdk-checksum-algorithm" || lower == "x-amz-trailer" {
			f.t.Errorf("%s %s: sent %s", r.Method, r.URL.Path, name)
			http.Error(w, "checksum header", http.StatusBadRequest)
			return
		}
	}
	if r.URL.Path != "/"+f.bucket && !strings.HasPrefix(r.URL.Path, "/"+f.bucket+"/") {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchBucket</Code><Message>The specified bucket does not exist</Message></Error>`)
		return
	}
	key, ok := strings.CutPrefix(r.URL.Path, "/"+f.bucket+"/")
	if !ok {
		f.t.Errorf("%s %s: not a path-style request for bucket %s", r.Method, r.URL.Path, f.bucket)
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.Method {
	case http.MethodPut:
		if key == f.refused {
			http.Error(w, "refused", http.StatusForbidden)
			return
		}
		f.puts[key]++
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.objects[key] = body
		w.Header().Set("ETag", `"x"`)
	case http.MethodGet:
		data, ok := f.objects[key]
		if !ok {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchKey</Code><Message>The specified key does not exist.</Message><Key>%s</Key></Error>`, key)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(data)))
		_, _ = w.Write(data)
	case http.MethodHead:
		data, ok := f.objects[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	case http.MethodDelete:
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method", http.StatusMethodNotAllowed)
	}
}
