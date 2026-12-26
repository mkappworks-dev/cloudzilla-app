package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// ErrRepoNameTaken also covers a directory on disk with no row, so a create
// cannot tell the two apart.
var ErrRepoNameTaken = errors.New("a repository with that name already exists")

var ErrRepoChanged = store.ErrRepoChanged

// ErrRepoNameReserved: repo <x>.wiki's git dir would be repo <x>'s wiki dir.
var ErrRepoNameReserved = errors.New("names ending in .wiki are reserved for wikis")

const wikiSuffix = ".wiki"

// Case-insensitive because the filesystem may be.
func isWikiName(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), wikiSuffix)
}

// Git access keeps using ValidateName: repos created before the reservation still need to be reachable.
func ValidateRepoName(name string) error {
	if err := ValidateName(name); err != nil {
		return err
	}
	if isWikiName(name) {
		return ErrRepoNameReserved
	}
	return nil
}

// wikiPartner is the name whose dirs overlap name's: <x> and <x>.wiki.
func wikiPartner(name string) string {
	if isWikiName(name) {
		return name[:len(name)-len(wikiSuffix)]
	}
	return name + wikiSuffix
}

// Every lifecycle step moves both dirs together: a wiki left behind is served
// to the next repo that takes the name.
func repoDirs(root, owner, name string) (gitDir, wikiDir string) {
	base := filepath.Join(root, owner, name)
	return base + ".git", base + ".wiki.git"
}

// ownWikiDir is "" when a repo named <name>.wiki, possible only from before
// the reservation, holds owner/name's wiki path as its git dir (or will on
// restore): owner/name must then neither serve nor move that path.
func (s *RepoService) ownWikiDir(ctx context.Context, owner, name string) (string, error) {
	held, err := s.repos.NameHeld(ctx, owner, name+wikiSuffix)
	if err != nil || held {
		return "", err
	}
	_, wikiDir := repoDirs(s.cfg.ReposRoot, owner, name)
	return wikiDir, nil
}

// WikiEnabled fails closed when the wiki path cannot be checked.
func (s *RepoService) WikiEnabled(ctx context.Context, repo *model.Repository) bool {
	if !repo.AllowWiki {
		return false
	}
	wikiDir, err := s.ownWikiDir(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		slog.Error("check wiki path", "repo_id", repo.ID, "error", err)
		return false
	}
	return wikiDir != ""
}

// A path that cannot be checked counts as taken.
func pathTaken(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

// path being own counts as free, as when only the case of a name changes on a case-insensitive filesystem.
func pathTakenByOther(path, own string) bool {
	pi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		return true
	}
	oi, err := os.Lstat(own)
	return err != nil || !os.SameFile(pi, oi)
}

// claimRepo reserves owner/name for a new row. os.Mkdir fails on an existing
// path, so the row never adopts data an earlier holder of the name left on
// disk; the wiki path is checked too because wikis are created lazily.
func claimRepo(ctx context.Context, repos *store.RepoStore, root, owner, name string) (string, error) {
	if err := ValidateName(owner); err != nil {
		return "", fmt.Errorf("%w: owner %q", ErrInvalidRepoPath, owner)
	}
	if isWikiName(name) {
		return "", ErrRepoNameReserved
	}
	if _, err := repos.GetByOwnerName(ctx, owner, name); err == nil {
		return "", ErrRepoNameTaken
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if held, err := repos.NameHeld(ctx, owner, wikiPartner(name)); err != nil {
		return "", err
	} else if held {
		return "", ErrRepoNameTaken
	}
	gitDir, wikiDir := repoDirs(root, owner, name)
	if err := os.MkdirAll(filepath.Dir(gitDir), 0o755); err != nil {
		return "", fmt.Errorf("create owner dir: %w", err)
	}
	// Unlike pathTaken, an unreadable path is an error here: Fork retries on
	// ErrRepoNameTaken and would otherwise never stop.
	if _, err := os.Lstat(wikiDir); err == nil {
		return "", ErrRepoNameTaken
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("check wiki dir: %w", err)
	}
	if err := os.Mkdir(gitDir, 0o755); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", ErrRepoNameTaken
		}
		return "", fmt.Errorf("create repo dir: %w", err)
	}
	return gitDir, nil
}

