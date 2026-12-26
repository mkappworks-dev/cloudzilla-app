package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// fakeRegistry is a registry, its sign-in and its layer storage, each a server of its own that notes the credentials it
// is sent.
type fakeRegistry struct {
	registry, signIn, storage *httptest.Server

	mu        sync.Mutex
	life      int
	issued    int
	valid     map[string]string
	tags      map[string]string
	manifests map[string]fakeManifest
	layers    map[string][]byte
	seen      map[string][]string
	requests  []string
	// before may answer a layer request at the storage host itself.
	before func(w http.ResponseWriter, r *http.Request, content []byte) bool
	// refuse is a status that the sign-in answers instead of a token.
	refuse int
}

type fakeManifest struct{ mediaType, body string }

func newFakeRegistry(t *testing.T) *fakeRegistry {
	t.Helper()
	f := &fakeRegistry{life: 300, valid: map[string]string{}, tags: map[string]string{}, manifests: map[string]fakeManifest{}, layers: map[string][]byte{}, seen: map[string][]string{}}
	serve := func(name string, h http.HandlerFunc) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			f.requests = append(f.requests, name+" "+r.URL.Path)
			for _, h := range importCredentialHeaders {
				if v := r.Header.Get(h); v != "" {
					f.seen[name] = append(f.seen[name], v)
				}
			}
			f.mu.Unlock()
			h(w, r)
		}))
		t.Cleanup(s.Close)
		return s
	}
	f.signIn = serve("sign-in", f.serveSignIn)
	f.registry = serve("registry", f.serveRegistry)
	f.storage = serve("storage", f.serveStorage)
	return f
}

func (f *fakeRegistry) serveSignIn(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != 0 {
		w.WriteHeader(f.refuse)
		return
	}
	if _, password, _ := r.BasicAuth(); password != "s3cret" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.issued++
	token := fmt.Sprintf("registry-token-%d", f.issued)
	f.valid[token] = r.URL.Query().Get("scope")
	_ = json.NewEncoder(w).Encode(obj{"token": token, "expires_in": f.life})
}

func (f *fakeRegistry) serveRegistry(w http.ResponseWriter, r *http.Request) {
	name, ref, blob := strings.TrimPrefix(r.URL.Path, "/v2/"), "", false
	if image, digest, ok := strings.Cut(name, "/blobs/"); ok {
		name, ref, blob = image, digest, true
	} else {
		name, ref, _ = strings.Cut(name, "/manifests/")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.valid[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")] != "repository:"+name+":pull" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="`+f.storage.URL+`/steal",service="x",scope="repository:`+name+`:pull"`)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if blob {
		http.Redirect(w, r, f.storage.URL+"/"+ref+"?signature=signed-secret", http.StatusTemporaryRedirect)
		return
	}
	digest := ref
	if !strings.Contains(ref, ":") {
		digest = f.tags[name+":"+ref]
	}
	m, ok := f.manifests[name+"@"+digest]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", m.mediaType)
	w.Header().Set("Docker-Content-Digest", digest)
	_, _ = w.Write([]byte(m.body))
}

func (f *fakeRegistry) serveStorage(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	content, ok := f.layers[strings.TrimPrefix(r.URL.Path, "/")]
	before := f.before
	f.mu.Unlock()
	switch {
	case !ok:
		w.WriteHeader(http.StatusNotFound)
	case before != nil && before(w, r, content):
	default:
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(string(content)))
	}
}

func (f *fakeRegistry) layer(content string) obj {
	f.mu.Lock()
	defer f.mu.Unlock()
	d := testDescriptor(content)
	f.layers[d["digest"].(string)] = []byte(content)
	return d
}

func (f *fakeRegistry) put(name, tag, mediaType string, doc obj) obj {
	raw, _ := json.Marshal(merged(obj{"schemaVersion": 2, "mediaType": mediaType}, doc))
	f.mu.Lock()
	defer f.mu.Unlock()
	digest := sha256Digest(raw)
	f.manifests[name+"@"+digest] = fakeManifest{mediaType, string(raw)}
	if tag != "" {
		f.tags[name+":"+tag] = digest
	}
	return obj{"mediaType": mediaType, "digest": digest, "size": len(raw)}
}

