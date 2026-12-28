package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// A week, so a pending transfer outlasts a weekly email digest.
const RepoTransferTTL = 7 * 24 * time.Hour

var ErrTransferNotFound = store.ErrTransferNotFound

// ErrTransferChanged: the repo was renamed or moved after the recipient was
// shown it, so accepting would hand them a name they never agreed to.
var ErrTransferChanged = errors.New("the repository was renamed or moved since you saw this transfer; review it again")

func (s *RepoService) WithTransferStore(transfers *store.RepoTransferStore) *RepoService {
	s.transfers = transfers
	return s
}

// newOwnerName resolves user first, as /{owner} does. A repo for another user only moves once they accept, so
// TransferRepo returns that pending transfer instead of moving anything.
func (s *RepoService) TransferRepo(ctx context.Context, repo *model.Repository, requestingUserID int64, newOwnerName string) (*model.RepoTransfer, error) {
	if !s.IsOwner(ctx, repo, requestingUserID) {
		return nil, fmt.Errorf("only the repo owner can transfer ownership")
	}
	newOwnerID, newOrgID, err := s.transferTarget(ctx, requestingUserID, newOwnerName)
	if err != nil {
		return nil, err
	}
	if newOwnerID == repo.OwnerID && newOrgID == repo.OrgID {
		return nil, fmt.Errorf("the repository already belongs to %s", newOwnerName)
	}
	if err := s.quota.CheckNewRepo(ctx, QuotaOwner{UserID: newOwnerID, OrgID: newOrgID}); err != nil {
		return nil, err
	}
	if newOwnerID != 0 && newOwnerID != requestingUserID {
		return s.offerTransfer(ctx, repo, requestingUserID, newOwnerID)
	}
	return nil, s.catchingUp(ctx, repo.ID, func() error {
		return s.moveRepo(ctx, repo, newOwnerName, repo.Name, func(move func() error) error {
			return s.repos.UpdateOwner(ctx, repo.ID, repo.OwnerName, repo.Name, newOwnerID, newOrgID, newOwnerName, move)
		})
	})
}

// catchingUp moves the pull requests that stood still because of a ban that the transfer lifts.
func (s *RepoService) catchingUp(ctx context.Context, repoID int64, transfer func() error) error {
	if s.bans == nil || s.catchUp == nil {
		return transfer()
	}
	before, err := s.bans.ListBans(ctx, repoID)
	if err != nil {
		return err
	}
	if err := transfer(); err != nil || len(before) == 0 {
		return err
	}
	concurrency.Go("transfer.catch_up", func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), afterPushTimeout)
		defer cancel()
		after, err := s.bans.ListBans(ctx, repoID)
		if err != nil {
			slog.Error("transfer: list bans failed", "repo_id", repoID, "error", err)
			return
		}
		repo, err := s.repos.GetByID(ctx, repoID)
		if err != nil {
			slog.Error("transfer: load repository failed", "repo_id", repoID, "error", err)
			return
		}
		for _, b := range before {
			if !slices.ContainsFunc(after, func(a model.RepoBan) bool { return a.UserID == b.UserID }) {
				s.catchUp(ctx, repo, b.UserID)
			}
		}
	})
	return nil
}

func (s *RepoService) transferTarget(ctx context.Context, requesterID int64, name string) (userID, orgID int64, err error) {
	user, err := s.users.GetByUsername(ctx, name)
	if err == nil {
		if user.Suspended() {
			return 0, 0, ErrUserSuspended
		}
		return user.ID, 0, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, 0, err
	}
	org, err := s.orgs.GetByName(ctx, name)
	if err != nil {
		return 0, 0, fmt.Errorf("new owner not found: %w", err)
	}
	if !s.isOrgOwner(ctx, org.ID, requesterID) && !adminmode.Override(ctx, requesterID) {
		return 0, 0, fmt.Errorf("only an owner of %s can transfer a repository into it", org.Name)
	}
	return 0, org.ID, nil
}

// The recipient's namespace is checked only on accept: refusing here would
// tell the requester whether the recipient holds a private repo of that name.
func (s *RepoService) offerTransfer(ctx context.Context, repo *model.Repository, requesterID, recipientID int64) (*model.RepoTransfer, error) {
	t := &model.RepoTransfer{
		RepoID:      repo.ID,
		RequesterID: requesterID,
		RecipientID: recipientID,
		ExpiresAt:   time.Now().Add(RepoTransferTTL),
		ByAdmin:     !s.ownsOrdinarily(ctx, repo, requesterID),
	}
	if err := s.transfers.Create(ctx, t, repo.OwnerName); err != nil {
		return nil, err
	}
	return s.transfers.GetPending(ctx, t.ID)
}

