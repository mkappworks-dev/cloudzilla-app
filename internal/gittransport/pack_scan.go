package gittransport

import (
	"compress/zlib"
	"context"
	"crypto"
	"errors"
	"fmt"
	gohash "hash"
	"hash/crc32"
	"io"
	"iter"
	"math"
	"sort"
	"strconv"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/hash"
)

const (
	packHeaderLen = 12
	// Room for git's default delta depth of 50 at the largest object size allowed.
	unpackFactor = 64
	// Real histories unpack to far less than this many times their pack.
	maxUnpackRatio = 1000
	// Keeping track of an object takes memory, so a pack may hold this many and one more for every minObjectBytes in it.
	minObjects     = 1 << 18
	minObjectBytes = 64
	// Judged from the pack's header, since git writes a history's smallest objects first.
	manyObjects     = 5_000_000
	manyObjectBytes = 320
)

type packLimitKind int

const (
	limitObject packLimitKind = iota
	limitUnpacked
	limitBase
	limitCount
	limitStored
)

// PackLimits limit no sizes without ObjectBytes; PackBytes only sets how many objects a pack may hold.
type PackLimits struct {
	ObjectBytes, PackBytes int64
	// Whose turn it is when a pack has to wait for others. 0 is nobody's.
	Account int64
	// Reserve holds bytes of the space that is left until done, or answers with a *NoRoomError. Nil means no quota.
	Reserve func(ctx context.Context, bytes int64) (done func(), err error)
}

type PackLimitError struct {
	Limit int64
	kind  packLimitKind
}

func (e *PackLimitError) OneObject() bool { return e.kind == limitObject }

func (e *PackLimitError) TooManyObjects() bool { return e.kind == limitCount }

func (e *PackLimitError) Error() string {
	switch e.kind {
	case limitObject:
		return "a file is larger than this server's limit of " + formatLimit(e.Limit) + "; remove it from the commits or use Git LFS"
	case limitBase:
		return "an earlier version of a file is larger than this server's limit of " + formatLimit(e.Limit) + "; use git push --no-thin"
	case limitCount:
		return "the history holds more objects than this server accepts"
	case limitStored:
		return "the objects take more space than this server accepts at once; push the history in smaller parts"
	}
	return "the history unpacks to more than this server accepts"
}

func formatLimit(n int64) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%d MiB", n>>20)
	}
	return fmt.Sprintf("%d bytes", n)
}

func malformedPack(format string, args ...any) error {
	return fmt.Errorf("%w: %s", packfile.ErrMalformedPackFile, fmt.Sprintf(format, args...))
}

// packEntry is kept for every object of a pack, so its size and field order matter.
type packEntry struct {
	offset int64
	stored int64         // inflated size of the entry's zlib stream: for a delta, its instructions
	size   int64         // of the object, as declared until it is resolved
	hash   plumbing.Hash // of its base, for a reference delta that is not linked yet
	crc    uint32
	base   int32
	header uint8 // bytes from offset to the zlib stream
	typ    plumbing.ObjectType
	delta  bool
	placed bool
}

const (
	noBase  = -1
	refBase = -2
)

func (e *packEntry) data() int64 { return e.offset + int64(e.header) }

type refDelta struct {
	base  plumbing.Hash
	entry int32
}

// packTable grows in blocks: a slice would need its old and its new array at once.
type packTable struct {
	blocks    [][]packEntry
	n         int
	refs      []refDelta
	refDeltas int
}

const tableBlock = 1 << 14

func (t *packTable) add(e packEntry) {
	if t.n%tableBlock == 0 {
		t.blocks = append(t.blocks, make([]packEntry, tableBlock))
	}
	*t.at(t.n) = e
	t.n++
}

func (t *packTable) at(i int) *packEntry { return &t.blocks[i/tableBlock][i%tableBlock] }

// objectHasher is used again and again: a plumbing.Hasher for each of millions of objects is much garbage.
type objectHasher struct {
	gohash.Hash
	buf *[64]byte
}

func newObjectHasher() objectHasher { return objectHasher{hash.New(crypto.SHA1), new([64]byte)} }

func (h objectHasher) start(typ plumbing.ObjectType, size int64) {
	h.Reset()
	head := append(append(h.buf[:0], typ.String()...), ' ')
	_, _ = h.Write(append(strconv.AppendInt(head, size, 10), 0))
}

func (h objectHasher) sum() plumbing.Hash { return plumbing.Hash(h.Sum(h.buf[:0])) }

