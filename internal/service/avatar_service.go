package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/avatar"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrNotOrgOwner         = errors.New("only org owners can change the organization's picture")
	ErrStorageUnconfigured = errors.New("avatar storage is not configured")
)

const avatarCleanupTimeout = 10 * time.Second

// Keys carry the content hash, so an object never changes once written.
type AvatarService struct {
	users   *store.UserStore
	orgs    *store.OrgStore
	avatars *store.AvatarStore
	isOwner func(ctx context.Context, orgID, userID int64) bool
	backend storage.Backend
}

func NewAvatarService(users *store.UserStore, orgs *store.OrgStore, avatars *store.AvatarStore, orgSvc *OrgService) *AvatarService {
	return &AvatarService{users: users, orgs: orgs, avatars: avatars, isOwner: orgSvc.IsOwner}
}

// WithBackend must be called before the service handles a request.
func (s *AvatarService) WithBackend(b storage.Backend) *AvatarService {
	s.backend = b
	return s
}

func (s *AvatarService) Backend() storage.Backend { return s.backend }

func (s *AvatarService) SetUserAvatar(ctx context.Context, userID int64, r io.Reader) (string, error) {
	return s.set(ctx, "user", userID, r, s.users.SwapAvatarKey)
}

func (s *AvatarService) RemoveUserAvatar(ctx context.Context, userID int64) error {
	return s.remove(ctx, "user", userID, s.users.SwapAvatarKey)
}

func (s *AvatarService) SetOrgAvatar(ctx context.Context, orgID, actorID int64, r io.Reader) (string, error) {
	if !s.isOwner(ctx, orgID, actorID) {
		return "", ErrNotOrgOwner
	}
	return s.set(ctx, "org", orgID, r, s.orgs.SwapAvatarKey)
}

func (s *AvatarService) RemoveOrgAvatar(ctx context.Context, orgID, actorID int64) error {
	if !s.isOwner(ctx, orgID, actorID) {
		return ErrNotOrgOwner
	}
	return s.remove(ctx, "org", orgID, s.orgs.SwapAvatarKey)
}

type swapFunc func(ctx context.Context, id int64, key string) (string, error)

func avatarOwner(kind string, id int64) string { return fmt.Sprintf("%s:%d", kind, id) }

// set writes the object before the row points at it, so a reader never sees a
// key without its object. The owner lock keeps a concurrent change from
// deleting that object in between: keys repeat for the same image.
func (s *AvatarService) set(ctx context.Context, kind string, id int64, r io.Reader, swap swapFunc) (string, error) {
	if s.backend == nil {
		return "", ErrStorageUnconfigured
	}
	img, err := avatar.Process(r)
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("avatars/%s/%d/%s.%s", kind, id, img.SHA256, img.Ext)
	var stored bool
	var old string
	err = s.avatars.WithOwnerLock(ctx, avatarOwner(kind, id), func(ctx context.Context) error {
		if err := s.backend.Put(ctx, key, bytes.NewReader(img.Data), int64(len(img.Data))); err != nil {
			return err
		}
		stored = true
		var err error
		old, err = swap(ctx, id, key)
		return err
	})
	if err != nil {
		if stored {
			s.deleteUnused(ctx, kind, id, key)
		}
		return "", err
	}
	if old != key {
		s.deleteUnused(ctx, kind, id, old)
	}
	return key, nil
}

func (s *AvatarService) remove(ctx context.Context, kind string, id int64, swap swapFunc) error {
	var old string
	err := s.avatars.WithOwnerLock(ctx, avatarOwner(kind, id), func(ctx context.Context) error {
		var err error
		old, err = swap(ctx, id, "")
		return err
	})
	if err != nil {
		return err
	}
	s.deleteUnused(ctx, kind, id, old)
	return nil
}

// deleteUnused runs after the row change has ended, because a delete before a commit that fails would break the avatar.
// The lock is free in between, so it checks again that no upload of the same image has pointed the row back at key.
func (s *AvatarService) deleteUnused(ctx context.Context, kind string, id int64, key string) {
	if key == "" || s.backend == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), avatarCleanupTimeout)
	defer cancel()
	err := s.avatars.WithOwnerLock(ctx, avatarOwner(kind, id), func(ctx context.Context) error {
		inUse, err := s.avatars.KeyInUse(ctx, kind, id, key)
		if err != nil || inUse {
			return err
		}
		return s.backend.Delete(ctx, key)
	})
	if err != nil {
		slog.Warn("avatar: delete object failed; leaving an orphan", "key", key, "error", err)
	}
}

// KeyInUse reports whether a user or org still points at key, so a request
// for an unknown key never reaches the backend.
func (s *AvatarService) KeyInUse(ctx context.Context, kind string, id int64, key string) (bool, error) {
	return s.avatars.KeyInUse(ctx, kind, id, key)
}

// DeleteObject logs a failure instead of returning it: the row no longer
// points at key, so a leftover object is an orphan, not a broken avatar.
func (s *AvatarService) DeleteObject(ctx context.Context, key string) {
	if key == "" || s == nil || s.backend == nil {
		return
	}
	if err := s.backend.Delete(context.WithoutCancel(ctx), key); err != nil {
		slog.Warn("avatar: delete object failed; leaving an orphan", "key", key, "error", err)
	}
}

// Avatars are decoration, so a failed lookup logs and returns an empty map: the page falls back to initials.
func (s *AvatarService) KeysByOwnerName(ctx context.Context, names ...string) map[string]string {
	seen := make(map[string]bool, len(names))
	unique := make([]string, 0, len(names))
	for _, n := range names {
		if n != "" && !seen[n] {
			seen[n] = true
			unique = append(unique, n)
		}
	}
	keys, err := s.users.AvatarKeysByOwnerName(ctx, unique)
	if err != nil {
		slog.Warn("avatar: look up keys", "error", err)
		return map[string]string{}
	}
	return keys
}
