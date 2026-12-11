package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// ErrInvalidBlob is returned for a blob that is not a git object ID.
var ErrInvalidBlob = errors.New("blob must be a git object id")

var blobPattern = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// FileViewState is how a file's content stands against the viewer's mark.
type FileViewState int

const (
	FileUnmarked FileViewState = iota
	FileViewed
	FileChanged
)

// FileViewBlob is the blob a viewed mark on f is keyed by: the new side's, or the old side's for a deleted file.
// It is empty for a file with neither (a submodule), which cannot be marked.
func FileViewBlob(f FileDiff) string {
	if f.IsDelete || f.NewBlob.IsZero() {
		if f.OldBlob.IsZero() {
			return ""
		}
		return f.OldBlob.String()
	}
	return f.NewBlob.String()
}

// FileViewStateOf compares f's current blob with the blob the viewer marked at its path. The same blob after a rebase
// stays viewed because only content is compared.
func FileViewStateOf(f FileDiff, marks map[string]string) FileViewState {
	marked, ok := marks[f.DisplayPath()]
	if !ok {
		return FileUnmarked
	}
	if marked == FileViewBlob(f) {
		return FileViewed
	}
	return FileChanged
}

// PullFileViewService records which files of a pull request each user has marked viewed.
type PullFileViewService struct {
	views *store.PullFileViewStore
	pulls *store.PullStore
	repos *store.RepoStore
}

func NewPullFileViewService(views *store.PullFileViewStore, pulls *store.PullStore, repos *store.RepoStore) *PullFileViewService {
	return &PullFileViewService{views: views, pulls: pulls, repos: repos}
}

// Mark stores blob, the content the page rendered, as viewed. It is never read back from the repository, so a stale
// page marks the content its reader saw and a newer push still shows as changed. It changes nothing in the repository,
// so it applies in any pull request state.
func (s *PullFileViewService) Mark(ctx context.Context, owner, repoName string, number int, userID int64, path, blob string) error {
	if !blobPattern.MatchString(blob) {
		return ErrInvalidBlob
	}
	pullID, err := s.pullID(ctx, owner, repoName, number)
	if err != nil {
		return err
	}
	return s.views.Upsert(ctx, userID, pullID, path, blob)
}

func (s *PullFileViewService) Unmark(ctx context.Context, owner, repoName string, number int, userID int64, path string) error {
	pullID, err := s.pullID(ctx, owner, repoName, number)
	if err != nil {
		return err
	}
	return s.views.Delete(ctx, userID, pullID, path)
}

// Marks returns the user's marks on the pull request as path -> blob.
func (s *PullFileViewService) Marks(ctx context.Context, pullID, userID int64) (map[string]string, error) {
	return s.views.ListByUser(ctx, userID, pullID)
}

func (s *PullFileViewService) pullID(ctx context.Context, owner, repoName string, number int) (int64, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return 0, fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, number)
	if err != nil {
		return 0, fmt.Errorf("pull request not found: %w", err)
	}
	return pr.ID, nil
}
