package gittransport

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/objfile"
)

const (
	// Room for a small change to a few of the largest files allowed: each is stored whole.
	storeFactor = 4
	// Real histories take far less than this many times their pack as loose objects.
	maxStoreRatio = 100
)

// NoRoomError says that only Left bytes may still be stored, for the Reason the client is told.
type NoRoomError struct {
	Left   int64
	Reason error
}

func (e *NoRoomError) Error() string { return e.Reason.Error() }
func (e *NoRoomError) Unwrap() error { return e.Reason }

func (l PackLimits) reserve(ctx context.Context, bytes int64) (done func(), err error) {
	if l.Reserve == nil {
		return func() {}, nil
	}
	return l.Reserve(ctx, bytes)
}

// StoreLoose stores the objects that read returns in the objects directory of a repository, or none if they take more
// space than there is. received is the size of what they come from.
func StoreLoose(ctx context.Context, objects string, limits PackLimits, received func() (int64, error), hashes []plumbing.Hash,
	read func(plumbing.Hash) (plumbing.EncodedObject, error)) error {
	return storeStaged(ctx, objects, limits, received, func(put func(plumbing.EncodedObject) error) error {
		for _, h := range hashes {
			if err := ctx.Err(); err != nil {
				return err
			}
			obj, err := read(h)
			if err != nil {
				return err
			}
			if err := put(obj); err != nil {
				return err
			}
		}
		return nil
	})
}

func storeStaged(ctx context.Context, objects string, limits PackLimits, received func() (int64, error), all func(put func(plumbing.EncodedObject) error) error) error {
	stage := &looseStage{objects: objects, room: math.MaxInt64, limits: limits, received: received}
	defer stage.discard()
	// More than there can be, to hear how much is left.
	done, err := limits.reserve(ctx, math.MaxInt64)
	if errors.As(err, &stage.noRoom) {
		stage.room = stage.noRoom.Left
	} else if err != nil {
		return err
	} else {
		done()
	}
	if err := all(stage.put); err != nil {
		return err
	}
	if done, err = limits.reserve(ctx, stage.bytes); err != nil {
		return err
	}
	defer done()
	return stage.publish()
}

// looseStage writes loose objects next to the packs, each under the name of an unfinished one, and moves them into place
// once all of them fit.
type looseStage struct {
	objects, prefix string
	limits          PackLimits
	received        func() (int64, error)
	room            int64
	noRoom          *NoRoomError
	hashes          []plumbing.Hash
	bytes           int64
}

func (s *looseStage) put(obj plumbing.EncodedObject) error {
	h := obj.Hash()
	if _, err := os.Lstat(s.path(h)); err == nil {
		return nil
	}
	if s.prefix == "" {
		if err := s.start(); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(s.staged(h), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		// A pack can hold an object twice.
		return nil
	}
	if err != nil {
		return err
	}
	s.hashes = append(s.hashes, h)
	err = writeLoose(io.MultiWriter(s, f), obj)
	return errors.Join(err, f.Close())
}

func (s *looseStage) start() error {
	dir := filepath.Join(s.objects, "pack")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, tmpPackPattern)
	if err != nil {
		return err
	}
	s.prefix = f.Name()
	return f.Close()
}

func (s *looseStage) Write(p []byte) (int, error) {
	s.bytes += int64(len(p))
	if s.bytes > s.room {
		return 0, s.noRoom
	}
	if s.limits.ObjectBytes > 0 && s.bytes > times(storeFactor, s.limits.ObjectBytes) {
		received, err := s.received()
		if err != nil {
			return 0, err
		}
		if s.bytes > s.limits.mayStore(received) {
			return 0, &PackLimitError{Limit: s.limits.ObjectBytes, kind: limitStored}
		}
	}
	return len(p), nil
}

func (s *looseStage) publish() error {
	for _, h := range s.hashes {
		to := s.path(h)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := publishPackFile(s.staged(h), to); err != nil {
			return err
		}
	}
	return nil
}

func (s *looseStage) discard() {
	if s.prefix == "" {
		return
	}
	left := []string{s.prefix}
	for _, h := range s.hashes {
		left = append(left, s.staged(h))
	}
	for _, path := range left {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("gittransport: temporary object left behind", "error", err)
		}
	}
}

func (s *looseStage) path(h plumbing.Hash) string {
	hex := h.String()
	return filepath.Join(s.objects, hex[:2], hex[2:])
}

func (s *looseStage) staged(h plumbing.Hash) string { return s.prefix + "_" + h.String() }

func writeLoose(w io.Writer, obj plumbing.EncodedObject) (err error) {
	r, err := obj.Reader()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	out := objfile.NewWriter(w)
	defer func() { err = errors.Join(err, out.Close()) }()
	if err := out.WriteHeader(obj.Type(), obj.Size()); err != nil {
		return err
	}
	_, err = io.Copy(out, r)
	return err
}

func (l PackLimits) mayStore(received int64) int64 {
	if l.ObjectBytes <= 0 {
		return math.MaxInt64
	}
	return max(times(storeFactor, l.ObjectBytes), times(maxStoreRatio, received))
}

func (t *packTable) looseBound() (bytes int64) {
	for i := range t.n {
		// zlib adds less than a thousandth to what it can't compress; the rest is its own header and the object's.
		n := t.at(i).size
		bytes += n + n>>10 + 64
	}
	return bytes
}
