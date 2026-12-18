package middleware

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
)

// formValueMemory is what FormValue passes to ParseMultipartForm.
const formValueMemory = 32 << 20

// CSRF implements double-submit cookie CSRF protection.
// It sets a non-HttpOnly cookie with a random token and validates that
// state-changing requests include the same token in the X-CSRF-Token header
// (for HTMX/AJAX) or in a "csrf_token" form field (for plain HTML forms).
// CSRF returns middleware that enforces double-submit cookie CSRF protection on state-changing requests.
func CSRF(secure bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The registry authenticates with a Bearer token it issued and reads no cookie, so there is nothing to forge.
			if strings.HasPrefix(r.URL.Path, "/v2/") || r.URL.Path == "/v2" {
				next.ServeHTTP(w, r)
				return
			}

			// The LFS handlers read no cookie, only credentials a browser can't attach cross-site.
			if isLFSPath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}

			// The IdP posts here cross-site with no token; the signed assertion is the credential.
			// Skipped before the cookie is issued: the Lax one isn't sent, so a new one would replace it.
			if r.URL.Path == "/auth/saml/callback" {
				next.ServeHTTP(w, r)
				return
			}

			// Read or generate CSRF token
			cookie, err := r.Cookie("csrf_token")
			var token string
			if err != nil || cookie.Value == "" {
				token = generateCSRFToken()
				http.SetCookie(w, &http.Cookie{
					Name:     "csrf_token",
					Value:    token,
					Path:     "/",
					HttpOnly: false, // JS/HTMX must read this
					Secure:   secure,
					SameSite: http.SameSiteLaxMode,
				})
			} else {
				token = cookie.Value
			}
			r = r.WithContext(context.WithValue(r.Context(), csrfTokenKey, token))

			// Mail providers POST one-click unsubscribes with no cookie; the signed token in the path is the credential.
			if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/notifications/unsubscribe/") {
				next.ServeHTTP(w, r)
				return
			}

			// Safe methods don't need validation
			if r.Method == "GET" || r.Method == "HEAD" || r.Method == "OPTIONS" {
				next.ServeHTTP(w, r)
				return
			}

			// These endpoints are called by CLIs and backends that hold no cookie; they
			// authenticate with a client secret or a device code.
			if r.URL.Path == "/oauth/token" || r.URL.Path == "/api/auth/device/code" || r.URL.Path == "/api/auth/device/token" {
				next.ServeHTTP(w, r)
				return
			}

			// The runner API reads only bearer tokens, never a cookie, so there is no ambient credential to forge.
			if strings.HasPrefix(r.URL.Path, "/api/runner/") {
				next.ServeHTTP(w, r)
				return
			}

			// A Basic PAT is typed into the client, never held by the browser, so it can't be forged cross-site.
			if strings.HasPrefix(r.Header.Get("Authorization"), "Basic ") && genericAPIPath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}

			// The git routes drop the Cookie header, so only credentials a browser can't attach cross-site reach them.
			if isGitEndpoint(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}

			// Skip CSRF for API endpoints using Bearer token (not cookie-based).
			// Require a valid "Bearer <token>" format to prevent bypass with garbage headers.
			if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") && len(auth) > 7 {
				next.ServeHTTP(w, r)
				return
			}

			// Validate CSRF token from header (HTMX/AJAX) or form field (plain HTML forms)
			submitted := r.Header.Get("X-CSRF-Token")
			switch {
			case submitted != "":
			case !IsStreamedUpload(r):
				if tooLarge := parseForm(r); tooLarge != nil {
					http.Error(w, "request body is larger than "+sizeText(tooLarge.Limit), http.StatusRequestEntityTooLarge)
					return
				}
				submitted = r.FormValue("csrf_token")
			case r.Method == http.MethodPost && isWebUploadPath(r.URL.Path):
				submitted = leadingFormToken(r)
			}
			if submitted == "" || subtle.ConstantTimeCompare([]byte(submitted), []byte(token)) != 1 {
				http.Error(w, "CSRF token mismatch", http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

const csrfTokenKey contextKey = "csrf_token"

// CSRFToken is the request's double-submit token, the cookie's value, for a server-rendered form field. It is empty
// outside the CSRF middleware and on the paths it skips before issuing the cookie.
func CSRFToken(ctx context.Context) string {
	token, _ := ctx.Value(csrfTokenKey).(string)
	return token
}

// parseForm parses r's form as FormValue does and returns the error from a body
// over MaxFormBodySize's limit, which FormValue drops. ParseForm goes first
// because, on a urlencoded body, ParseMultipartForm reports ErrNotMultipart in
// place of ParseForm's error.
func parseForm(r *http.Request) *http.MaxBytesError {
	var tooLarge *http.MaxBytesError
	if errors.As(r.ParseForm(), &tooLarge) {
		return tooLarge
	}
	if errors.As(r.ParseMultipartForm(formValueMemory), &tooLarge) {
		return tooLarge
	}
	return nil
}

// formTokenPeekBytes bounds what leadingFormToken reads, before authentication, looking for the token.
const formTokenPeekBytes = 16 << 10

// leadingFormToken reads the csrf_token field a browser posts first in a streamed form (CSRFField renders it first),
// then puts the bytes it read back in front of the body so the route parses the whole form.
func leadingFormToken(r *http.Request) string {
	mediaType, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "multipart/form-data" || params["boundary"] == "" {
		return ""
	}
	body := r.Body
	var read bytes.Buffer
	defer func() {
		r.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(&read, body), body}
	}()
	part, err := multipart.NewReader(io.TeeReader(io.LimitReader(body, formTokenPeekBytes), &read), params["boundary"]).NextPart()
	if err != nil || part.FormName() != "csrf_token" || part.FileName() != "" {
		return ""
	}
	token, err := io.ReadAll(io.LimitReader(part, 256))
	if err != nil {
		return ""
	}
	return string(token)
}

// sizeText rounds down to whole megabytes, which keeps "larger than" true.
func sizeText(n int64) string {
	if n < 1<<20 {
		return fmt.Sprintf("%d bytes", n)
	}
	return fmt.Sprintf("%d MB", n>>20)
}

func generateCSRFToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("csrf: failed to generate random token: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// isGitEndpoint matches the git smart-HTTP routes exactly: /{owner}/{repo}/info/refs, /git-upload-pack and
// /git-receive-pack. A suffix match would also exempt web routes such as /{owner}/{repo}/edit/{ref}/info/refs.
func isGitEndpoint(path string) bool {
	seg := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(seg) < 3 || seg[0] == "" || seg[1] == "" {
		return false
	}
	switch len(seg) {
	case 3:
		return seg[2] == "git-upload-pack" || seg[2] == "git-receive-pack"
	case 4:
		return seg[2] == "info" && seg[3] == "refs"
	}
	return false
}
