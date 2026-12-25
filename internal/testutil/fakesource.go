package testutil

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// FakeSource stands in for GitHub or GitLab. It answers under /api/ with what Set gave it, in pages.
type FakeSource struct {
	*httptest.Server
	Token string
	// At most so many items on a page, whatever the request asks for.
	PageSize int

	t        *testing.T
	mu       sync.Mutex
	answers  map[string]any
	handlers map[string]http.Handler
	before   func(w http.ResponseWriter, r *http.Request) bool
	requests []FakeRequest
}

type FakeRequest struct {
	Method, Path string
	Header       http.Header
}

func NewFakeSource(t *testing.T, token string) *FakeSource {
	t.Helper()
	f := &FakeSource{Token: token, PageSize: 2, t: t, answers: map[string]any{}, handlers: map[string]http.Handler{}}
	f.Server = httptest.NewServer(f)
	t.Cleanup(f.Close)
	return f
}

// Set takes the escaped path without a query. A slice is answered page by page, anything else as it is.
func (f *FakeSource) Set(path string, answer any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[path] = answer
}

// Handle serves everything below prefix, without asking for the API token.
func (f *FakeSource) Handle(prefix string, h http.Handler) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers[prefix] = h
}

// Before runs ahead of every request; returning true means that it has answered.
func (f *FakeSource) Before(fn func(w http.ResponseWriter, r *http.Request) bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.before = fn
}

func (f *FakeSource) Requests() []FakeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]FakeRequest(nil), f.requests...)
}

func (f *FakeSource) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.EscapedPath()
	f.mu.Lock()
	f.requests = append(f.requests, FakeRequest{Method: r.Method, Path: r.URL.RequestURI(), Header: r.Header.Clone()})
	before := f.before
	answer, known := f.answers[path]
	var handler http.Handler
	longest := -1
	for prefix, h := range f.handlers {
		if strings.HasPrefix(path, prefix) && len(prefix) > longest {
			handler, longest = h, len(prefix)
		}
	}
	f.mu.Unlock()
	switch {
	case before != nil && before(w, r):
	case handler != nil:
		handler.ServeHTTP(w, r)
	case r.Header.Get("Private-Token") != f.Token && r.Header.Get("Authorization") != "Bearer "+f.Token:
		http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
	case !known:
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
	default:
		f.answer(w, r, answer)
	}
}

func (f *FakeSource) answer(w http.ResponseWriter, r *http.Request, answer any) {
	w.Header().Set("Content-Type", "application/json")
	if v := reflect.ValueOf(answer); v.Kind() == reflect.Slice {
		q := r.URL.Query()
		size, page := f.PageSize, 1
		if n, err := strconv.Atoi(q.Get("per_page")); err == nil {
			size = min(size, n)
		}
		if n, err := strconv.Atoi(q.Get("page")); err == nil {
			page = n
		}
		items := make([]any, v.Len())
		for i := range items {
			items[i] = v.Index(i).Interface()
			if q.Get("direction") == "desc" || q.Get("sort") == "desc" {
				items[i] = v.Index(v.Len() - 1 - i).Interface()
			}
		}
		from := min((page-1)*size, len(items))
		to := min(from+size, len(items))
		if to < len(items) {
			q.Set("page", strconv.Itoa(page+1))
			w.Header().Set("Link", fmt.Sprintf(`<%s%s?%s>; rel="next", <%s/last>; rel="last"`, f.URL, r.URL.EscapedPath(), q.Encode(), f.URL))
		}
		answer = items[from:to]
	}
	if err := json.NewEncoder(w).Encode(answer); err != nil {
		f.t.Errorf("fake source: %v", err)
	}
}
