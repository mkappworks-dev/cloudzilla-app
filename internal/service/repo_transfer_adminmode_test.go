package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestRepoService_TransferInAdminMode_TheRecipientCanAccept(t *testing.T) {
	env := newRepoDirsEnv(t)
	ownerID, owner := env.seedUser(t)
	adminID, _ := env.seedUser(t)
	toID, to := env.seedUser(t)
	testutil.Exec(t, env.db, `UPDATE users SET is_superadmin = true WHERE id = $1`, adminID)
	repo := env.personalRepo(t, ownerID, owner, "rescued")

	ctx, _ := adminModeCtx(adminID)
	transfer, err := env.repos.TransferRepo(ctx, repo, adminID, to)
	if err != nil || transfer == nil {
		t.Fatalf("TransferRepo = %+v, %v; want an offer", transfer, err)
	}

	recipient := context.Background()
	incoming := func() int {
		t.Helper()
		in, err := env.repos.ListIncomingTransfers(recipient, toID)
		if err != nil {
			t.Fatal(err)
		}
		return len(in)
	}
	if incoming() != 1 {
		t.Fatal("the recipient doesn't see the administrator's offer")
	}
	testutil.Exec(t, env.db, `UPDATE users SET is_superadmin = false WHERE id = $1`, adminID)
	if incoming() != 0 {
		t.Error("the offer outlived the requester's superadmin role")
	}
	if _, err := env.repos.AcceptTransfer(recipient, transfer.ID, toID, transfer.FullName()); !errors.Is(err, service.ErrTransferNotFound) {
		t.Errorf("accept after the requester was demoted: %v, want ErrTransferNotFound", err)
	}
	testutil.Exec(t, env.db, `UPDATE users SET is_superadmin = true, suspended_at = NOW() WHERE id = $1`, adminID)
	if incoming() != 0 {
		t.Error("the offer outlived the requester's suspension")
	}
	testutil.Exec(t, env.db, `UPDATE users SET suspended_at = NULL WHERE id = $1`, adminID)
	if _, err := env.repos.AcceptTransfer(recipient, transfer.ID, toID, transfer.FullName()); err != nil {
		t.Fatalf("AcceptTransfer: %v", err)
	}
	env.wantUnder(t, repo.ID, to)
}

func TestRepoService_TransferInAdminMode_LapsesWhenTheOwnerChanges(t *testing.T) {
	env := newRepoDirsEnv(t)
	ownerID, owner := env.seedUser(t)
	adminID, _ := env.seedUser(t)
	toID, to := env.seedUser(t)
	testutil.Exec(t, env.db, `UPDATE users SET is_superadmin = true WHERE id = $1`, adminID)
	repo := env.personalRepo(t, ownerID, owner, "movedaway")
	ctx, _ := adminModeCtx(adminID)
	transfer, err := env.repos.TransferRepo(ctx, repo, adminID, to)
	if err != nil {
		t.Fatal(err)
	}
	org := env.coOwnedOrg(t, ownerID, adminID)
	if _, err := env.repos.TransferRepo(context.Background(), repo, ownerID, org.Name); err != nil {
		t.Fatalf("owner's own transfer: %v", err)
	}
	if _, err := env.repos.AcceptTransfer(context.Background(), transfer.ID, toID, transfer.FullName()); !errors.Is(err, service.ErrTransferNotFound) {
		t.Errorf("accept after the owner moved it: %v, want ErrTransferNotFound", err)
	}
}

// An owner who also is a superadmin offers as the owner, so losing the repository still ends the offer.
func TestRepoService_TransferByASuperadminOwner_IsAnOrdinaryOffer(t *testing.T) {
	env := newRepoDirsEnv(t)
	ownerID, owner := env.seedUser(t)
	_, to := env.seedUser(t)
	testutil.Exec(t, env.db, `UPDATE users SET is_superadmin = true WHERE id = $1`, ownerID)
	repo := env.personalRepo(t, ownerID, owner, "mine")
	ctx, st := adminModeCtx(ownerID)
	transfer, err := env.repos.TransferRepo(ctx, repo, ownerID, to)
	if err != nil {
		t.Fatal(err)
	}
	if transfer.ByAdmin || st.Used() {
		t.Errorf("ByAdmin = %v, admin mode used = %v; want neither", transfer.ByAdmin, st.Used())
	}
}

func TestRepoService_TransferIntoAnOrgOnlyInAdminMode(t *testing.T) {
	env := newRepoDirsEnv(t)
	ownerID, owner := env.seedUser(t)
	orgOwnerID, _ := env.seedUser(t)
	adminID, _ := env.seedUser(t)
	org := env.createOrg(t, orgOwnerID)
	repo := env.personalRepo(t, ownerID, owner, "adopted")

	if _, err := env.repos.TransferRepo(context.Background(), repo, ownerID, org.Name); err == nil {
		t.Fatal("a user moved a repository into an organization they don't own")
	}
	ctx, _ := adminModeCtx(adminID)
	if transfer, err := env.repos.TransferRepo(ctx, repo, adminID, org.Name); err != nil || transfer != nil {
		t.Fatalf("TransferRepo in admin mode = %+v, %v; want it moved at once", transfer, err)
	}
	env.wantUnder(t, repo.ID, org.Name)
}

func TestRepoService_TransferToASuspendedAccountIsRefused(t *testing.T) {
	env := newRepoDirsEnv(t)
	ownerID, owner := env.seedUser(t)
	toID, to := env.seedUser(t)
	testutil.Exec(t, env.db, `UPDATE users SET suspended_at = NOW() WHERE id = $1`, toID)
	repo := env.personalRepo(t, ownerID, owner, "unwanted")
	if _, err := env.repos.TransferRepo(context.Background(), repo, ownerID, to); !errors.Is(err, service.ErrUserSuspended) {
		t.Errorf("TransferRepo to a suspended account: %v, want ErrUserSuspended", err)
	}
}
