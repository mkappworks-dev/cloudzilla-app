package components

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
)

func TestCSRFField(t *testing.T) {
	var empty strings.Builder
	if err := CSRFField().Render(context.Background(), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.String() != "" {
		t.Errorf("without the middleware: got %q, want nothing", empty.String())
	}

	var got strings.Builder
	h := middleware.CSRF(false)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := CSRFField().Render(r.Context(), &got); err != nil {
			t.Fatal(err)
		}
	}))
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "abc123"})
	h.ServeHTTP(httptest.NewRecorder(), req)
	if want := `<input type="hidden" name="csrf_token" value="abc123">`; got.String() != want {
		t.Errorf("got %q, want %q", got.String(), want)
	}

	for method, want := range map[string]bool{"post": true, "POST": true, "": false} {
		attrs := templ.Attributes{"hx-post": "/x"}
		if method != "" {
			attrs["method"] = method
		}
		var form strings.Builder
		h := middleware.CSRF(false)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := CommentEditor(attrs).Render(r.Context(), &form); err != nil {
				t.Fatal(err)
			}
		}))
		h.ServeHTTP(httptest.NewRecorder(), req)
		if has := strings.Contains(form.String(), `name="csrf_token"`); has != want {
			t.Errorf("CommentEditor method %q: field rendered %v, want %v", method, has, want)
		}
	}
}
