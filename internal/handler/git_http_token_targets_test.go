package handler_test

import (
	"bytes"
	"context"
	"crypto/sha1"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestGitHTTP_TokenTargets(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	app := newAPIRouterAt(t, db, reposRoot)
	inside := seedRaceRepo(t, db, reposRoot)
	owner := inside.owner

	suffix := testutil.UniqueSuffix(t)
	testutil.SeedRepo(t, db, owner.id, owner.name, suffix)
	outsideName := "testrepo_" + suffix
	outside, err := gogit.PlainInit(filepath.Join(reposRoot, owner.name, outsideName+".git"), true)
	if err != nil {
		t.Fatal(err)
	}
	code := service.NewCodeService(config.GitConfig{ReposRoot: reposRoot})
	if _, err := code.CommitFile(context.Background(), service.FullViewOf(owner.name, outsideName), "main", "a.txt", []byte("a\n"), raceAuthor, "Add a"); err != nil {
		t.Fatal(err)
	}

	signer, signingKey := testutil.NewSigningKey(t)
	cfg := &config.Config{Auth: config.AuthConfig{JWTSecret: testJWTSecret}}
	expiry := time.Now().Add(time.Hour)
	token, _, err := service.New(store.New(db), cfg).AccessToken.Create(t.Context(), owner.id, service.NewToken{
		Name:       "targeted",
		Scopes:     []string{model.ScopeRepoAdmin, model.ScopeRepoWrite, model.ScopePackagesRead},
		ExpiresAt:  &expiry,
		SigningKey: signingKey,
		Targets:    []string{owner.name + "/" + inside.name},
	})
	if err != nil {
		t.Fatalf("create token: %v", err)
	}
	send := func(method, path string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		testutil.SignHTTPRequest(t, signer, req)
		rr := httptest.NewRecorder()
		app.ServeHTTP(rr, req)
		return rr
	}

	fetchBody := func(want plumbing.Hash) []byte {
		req := packp.NewUploadPackRequest()
		req.Wants = []plumbing.Hash{want}
		var b bytes.Buffer
		if err := req.UploadRequest.Encode(&b); err != nil {
			t.Fatal(err)
		}
		if err := pktline.NewEncoder(&b).EncodeString("done\n"); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	pushBody := func(tip plumbing.Hash) []byte {
		req := packp.NewReferenceUpdateRequest()
		req.Commands = []*packp.Command{{Name: "refs/heads/pushed-by-token", Old: plumbing.ZeroHash, New: tip}}
		var b bytes.Buffer
		if err := req.Encode(&b); err != nil {
			t.Fatal(err)
		}
		// git sends an empty pack when the pushed commit is already there.
		pack := []byte{'P', 'A', 'C', 'K', 0, 0, 0, 2, 0, 0, 0, 0}
		sum := sha1.Sum(pack)
		return append(append(b.Bytes(), pack...), sum[:]...)
	}
	requests := func(path string, tip plumbing.Hash) []struct {
		name, method, path string
		body               []byte
	} {
		return []struct {
			name, method, path string
			body               []byte
		}{
			{"fetch refs", http.MethodGet, path + "/info/refs?service=git-upload-pack", nil},
			{"fetch", http.MethodPost, path + ".git/git-upload-pack", fetchBody(tip)},
			{"push refs", http.MethodGet, path + "/info/refs?service=git-receive-pack", nil},
			{"push", http.MethodPost, path + "/git-receive-pack", pushBody(tip)},
			{"generic package download", http.MethodGet, path + "/packages/generic/pkg/1.0/file.bin", nil},
		}
	}

	insideTip := branchHash(t, inside.git, "main")
	for _, rq := range requests(inside.path, insideTip) {
		if rr := send(rq.method, rq.path, rq.body); rr.Code == http.StatusForbidden || rr.Code == http.StatusUnauthorized {
			t.Errorf("%s on a targeted repo: got %d %s", rq.name, rr.Code, rr.Body)
		}
	}
	if _, err := inside.git.Reference("refs/heads/pushed-by-token", false); err != nil {
		t.Errorf("push to a targeted repo didn't land: %v", err)
	}

	outsideTip := branchHash(t, outside, "main")
	for _, rq := range requests("/"+owner.name+"/"+outsideName, outsideTip) {
		if rr := send(rq.method, rq.path, rq.body); rr.Code != http.StatusForbidden {
			t.Errorf("%s outside the token's targets: got %d, want 403", rq.name, rr.Code)
		}
	}
	if _, err := outside.Reference("refs/heads/pushed-by-token", false); err == nil {
		t.Error("the token pushed to a repo outside its targets")
	}
}