// Handlers show ErrRepoNameTaken's message, so it is returned unwrapped.
func repoNameErr(op string, err error) error {
	if errors.Is(err, store.ErrRepoNameInUse) {
		return ErrRepoNameTaken
	}
	return fmt.Errorf("%s: %w", op, err)
}

// It ignores the request's cancellation: a row left behind would outlive its directory.
func abandonNewRepo(ctx context.Context, repos *store.RepoStore, repoID int64, gitDir string) {
	if repoID != 0 {
		if err := repos.DeleteByID(context.WithoutCancel(ctx), repoID); err != nil {
			slog.Error("delete row of failed repo create", "repo_id", repoID, "error", err)
		}
	}
	if err := os.RemoveAll(gitDir); err != nil {
		slog.Error("remove dir of failed repo create", "path", gitDir, "error", err)
	}
}

// endFill lets the owner be renamed again. On failure the lease runs out by itself.
func endFill(ctx context.Context, repos *store.RepoStore, repoID int64) {
	if err := repos.EndFill(context.WithoutCancel(ctx), repoID); err != nil {
		slog.Error("end repo fill", "repo_id", repoID, "error", err)
	}
}

func deletedSuffix(now time.Time) string {
	return ".deleted." + strconv.FormatInt(now.Unix(), 10)
}

type dirMove struct{ from, to string }

func movesAside(suffix string, dirs ...string) []dirMove {
	moves := make([]dirMove, len(dirs))
	for i, dir := range dirs {
		moves[i] = dirMove{from: dir, to: dir + suffix}
	}
	return moves
}

// os.Rename refuses to replace an existing directory, so no move lands on another repo.
func renameDirs(moves []dirMove) ([]dirMove, error) {
	var done []dirMove
	for _, m := range moves {
		if err := os.Rename(m.from, m.to); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			revertDirs(done)
			return nil, fmt.Errorf("move %s: %w", filepath.Base(m.from), err)
		}
		done = append(done, m)
	}
	return done, nil
}

// ownerDirs moves every repo, wiki and trashed copy of an owner with one rename. It fails when something else holds the
// new path.
func ownerDirs(root, oldName, newName string) (store.OwnerDirs, error) {
	oldDir, newDir := filepath.Join(root, oldName), filepath.Join(root, newName)
	if pathTakenByOther(newDir, oldDir) {
		// An account that was deleted leaves its emptied directory; Remove fails on any other.
		if fi, err := os.Lstat(newDir); err != nil || !fi.IsDir() || os.Remove(newDir) != nil {
			return store.OwnerDirs{}, fmt.Errorf("directory %s: %w", newName, fs.ErrExist)
		}
	}
	var moved []dirMove
	return store.OwnerDirs{
		Move: func() (err error) {
			moved, err = renameDirs([]dirMove{{from: oldDir, to: newDir}})
			return err
		},
		Undo: func() { revertDirs(moved) },
	}, nil
}

// putBackOwnerDir undoes the move of a rename that never committed. A repository created under the old name since then
// already made the directory again, so entries go back one by one, and none is overwritten.
func putBackOwnerDir(root, from, to string) error {
	oldDir, newDir := filepath.Join(root, from), filepath.Join(root, to)
	if !pathTaken(newDir) {
		return nil
	}
	if !pathTakenByOther(oldDir, newDir) {
		return os.Rename(newDir, oldDir)
	}
	entries, err := os.ReadDir(newDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if pathTaken(filepath.Join(oldDir, e.Name())) {
			return fmt.Errorf("%s exists in both %s and %s", e.Name(), from, to)
		}
		if err := os.Rename(filepath.Join(newDir, e.Name()), filepath.Join(oldDir, e.Name())); err != nil {
			return err
		}
	}
	return os.Remove(newDir)
}

// Call before anything serves repositories.
func (s *RepoService) RepairOwnerMoves(ctx context.Context) error {
	return s.repos.RepairOwnerMoves(ctx, func(from, to string) error { return putBackOwnerDir(s.cfg.ReposRoot, from, to) })
}