// packScanner has a pack written to it. Every byte of a Write has been judged when it returns.
type packScanner struct {
	max      int64 // 0 = no limits
	maxCount int64

	entries  packTable
	unpacked int64
	checksum plumbing.Hash
	consumed int64
	done     bool
	err      error

	resume func() (struct{}, bool)
	stop   func()
	yield  func(struct{}) bool

	chunk     []byte
	pos, mark int
	start     int64
	crc       uint32
	sum       gohash.Hash
	zr        io.ReadCloser
	object    objectHasher
	limited   io.LimitedReader
}

// Close must be called, or the suspended scan leaks.
func newPackScanner(limits PackLimits) *packScanner {
	s := &packScanner{max: limits.ObjectBytes, maxCount: math.MaxInt32, sum: hash.New(crypto.SHA1), object: newObjectHasher()}
	if limits.ObjectBytes > 0 && limits.PackBytes > 0 {
		s.maxCount = max(manyObjects, limits.PackBytes/manyObjectBytes)
	}
	s.resume, s.stop = iter.Pull(func(yield func(struct{}) bool) {
		s.yield = yield
		s.err = s.scan()
		s.done = s.err == nil
	})
	return s
}

func (s *packScanner) Close() { s.stop() }

// Bytes past the pack's end are not consumed.
func (s *packScanner) Write(p []byte) (int, error) {
	if s.err != nil {
		return 0, s.err
	}
	if s.done || len(p) == 0 {
		return len(p), nil
	}
	s.chunk = p
	s.resume()
	s.consumed = s.offset()
	if s.err != nil {
		return 0, s.err
	}
	return len(p), nil
}

func (s *packScanner) finish() error {
	switch {
	case s.err != nil || s.done:
		return s.err
	case s.consumed == 0:
		return packfile.ErrEmptyPackfile
	}
	return corruptStream(io.ErrUnexpectedEOF)
}

func (s *packScanner) received() (int64, error) { return s.consumed, nil }

func (s *packScanner) offset() int64 { return s.start + int64(s.pos) }

func (s *packScanner) fold() {
	b := s.chunk[s.mark:s.pos]
	s.crc = crc32.Update(s.crc, crc32.IEEETable, b)
	_, _ = s.sum.Write(b)
	s.mark = s.pos
}

