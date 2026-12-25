package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLFSFetcher_CredentialStaysOnSourceOrigin(t *testing.T) {
	endpoint, err := lfsEndpoint("https://u:secret@git.example.com/o/r")
	if err != nil {
		t.Fatal(err)
	}
	if got := endpoint.String(); got != "https://git.example.com/o/r.git/info/lfs" {
		t.Errorf("endpoint = %s", got)
	}
	f := &lfsFetcher{endpoint: endpoint, user: "u", password: "secret"}
	for href, want := range map[string]bool{
		"https://git.example.com/x":       true,
		"http://git.example.com/x":        false,
		"https://cdn.git.example.com/x":   false,
		"https://elsewhere.example.net/x": false,
	} {
		req, err := http.NewRequest(http.MethodGet, href, nil)
		if err != nil {
			t.Fatal(err)
		}
		f.authorize(req)
		if got := req.Header.Get("Authorization") != ""; got != want {
			t.Errorf("%s: credential sent = %v, want %v", href, got, want)
		}
		// A redirect to the same place must not carry one either.
		req.Header.Set("Authorization", "Basic x")
		via, err := http.NewRequest(http.MethodGet, "https://git.example.com/y", nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.checkRedirect(req, []*http.Request{via}); err != nil && !errors.Is(err, errImportDowngrade) {
			t.Fatal(err)
		}
		if got := req.Header.Get("Authorization") != ""; got != want {
			t.Errorf("redirect to %s: credential kept = %v, want %v", href, got, want)
		}
	}
}

func TestLFSFetcher_HrefOnPrivateNetworkIsRefused(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer srv.Close()
	endpoint, err := lfsEndpoint("https://git.example.com/o/r")
	if err != nil {
		t.Fatal(err)
	}
	f := &lfsFetcher{endpoint: endpoint, client: newImportHTTPClient()}
	ctx := withImportGuard(context.Background(), &importGuard{})
	if body, err := f.get(ctx, lfsSourceAction{Href: srv.URL + "/object"}); err == nil {
		_ = body.Close()
		t.Fatal("a loopback href was fetched")
	}
	if hit {
		t.Error("the private server was reached")
	}
}
