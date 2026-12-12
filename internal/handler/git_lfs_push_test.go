package handler_test

import (
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/router"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestGitReceivePack_RefusesAPointerToAnUnlinkedLFSObjectUntilItIsLinked(t *testing.T) {
	db := testutil.OpenTestDB(t)
	reposRoot := t.TempDir()
	cfg := &config.Config{
		Server: config.ServerConfig{BaseURL: "http://localhost:8080"},
		Auth:   config.AuthConfig{JWTSecret: testJWTSecret, JWTExpiry: 24 * time.Hour, CookieName: testCookieName},
		Git:    config.GitConfig{ReposRoot: reposRoot},
		LFS:    config.LFSConfig{Enabled: true, VerifyPointersOnPush: true, GCGrace: 24 * time.Hour},
	}
	stores := store.New(db)
	svcs := service.New(stores, cfg)
	h, err := router.New(svcs, cfg, fstest.MapFS{})
	if err != nil {
		t.Fatalf("router.New: %v", err)
	}
	r := seedRaceRepo(t, db, reposRoot)

	oid := strings.Repeat("ab", 32)
	pointer := "version https://git-lfs.github.com/spec/v1\noid sha256:" + oid + "\nsize 12\n"
	c := testutil.NewPushClient(t, r.git)
	tip := c.Commit(r.mainTip, map[string]string{"assets/big.bin": pointer}, "add pointer")
	cmd := &packp.Command{Name: mainRef, Old: r.mainTip, New: tip}

	status := receivePackOf(t, h, r, c.Pack(), cmd)[mainRef]
	if status == "" || status == "ok" || !strings.Contains(status, "assets/big.bin") || !strings.Contains(status, oid) {
		t.Fatalf("status = %q, want a refusal naming assets/big.bin and %s", status, oid)
	}
	assertRef(t, r, "main", r.mainTip)

	if err := stores.LFS.InsertAndLink(t.Context(), r.id, oid, 12); err != nil {
		t.Fatal(err)
	}
	if got := receivePackOf(t, h, r, c.Pack(), cmd)[mainRef]; got != "ok" {
		t.Fatalf("status after linking = %q, want ok", got)
	}
	assertRef(t, r, "main", tip)
}