func (f *fakeRegistry) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.requests {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

func (f *fakeRegistry) access(t *testing.T, user string) registryAccess {
	t.Helper()
	return registryAccess{base: mustURL(t, f.registry.URL), signIn: mustURL(t, f.signIn.URL+"/token"), service: "test", user: user}
}

func testPuller(t *testing.T, f *fakeRegistry, image string) (*registryPuller, *fakeClock, context.Context) {
	t.Helper()
	c, clock, ctx := testSourceClient(t, "http://127.0.0.1:1/octo/rocket", model.ImportProviderGitHub)
	return newRegistryPuller(c, f.access(t, "octo-alice"), image), clock, ctx
}

func pullLayer(t *testing.T, p *registryPuller, ctx context.Context, content string) (string, error) {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "layer"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	err = p.layer(ctx, sha256Digest([]byte(content)), int64(len(content)), f)
	got, readErr := os.ReadFile(f.Name())
	if readErr != nil {
		t.Fatal(readErr)
	}
	return string(got), err
}

func TestRegistryPuller_EachServerGetsOnlyItsCredential(t *testing.T) {
	f := newFakeRegistry(t)
	config := f.layer("config")
	f.put("octo/app", "v1", mediaTypeOCIManifest, obj{"config": config, "layers": []obj{}})
	p, clock, ctx := testPuller(t, f, "octo/app")
	if mediaType, content, err := p.manifest(ctx, "v1"); err != nil || mediaType != mediaTypeOCIManifest || !strings.Contains(string(content), "config") {
		t.Fatalf("%s %s %v", mediaType, content, err)
	}
	if got, err := pullLayer(t, p, ctx, "config"); err != nil || got != "config" {
		t.Fatalf("%q %v", got, err)
	}
	clock.at = clock.at.Add(290 * time.Second)
	if _, _, err := p.manifest(ctx, "v1"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	clear(f.valid)
	f.mu.Unlock()
	if _, _, err := p.manifest(ctx, "v1"); err != nil {
		t.Fatalf("after a 401: %v", err)
	}
	basic := "Basic b2N0by1hbGljZTpzM2NyZXQ="
	if got := f.seen["sign-in"]; !slices.Equal(got, []string{basic, basic, basic}) {
		t.Errorf("sign-in saw %q", got)
	}
	for _, v := range f.seen["registry"] {
		if !strings.HasPrefix(v, "Bearer registry-token-") {
			t.Errorf("the registry saw %q", v)
		}
	}
	if got := f.seen["storage"]; len(got) != 0 {
		t.Errorf("the storage host saw %q", got)
	}
	if f.count("storage /steal") != 0 {
		t.Error("the realm of the registry's challenge was asked")
	}
}

func TestRegistryPuller_ASubdomainGetsNoToken(t *testing.T) {
	seen := map[string]string{}
	c, _, ctx := testSourceClient(t, "http://127.0.0.1:1/octo/rocket", model.ImportProviderGitHub)
	c.http.Transport = importRoundTripper{base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		seen[r.URL.Host] = r.Header.Get("Authorization")
		w := httptest.NewRecorder()
		switch r.URL.Host {
		case "sign-in.test":
			_, _ = w.WriteString(`{"access_token":"registry-token"}`)
		case "registry.test":
			w.Header().Set("Location", "https://cdn.registry.test/x")
			w.WriteHeader(http.StatusTemporaryRedirect)
		default:
			_, _ = w.WriteString("x")
		}
		resp := w.Result()
		resp.Request = r
		return resp, nil
	})}
	p := newRegistryPuller(c, registryAccess{base: mustURL(t, "https://registry.test"), signIn: mustURL(t, "https://sign-in.test/token"), user: "u"}, "octo/app")
	if got, err := pullLayer(t, p, ctx, "x"); err != nil || got != "x" {
		t.Fatalf("%q %v", got, err)
	}
	if seen["registry.test"] != "Bearer registry-token" || !strings.HasPrefix(seen["sign-in.test"], "Basic ") {
		t.Errorf("seen %q", seen)
	}
	if v, ok := seen["cdn.registry.test"]; !ok || v != "" {
		t.Errorf("the subdomain saw %q (asked: %v)", v, ok)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRegistryPuller_RefusesUnsafeAddresses(t *testing.T) {
	elsewhere := newFakeRegistry(t)
	redirect := httptest.NewServer(http.RedirectHandler(elsewhere.signIn.URL+"/token", http.StatusTemporaryRedirect))
	t.Cleanup(redirect.Close)
	f := newFakeRegistry(t)
	p, clock, ctx := testPuller(t, f, "octo/app")
	p.access.signIn = mustURL(t, redirect.URL)
	if _, _, err := p.manifest(ctx, "v1"); !errors.Is(err, errImportRedirect) || len(clock.slept) != 0 {
		t.Errorf("redirecting sign-in: %v after %d waits", err, len(clock.slept))
	}
	if elsewhere.count("") != 0 {
		t.Error("the redirect of the sign-in was followed")
	}

	p, _, _ = testPuller(t, f, "octo/app")
	strict := withImportGuard(context.Background(), &importGuard{})
	var private *PrivateNetworkError
	if _, _, err := p.manifest(strict, "v1"); !errors.As(err, &private) || f.count("") != 0 {
		t.Errorf("private sign-in: %v, %d requests", err, f.count(""))
	}
	p.bearer, p.expires = "held", clock.at.Add(time.Hour)
	if _, _, err := p.manifest(strict, "v1"); !errors.As(err, &private) || f.count("") != 0 {
		t.Errorf("private registry: %v, %d requests", err, f.count(""))
	}
}

func TestRegistryPuller_ContinuesABrokenLayer(t *testing.T) {
	content := strings.Repeat("0123456789", 1000)
	cut := func(at int) func(http.ResponseWriter, *http.Request, []byte) bool {
		var calls int
		return func(w http.ResponseWriter, r *http.Request, content []byte) bool {
			if calls++; calls > 1 {
				return false
			}
			w.Header().Set("Content-Length", fmt.Sprint(len(content)))
			_, _ = w.Write(content[:at])
			return true
		}
	}
	for name, before := range map[string]func(w http.ResponseWriter, r *http.Request, content []byte) bool{
		"by range": cut(4000),
		"without range": func() func(http.ResponseWriter, *http.Request, []byte) bool {
			broken := cut(4000)
			return func(w http.ResponseWriter, r *http.Request, content []byte) bool {
				if !broken(w, r, content) {
					_, _ = w.Write(content)
				}
				return true
			}
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeRegistry(t)
			f.layer(content)
			var ranges []string
			f.before = func(w http.ResponseWriter, r *http.Request, content []byte) bool {
				ranges = append(ranges, r.Header.Get("Range"))
				return before(w, r, content)
			}
			p, _, ctx := testPuller(t, f, "octo/app")
			got, err := pullLayer(t, p, ctx, content)
			if err != nil || got != content {
				t.Fatalf("%d bytes, %v", len(got), err)
			}
			if !slices.Equal(ranges, []string{"", "bytes=4000-"}) {
				t.Errorf("ranges %q", ranges)
			}
		})
	}
}

func TestRegistryPuller_FailsWithoutSecretsInTheError(t *testing.T) {
	f := newFakeRegistry(t)
	big := f.layer("a long layer")
	tagged := f.put("octo/app", "v1", mediaTypeOCIManifest, obj{"config": big, "layers": []obj{}})
	f.before = func(w http.ResponseWriter, r *http.Request, _ []byte) bool {
		http.Redirect(w, r, "ftp://elsewhere.test/?signature=signed-secret", http.StatusFound)
		return true
	}
	p, _, ctx := testPuller(t, f, "octo/app")
	_, broken := pullLayer(t, p, ctx, "a long layer")
	f.before = func(w http.ResponseWriter, _ *http.Request, _ []byte) bool {
		_, _ = w.Write([]byte("a long layer and more"))
		return true
	}
	_, long := pullLayer(t, p, ctx, "a long layer")
	_, gone := pullLayer(t, p, ctx, "not there")
	f.mu.Lock()
	f.manifests["octo/app@"+tagged["digest"].(string)] = fakeManifest{mediaTypeOCIManifest, "{}"}
	f.mu.Unlock()
	_, _, changed := p.manifest(ctx, "v1")
	f.refuse = http.StatusForbidden
	p.bearer = ""
	_, _, refused := p.manifest(ctx, "v1")
	var status *sourceStatusError
	for name, c := range map[string]struct {
		err error
		ok  bool
	}{
		"broken redirect": {broken, broken != nil}, "too long": {long, errors.Is(long, errLayerTooLong)}, "gone": {gone, errors.Is(gone, errSourceGone)},
		"another manifest": {changed, errors.Is(changed, errRegistryManifest)}, "refused": {refused, errors.As(refused, &status) && status.code == http.StatusForbidden},
	} {
		if !c.ok {
			t.Errorf("%s: %v", name, c.err)
		}
		if c.err != nil {
			for _, secret := range []string{"s3cret", "signed-secret", "registry-token", url.QueryEscape("s3cret")} {
				if strings.Contains(c.err.Error(), secret) {
					t.Errorf("%s names a secret: %v", name, c.err)
				}
			}
		}
	}
}
