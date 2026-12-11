package handler_test

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestGitUploadPack_FailureHidesTheError(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	h := newAPIRouterAt(t, db, reposRoot)
	r := seedRaceRepo(t, db, reposRoot)

	req := packp.NewUploadPackRequest()
	req.Wants = []plumbing.Hash{missingCommit}
	var body bytes.Buffer
	if err := req.UploadRequest.Encode(&body); err != nil {
		t.Fatalf("encode request: %v", err)
	}
	hr := httptest.NewRequest(http.MethodPost, r.path+"/git-upload-pack", &body)
	hr.Header.Set("Content-Type", "application/x-git-upload-pack-request")
	hr.Header.Set("Authorization", "Bearer "+r.owner.token)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, hr)

	if rr.Code != http.StatusInternalServerError || rr.Body.String() != "upload-pack failed\n" {
		t.Errorf("got %d %q, want 500 \"upload-pack failed\"", rr.Code, rr.Body.String())
	}
}