// A move that cannot be reverted leaves the dir at its aside path, where
// nothing serves it.
func revertDirs(done []dirMove) {
	for i := len(done) - 1; i >= 0; i-- {
		if err := os.Rename(done[i].to, done[i].from); err != nil {
			slog.Error("revert repo dir move failed", "from", done[i].to, "to", done[i].from, "error", err)
		}
	}
}

// deletedCopySuffix finds the copy r's soft delete moved aside, never another
// holder's copy of the same name. Rows deleted before deleted_at took the
// rename's clock were stamped by the DB's, which may put deleted_at in the
// second before or after the suffix's.
func deletedCopySuffix(root string, r model.Repository) (string, bool) {
	if r.DeletedAt == nil {
		return "", false
	}
	gitDir, wikiDir := repoDirs(root, r.OwnerName, r.Name)
	for _, at := range []time.Time{*r.DeletedAt, r.DeletedAt.Add(-time.Second), r.DeletedAt.Add(time.Second)} {
		suffix := deletedSuffix(at)
		if pathTaken(gitDir+suffix) || pathTaken(wikiDir+suffix) {
			return suffix, true
		}
	}
	return "", false
}

func removeDeletedCopy(root string, r model.Repository) {
	suffix, ok := deletedCopySuffix(root, r)
	if !ok {
		return
	}
	gitDir, wikiDir := repoDirs(root, r.OwnerName, r.Name)
	removeDirs(gitDir+suffix, wikiDir+suffix)
}

// removeStrandedWiki removes the wiki a soft delete from before wikis moved
// with their repo left at the live path, once no row holds the name: nothing
// can restore it then, and it would refuse every new claim on the name.
func (s *RepoService) removeStrandedWiki(ctx context.Context, owner, name string) {
	wikiDir, err := s.ownWikiDir(ctx, owner, name)
	if err != nil {
		slog.Warn("check stranded wiki", "owner", owner, "name", name, "error", err)
		return
	}
	if wikiDir == "" || !pathTaken(wikiDir) {
		return
	}
	held, err := s.repos.NameHeld(ctx, owner, name)
	if err != nil {
		slog.Warn("check stranded wiki", "owner", owner, "name", name, "error", err)
		return
	}
	if !held {
		removeDirs(wikiDir)
	}
}

func removeDirs(dirs ...string) {
	for _, dir := range dirs {
		if err := os.RemoveAll(dir); err != nil {
			slog.Warn("remove repo dir failed", "path", dir, "error", err)
		}
	}
}

// deleteOwner's row delete cascades to every personal repo ownerID owns, so their dirs are moved aside first and put back
// if it fails. The copies of soft-deleted repos go too, since no row is left to restore or purge them.
func (s *RepoService) DeleteWithOwner(ctx context.Context, ownerID int64, deleteOwner func(livePersonalIDs []int64) error) error {
	repos, err := s.repos.ListAllByOwnerID(ctx, ownerID)
	if err != nil {
		return err
	}
	var softDeleted []model.Repository
	var dirs []string
	var live []int64
	for _, r := range repos {
		if r.DeletedAt != nil {
			softDeleted = append(softDeleted, r)
			continue
		}
		gitDir, wikiDir := repoDirs(s.cfg.ReposRoot, r.OwnerName, r.Name)
		dirs = append(dirs, gitDir, wikiDir)
		live = append(live, r.ID)
	}

	moved, err := renameDirs(movesAside(deletedSuffix(time.Now()), dirs...))
	if err != nil {
		return fmt.Errorf("move repos aside: %w", err)
	}
	if err := deleteOwner(live); err != nil {
		revertDirs(moved)
		return err
	}
	for _, m := range moved {
		removeDirs(m.to)
	}
	s.RemoveDeletedCopies(ctx, softDeleted)
	return nil
}

// Call once the repos' rows are gone: no restore or purge will ever reach these copies.
func (s *RepoService) RemoveDeletedCopies(ctx context.Context, repos []model.Repository) {
	for _, r := range repos {
		removeDeletedCopy(s.cfg.ReposRoot, r)
		s.removeStrandedWiki(ctx, r.OwnerName, r.Name)
	}
}