func (s *packScanner) fill() error {
	if s.pos < len(s.chunk) {
		return nil
	}
	s.fold()
	s.start += int64(len(s.chunk))
	s.chunk, s.pos, s.mark = nil, 0, 0
	if !s.yield(struct{}{}) {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func (s *packScanner) ReadByte() (byte, error) {
	if err := s.fill(); err != nil {
		return 0, err
	}
	b := s.chunk[s.pos]
	s.pos++
	return b, nil
}

func (s *packScanner) Read(p []byte) (int, error) {
	if err := s.fill(); err != nil {
		return 0, err
	}
	n := copy(p, s.chunk[s.pos:])
	s.pos += n
	return n, nil
}

func (s *packScanner) scan() error {
	var head [packHeaderLen]byte
	if _, err := io.ReadFull(s, head[:]); err != nil {
		return err
	}
	if string(head[:4]) != "PACK" {
		return packfile.ErrBadSignature
	}
	if v := be32(head[4:]); v != packfile.VersionSupported {
		return packfile.ErrUnsupportedVersion.AddDetails("%d", v)
	}
	count := be32(head[8:])
	if int64(count) > s.maxCount {
		return &PackLimitError{Limit: s.max, kind: limitCount}
	}
	for range count {
		if err := s.entry(); err != nil {
			return err
		}
		if s.max > 0 && int64(s.entries.n) > minObjects+s.offset()/minObjectBytes {
			return &PackLimitError{Limit: s.max, kind: limitUnpacked}
		}
	}
	if s.max > 0 && s.unpacked > s.mayUnpackTo() {
		return &PackLimitError{Limit: s.max, kind: limitUnpacked}
	}
	s.fold()
	copy(s.checksum[:], s.sum.Sum(nil))
	var want plumbing.Hash
	if _, err := io.ReadFull(s, want[:]); err != nil {
		return err
	}
	if want != s.checksum {
		return malformedPack("checksum mismatch")
	}
	return nil
}

func (s *packScanner) mayUnpackTo() int64 {
	return max(times(unpackFactor, s.max), times(maxUnpackRatio, s.offset()))
}

func times(factor, n int64) int64 {
	if n > math.MaxInt64/factor {
		return math.MaxInt64
	}
	return factor * n
}

func be32(b []byte) uint32 {
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

func (s *packScanner) entry() error {
	s.fold()
	s.crc = 0
	e := packEntry{offset: s.offset(), base: noBase}
	c, err := s.ReadByte()
	if err != nil {
		return err
	}
	e.typ = plumbing.ObjectType(c >> 4 & 7)
	size := uint64(c & 15)
	for shift := 4; c&0x80 != 0; shift += 7 {
		if c, err = s.ReadByte(); err != nil {
			return err
		}
		if shift > 56 {
			return malformedPack("an object's size overflows")
		}
		size |= uint64(c&0x7f) << shift
	}
	if e.stored = int64(size); e.stored < 0 {
		return malformedPack("an object's size overflows")
	}
	if err := s.checkSize(e.stored); err != nil {
		return err
	}
	switch e.typ {
	case plumbing.CommitObject, plumbing.TreeObject, plumbing.BlobObject, plumbing.TagObject:
		e.size = e.stored
	case plumbing.OFSDeltaObject:
		e.delta = true
		if e.base, err = s.offsetBase(e.offset); err != nil {
			return err
		}
	case plumbing.REFDeltaObject:
		e.delta = true
		if _, err := io.ReadFull(s, e.hash[:]); err != nil {
			return err
		}
		e.base = refBase
		s.entries.refDeltas++
	default:
		return malformedPack("unknown object type %d", e.typ)
	}
	e.header = uint8(s.offset() - e.offset)
	if err := s.content(&e); err != nil {
		return err
	}
	s.fold()
	e.crc = s.crc
	s.unpacked += e.size
	if s.unpacked < 0 {
		return malformedPack("the objects' total size overflows")
	}
	s.entries.add(e)
	return nil
}

func (s *packScanner) checkSize(n int64) error {
	if s.max > 0 && n > s.max {
		return &PackLimitError{Limit: s.max}
	}
	return nil
}

func (s *packScanner) offsetBase(at int64) (int32, error) {
	c, err := s.ReadByte()
	if err != nil {
		return 0, err
	}
	back := int64(c & 0x7f)
	for c&0x80 != 0 {
		if c, err = s.ReadByte(); err != nil {
			return 0, err
		}
		if back = (back+1)<<7 | int64(c&0x7f); back > at {
			break
		}
	}
	i := sort.Search(s.entries.n, func(i int) bool { return s.entries.at(i).offset >= at-back })
	if i == s.entries.n || s.entries.at(i).offset != at-back {
		return 0, malformedPack("a delta names a base that is not there")
	}
	return int32(i), nil
}

func (s *packScanner) content(e *packEntry) error {
	var err error
	if s.zr == nil {
		s.zr, err = zlib.NewReader(s)
	} else {
		err = s.zr.(zlib.Resetter).Reset(s, nil)
	}
	if err != nil {
		return corruptStream(err)
	}
	left := e.stored
	sink := io.Discard
	if e.delta {
		head := make([]byte, min(left, 20))
		if _, err := io.ReadFull(s.zr, head); err != nil {
			return corruptStream(err)
		}
		left -= int64(len(head))
		if e.size, err = deltaTarget(head); err != nil {
			return err
		}
		if err := s.checkSize(e.size); err != nil {
			return err
		}
	} else {
		s.object.start(e.typ, e.stored)
		sink = s.object
	}
	// One byte more than declared, to notice a stream that is longer.
	s.limited = io.LimitedReader{R: s.zr, N: left + 1}
	n, err := io.Copy(sink, &s.limited)
	if err != nil {
		return corruptStream(err)
	}
	if n != left {
		return malformedPack("an object's size is not the one declared")
	}
	if !e.delta {
		e.hash = s.object.sum()
	}
	return nil
}

func corruptStream(err error) error {
	if errors.Is(err, io.EOF) {
		err = io.ErrUnexpectedEOF
	}
	return fmt.Errorf("%w: %w", packfile.ErrMalformedPackFile, err)
}

func deltaTarget(head []byte) (int64, error) {
	_, rest, ok := deltaSize(head)
	if ok {
		if size, _, ok := deltaSize(rest); ok {
			return size, nil
		}
	}
	return 0, packfile.ErrInvalidDelta
}

func deltaSize(b []byte) (size int64, rest []byte, ok bool) {
	for i, c := range b {
		if i == 9 {
			break
		}
		size |= int64(c&0x7f) << (7 * i)
		if c&0x80 == 0 {
			return size, b[i+1:], true
		}
	}
	return 0, nil, false
}
