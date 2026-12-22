package service_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	gossh "golang.org/x/crypto/ssh"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func newDeployKeySvc(t *testing.T) (*service.DeployKeyService, int64) {
	t.Helper()
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	repoID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, suffix)
	svc := service.NewDeployKeyService(store.NewDeployKeyStore(db), store.NewSSHKeyStore(db))
	return svc, repoID
}

func generateTestPublicKey(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	sshPub, err := gossh.NewPublicKey(pub)
	if err != nil {
		t.Fatalf("convert to ssh key: %v", err)
	}
	return string(gossh.MarshalAuthorizedKey(sshPub))
}

func TestDeployKeyService_Add_AssignsID(t *testing.T) {
	svc, repoID := newDeployKeySvc(t)

	rawKey := generateTestPublicKey(t)
	key, err := svc.Add(context.Background(), repoID, "CI Deploy Key", rawKey, true)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if key.ID == 0 {
		t.Error("Add must return a deploy key with non-zero ID")
	}
	if key.Title != "CI Deploy Key" {
		t.Errorf("want title %q, got %q", "CI Deploy Key", key.Title)
	}
}

func TestDeployKeyService_List_ReturnsAddedKey(t *testing.T) {
	svc, repoID := newDeployKeySvc(t)

	rawKey := generateTestPublicKey(t)
	if _, err := svc.Add(context.Background(), repoID, "List Key", rawKey, false); err != nil {
		t.Fatalf("Add: %v", err)
	}

	keys, err := svc.List(context.Background(), repoID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(keys) == 0 {
		t.Error("List must return at least the key we added")
	}
}

func TestDeployKeyService_Delete_RemovesKey(t *testing.T) {
	svc, repoID := newDeployKeySvc(t)

	rawKey := generateTestPublicKey(t)
	key, err := svc.Add(context.Background(), repoID, "Delete Key", rawKey, true)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}

	if err := svc.Delete(context.Background(), key.ID, repoID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	keys, _ := svc.List(context.Background(), repoID)
	for _, k := range keys {
		if k.ID == key.ID {
			t.Error("deleted deploy key must not appear in List")
		}
	}
}

func TestDeployKeyService_Add_ReadOnly_StoresFlag(t *testing.T) {
	svc, repoID := newDeployKeySvc(t)

	rawKey := generateTestPublicKey(t)
	key, err := svc.Add(context.Background(), repoID, "ReadOnly Key", rawKey, true)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if !key.ReadOnly {
		t.Error("Add with readOnly=true must store ReadOnly=true")
	}
}

func TestDeployKeyService_Add_RefusesKeyOnAnotherRepo(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	firstID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, "first_"+suffix)
	secondID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, "second_"+suffix)
	svc := service.NewDeployKeyService(store.NewDeployKeyStore(db), store.NewSSHKeyStore(db))
	ctx := context.Background()
	rawKey := generateTestPublicKey(t)

	if _, err := svc.Add(ctx, firstID, "CI", rawKey, true); err != nil {
		t.Fatalf("Add to first repo: %v", err)
	}
	for _, repoID := range []int64{secondID, firstID} {
		_, err := svc.Add(ctx, repoID, "CI again", rawKey, false)
		if err == nil || err.Error() != "this key is already registered as a deploy key" {
			t.Errorf("Add to repo %d: got %v, want the already-registered error", repoID, err)
		}
	}
	if keys, _ := svc.List(ctx, secondID); len(keys) != 0 {
		t.Errorf("second repo has %d deploy keys, want 0", len(keys))
	}
}

// Rows from before the uniqueness check can share a fingerprint.
func TestDeployKeyService_AuthenticatePublicKey_LegacyDuplicatesPickOldest(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	firstID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, "first_"+suffix)
	secondID := testutil.SeedRepo(t, db, ownerID, "testuser_"+suffix, "second_"+suffix)
	svc := service.NewDeployKeyService(store.NewDeployKeyStore(db), store.NewSSHKeyStore(db))
	ctx := context.Background()
	rawKey := generateTestPublicKey(t)

	first, err := svc.Add(ctx, firstID, "CI", rawKey, true)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	testutil.Exec(t, db,
		`INSERT INTO deploy_keys (repo_id, title, fingerprint, public_key, read_only) VALUES ($1, 'dup', $2, $3, false)`,
		secondID, first.Fingerprint, rawKey)

	pub, _, _, _, err := gossh.ParseAuthorizedKey([]byte(rawKey))
	if err != nil {
		t.Fatalf("parse key: %v", err)
	}
	for range 3 {
		dk, err := svc.AuthenticatePublicKey(ctx, pub)
		if err != nil {
			t.Fatalf("AuthenticatePublicKey: %v", err)
		}
		if dk.ID != first.ID || dk.RepoID != firstID || !dk.ReadOnly {
			t.Fatalf("got key %d on repo %d (read_only=%v), want key %d on repo %d (read_only=true)",
				dk.ID, dk.RepoID, dk.ReadOnly, first.ID, firstID)
		}
	}
}