// offered is the owner/name the recipient was shown.
func (s *RepoService) AcceptTransfer(ctx context.Context, id, userID int64, offered string) (*model.Repository, error) {
	t, repo, err := s.incomingTransfer(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	if t.FullName() != offered {
		return nil, ErrTransferChanged
	}
	recipient, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	// The offer was checked against the quota of its day; the recipient may have filled it since.
	if err := s.quota.CheckNewRepo(ctx, QuotaOwner{UserID: userID}); err != nil {
		return nil, err
	}
	err = s.catchingUp(ctx, repo.ID, func() error {
		return s.moveRepo(ctx, repo, recipient.Username, repo.Name, func(move func() error) error {
			return s.transfers.Accept(ctx, t.ID, userID, repo.OwnerName, repo.Name, recipient.Username, move)
		})
	})
	if err != nil {
		return nil, err
	}
	return s.repos.GetByID(ctx, repo.ID)
}

func (s *RepoService) DeclineTransfer(ctx context.Context, id, userID int64) (*model.RepoTransfer, error) {
	t, err := s.transfers.GetPending(ctx, id)
	if err != nil {
		return nil, err
	}
	if t.RecipientID != userID {
		return nil, ErrTransferNotFound
	}
	return t, s.transfers.Delete(ctx, t.ID)
}

func (s *RepoService) CancelTransfer(ctx context.Context, repo *model.Repository, userID int64) (*model.RepoTransfer, error) {
	if !s.IsOwner(ctx, repo, userID) {
		return nil, fmt.Errorf("only the repo owner can cancel a transfer: %w", ErrForbidden)
	}
	t, err := s.transfers.GetPendingByRepo(ctx, repo.ID)
	if err != nil {
		return nil, err
	}
	return t, s.transfers.Delete(ctx, t.ID)
}

func (s *RepoService) PendingTransfer(ctx context.Context, repoID int64) (*model.RepoTransfer, error) {
	return s.transfers.GetPendingByRepo(ctx, repoID)
}

func (s *RepoService) ListIncomingTransfers(ctx context.Context, userID int64) ([]model.RepoTransfer, error) {
	all, err := s.transfers.ListPendingForRecipient(ctx, userID)
	if err != nil {
		return nil, err
	}
	live := make([]model.RepoTransfer, 0, len(all))
	for _, t := range all {
		if _, _, err := s.incomingTransfer(ctx, t.ID, userID); err == nil {
			live = append(live, t)
		}
	}
	return live, nil
}

// A transfer whose requester lost the right to offer it has lapsed: the repository, or for an administrator's offer the
// superadmin role.
func (s *RepoService) incomingTransfer(ctx context.Context, id, userID int64) (*model.RepoTransfer, *model.Repository, error) {
	t, err := s.transfers.GetPending(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if t.RecipientID != userID {
		return nil, nil, ErrTransferNotFound
	}
	repo, err := s.repos.GetByID(ctx, t.RepoID)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !s.stillOffers(ctx, t, repo) {
		return nil, nil, ErrTransferNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	return t, repo, nil
}

// Never asks for admin mode: this runs in the recipient's request.
func (s *RepoService) stillOffers(ctx context.Context, t *model.RepoTransfer, repo *model.Repository) bool {
	if s.ownsOrdinarily(ctx, repo, t.RequesterID) {
		return true
	}
	if !t.ByAdmin {
		return false
	}
	requester, err := s.users.GetByID(ctx, t.RequesterID)
	return err == nil && requester.IsSuperadmin && !requester.Suspended()
}

func (s *RepoService) moveRepo(ctx context.Context, repo *model.Repository, newOwnerName, newName string, update func(move func() error) error) error {
	if err := ValidateName(newOwnerName); err != nil {
		return fmt.Errorf("%w: owner %q", ErrInvalidRepoPath, newOwnerName)
	}

	oldGitDir, _ := repoDirs(s.cfg.ReposRoot, repo.OwnerName, repo.Name)
	oldWikiDir, err := s.ownWikiDir(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		return err
	}
	newGitDir, newWikiDir := repoDirs(s.cfg.ReposRoot, newOwnerName, newName)
	// os.Rename refuses an existing dir, but a repo without a wiki skips the
	// wiki move and would pick up whatever wiki waits at the new path.
	if pathTakenByOther(newGitDir, oldGitDir) || pathTakenByOther(newWikiDir, repoWikiDir(s.cfg.ReposRoot, repo)) {
		return ErrRepoNameTaken
	}
	if held, err := s.repos.NameHeld(ctx, newOwnerName, wikiPartner(newName)); err != nil {
		return err
	} else if held {
		return ErrRepoNameTaken
	}

	moves := []dirMove{{from: oldGitDir, to: newGitDir}}
	if oldWikiDir != "" {
		moves = append(moves, dirMove{from: oldWikiDir, to: newWikiDir})
	}
	var moved []dirMove
	move := func() (err error) {
		if err := os.MkdirAll(filepath.Dir(newGitDir), 0755); err != nil {
			return fmt.Errorf("create owner dir: %w", err)
		}
		if moved, err = renameDirs(moves); err != nil {
			return fmt.Errorf("move git dir: %w", err)
		}
		// renameDirs skips a missing source, and a missing git dir means repo is a
		// stale read: another request has moved or deleted it since.
		if len(moved) == 0 || moved[0].from != oldGitDir {
			return ErrRepoChanged
		}
		return nil
	}

	if err := update(move); err != nil {
		revertDirs(moved)
		return repoNameErr("update repo path", err)
	}
	if s.afterMove != nil {
		old := *repo
		concurrency.Go("repo.after_move", func() { s.afterMove(old) })
	}
	return nil
}

func repoWikiDir(root string, repo *model.Repository) string {
	_, wikiDir := repoDirs(root, repo.OwnerName, repo.Name)
	return wikiDir
}
