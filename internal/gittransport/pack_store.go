package gittransport

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// The name go-git gives a pack it is still writing: a backup leaves it out.
const tmpPackPattern = "tmp_pack_*"

func IsUnfinishedPack(gitDir, path string) bool {
	return strings.HasPrefix(filepath.Base(path), "tmp_pack_") && filepath.Dir(path) == filepath.Join(gitDir, "objects", "pack")
}

// DECISION(pack-limits): every pack that comes in goes through LimitPacks or receivePack, so that git.max_object_bytes
// holds everywhere. Remove only if go-git applies the same limit itself.

func LimitPacks(ctx context.Context, s storage.Storer, limits PackLimits) (storage.Storer, error) {
	fs, ok := s.(*filesystem.Storage)
	if !ok {
		return nil, fmt.Errorf("%T can't take a limited pack", s)
	}
	return &limitedStorage{Storage: fs, ctx: ctx, limits: limits}, nil
}

type limitedStorage struct {
	*filesystem.Storage
	ctx    context.Context
	limits PackLimits
}

func (s *limitedStorage) PackfileWriter() (io.WriteCloser, error) {
	dir := packDir(s.Storage)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, tmpPackPattern)
	if err != nil {
		return nil, err
	}
	return &packWriter{s: s, dir: dir, f: f, scan: newPackScanner(s.limits)}, nil
}

func packDir(s *filesystem.Storage) string {
	return filepath.Join(s.Filesystem().Root(), "objects", "pack")
}

func PackDir(s storer.Storer) string {
	if fs, ok := s.(*filesystem.Storage); ok {
		return packDir(fs)
	}
	return ""
}

type packWriter struct {
	s      *limitedStorage
	dir    string
	f      *os.File
	scan   *packScanner
	failed error
}

func (w *packWriter) Write(p []byte) (int, error) {
	if w.failed != nil {
		return 0, w.failed
	}
	w.failed = spool(w.f, w.scan, p)
	if w.failed != nil {
		return 0, w.failed
	}
	return len(p), nil
}

func spool(f io.Writer, scan *packScanner, p []byte) error {
	before := scan.consumed
	if _, err := scan.Write(p); err != nil {
		return err
	}
	_, err := f.Write(p[:scan.consumed-before])
	return err
}

func (w *packWriter) Close() error {
	defer func() {
		w.scan.Close()
		_ = w.f.Close()
		if err := os.Remove(w.f.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("gittransport: temporary pack left behind", "error", err)
		}
	}()
	switch {
	case w.failed != nil:
		return w.failed
	case w.scan.consumed == 0:
		return nil
	}
	if err := w.scan.finish(); err != nil {
		return err
	}
	res := newPackResolver(w.s.ctx, w.f, w.scan, w.s.limits.Account)
	if err := res.run(); err != nil {
		return err
	}
	if res.costly {
		return storeStaged(w.s.ctx, filepath.Dir(w.dir), w.s.limits, w.scan.received, res.storeAll)
	}
	done, err := w.s.limits.reserve(w.s.ctx, w.scan.consumed+indexSize(w.scan.entries.n))
	if err != nil {
		return err
	}
	defer done()
	return w.save()
}

func newPackResolver(ctx context.Context, pack io.ReaderAt, scan *packScanner, account int64) *packResolver {
	return &packResolver{object: newObjectHasher(), ctx: ctx, account: account, pack: pack, entries: &scan.entries, max: scan.max, maxHeld: maxHeldBases, maxRebuilt: times(rebuildFactor, scan.mayUnpackTo())}
}

func (r *packResolver) storeAll(put func(plumbing.EncodedObject) error) error {
	r.store = func(e *packEntry, data []byte) error {
		return put(&packedObject{e: *e, data: data, pack: r.pack})
	}
	return r.run()
}

func (w *packWriter) save() error {
	base := filepath.Join(w.dir, "pack-"+w.scan.checksum.String())
	// The index first: a reader looks for packs, and expects one to have its index.
	if err := w.writeIndex(base + ".idx"); err != nil {
		return err
	}
	if err := w.f.Sync(); err != nil {
		return err
	}
	if err := publishPackFile(w.f.Name(), base+".pack"); err != nil {
		return err
	}
	w.s.Reindex()
	return nil
}

func (w *packWriter) writeIndex(path string) error {
	f, err := os.CreateTemp(w.dir, "tmp_pack_idx_*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if err := encodeIndex(f, &w.scan.entries, w.scan.checksum); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return publishPackFile(f.Name(), path)
}

func publishPackFile(tmp, path string) error {
	if err := os.Chmod(tmp, 0o444); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func receivePack(ctx context.Context, s *casStorer, pack io.Reader, dir string, limits PackLimits) error {
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	f, err := os.CreateTemp(dir, tmpPackPattern)
	if err != nil {
		return err
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}()
	scan := newPackScanner(limits)
	defer scan.Close()
	buf := make([]byte, 32<<10)
	// Not until EOF: an SSH client keeps the stream open for the answer.
	for !scan.done {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := pack.Read(buf)
		if n > 0 {
			if err := spool(f, scan, buf[:n]); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
	}
	if err := scan.finish(); err != nil {
		return err
	}
	res := newPackResolver(ctx, f, scan, limits.Account)
	res.bases = pushBases{s: s, max: limits.ObjectBytes}
	if err := res.run(); err != nil {
		return err
	}
	direct := func(obj plumbing.EncodedObject) error {
		_, err := s.SetEncodedObject(obj)
		return err
	}
	if dir == "" {
		return res.storeAll(direct)
	}
	// Most packs fit whatever they compress to, and only the others need counting.
	if bound := scan.entries.looseBound(); bound <= limits.mayStore(scan.consumed) {
		done, err := limits.reserve(ctx, bound)
		if err == nil {
			defer done()
			return res.storeAll(direct)
		}
		var full *NoRoomError
		if !errors.As(err, &full) {
			return err
		}
	}
	return storeStaged(ctx, filepath.Dir(dir), limits, scan.received, func(put func(plumbing.EncodedObject) error) error {
		return res.storeAll(func(obj plumbing.EncodedObject) error {
			if err := put(obj); err != nil {
				return err
			}
			s.sent(obj.Hash(), obj.Type())
			return nil
		})
	})
}

type pushBases struct {
	s   *casStorer
	max int64
}

func (b pushBases) baseSize(h plumbing.Hash) (int64, error) {
	size, err := b.s.EncodedObjectSize(h)
	if err != nil {
		return 0, err
	}
	over := b.max > 0 && size > b.max
	// Before the size decides anything, so that it can't change the answer about an object the client can't see.
	if over || size > largeObject {
		err = b.s.requireFile(h)
	} else {
		err = b.s.conn.limit.requireHash(h)
	}
	if err == nil && over {
		err = &PackLimitError{Limit: b.max, kind: limitBase}
	}
	return size, err
}

func (b pushBases) readBase(h plumbing.Hash) (plumbing.ObjectType, []byte, error) {
	obj, err := b.s.EncodedObject(plumbing.AnyObject, h)
	if err != nil {
		return 0, nil, err
	}
	rd, err := obj.Reader()
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = rd.Close() }()
	data := make([]byte, obj.Size())
	_, err = io.ReadFull(rd, data)
	return obj.Type(), data, err
}

// packedObject streams an object the pack holds whole, so that a large file is never all in memory.
type packedObject struct {
	e    packEntry
	data []byte
	pack io.ReaderAt
}

func (o *packedObject) Hash() plumbing.Hash         { return o.e.hash }
func (o *packedObject) Type() plumbing.ObjectType   { return o.e.typ }
func (o *packedObject) SetType(plumbing.ObjectType) {}
func (o *packedObject) Size() int64                 { return o.e.size }
func (o *packedObject) SetSize(int64)               {}
func (o *packedObject) Writer() (io.WriteCloser, error) {
	return nil, errors.New("a packed object is read-only")
}

func (o *packedObject) Reader() (io.ReadCloser, error) {
	if o.data != nil {
		return io.NopCloser(bytes.NewReader(o.data)), nil
	}
	return zlib.NewReader(io.NewSectionReader(o.pack, o.e.data(), 1<<62))
}
