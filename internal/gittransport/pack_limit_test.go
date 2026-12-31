package gittransport_test

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
)

const testObjectLimit = 4 << 10

type packBuilder struct {
	body  bytes.Buffer
	count uint32
}

func (b *packBuilder) entry(typ plumbing.ObjectType, size int, base, content []byte) int64 {
	at := int64(12 + b.body.Len())
	b.count++
	c := byte(typ)<<4 | byte(size&15)
	for size >>= 4; size > 0; size >>= 7 {
		b.body.WriteByte(c | 0x80)
		c = byte(size & 0x7f)
	}
	b.body.WriteByte(c)
	b.body.Write(base)
	z := zlib.NewWriter(&b.body)
	_, _ = z.Write(content)
	_ = z.Close()
	return at
}

func (b *packBuilder) blob(content []byte) int64 {
	return b.entry(plumbing.BlobObject, len(content), nil, content)
}

func (b *packBuilder) refDelta(base plumbing.Hash, delta []byte) int64 {
	return b.entry(plumbing.REFDeltaObject, len(delta), base[:], delta)
}

func (b *packBuilder) offsetDelta(base int64, delta []byte) int64 {
	n := int64(12+b.body.Len()) - base
	back := []byte{byte(n & 0x7f)}
	for n >>= 7; n > 0; n >>= 7 {
		n--
		back = append([]byte{byte(n&0x7f) | 0x80}, back...)
	}
	return b.entry(plumbing.OFSDeltaObject, len(delta), back, delta)
}

func (b *packBuilder) pack() []byte {
	out := []byte("PACK\x00\x00\x00\x02")
	out = binary.BigEndian.AppendUint32(out, b.count)
	out = append(out, b.body.Bytes()...)
	sum := sha1.Sum(out)
	return append(out, sum[:]...)
}

func appendDelta(size int, tail string) []byte {
	d := binary.AppendUvarint(nil, uint64(size))
	d = binary.AppendUvarint(d, uint64(size+len(tail)))
	d = append(d, 0xb0, byte(size), byte(size>>8))
	return append(append(d, byte(len(tail))), tail...)
}

func headDelta(size int) []byte {
	return append(binary.AppendUvarint(nil, uint64(size)), 1, 0x90, 1)
}

func storeFetched(t *testing.T, maxObject int64, pack []byte, chunk int) (*gogit.Repository, string, error) {
	t.Helper()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	s, err := gittransport.LimitPacks(context.Background(), repo.Storer, gittransport.PackLimits{ObjectBytes: maxObject})
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.(storer.PackfileWriter).PackfileWriter()
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.CopyBuffer(struct{ io.Writer }{w}, struct{ io.Reader }{bytes.NewReader(pack)}, make([]byte, chunk))
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	return repo, dir, err
}

func pushPack(t *testing.T, maxObject int64, pack []byte) (*gogit.Repository, string, *packp.ReportStatus, error) {
	t.Helper()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	status, err := pushPackTo(t, repo, gittransport.Hooks{Limits: gittransport.PackLimits{ObjectBytes: maxObject}}, pack)
	return repo, dir, status, err
}

func pushPackTo(t *testing.T, repo *gogit.Repository, hooks gittransport.Hooks, pack []byte) (*packp.ReportStatus, error) {
	t.Helper()
	ep, err := transport.NewEndpoint("/")
	if err != nil {
		t.Fatal(err)
	}
	hooks.PackDir = gittransport.PackDir(repo.Storer)
	sess, err := gittransport.NewServer(repo.Storer, hooks).NewReceivePackSession(ep, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.AdvertisedReferences(); err != nil {
		t.Fatal(err)
	}
	req := packp.NewReferenceUpdateRequest()
	req.Commands = []*packp.Command{{Name: plumbing.NewTagReferenceName("t"), New: plumbing.ComputeHash(plumbing.BlobObject, []byte("a"))}}
	req.Packfile = io.NopCloser(bytes.NewReader(pack))
	return sess.ReceivePack(context.Background(), req)
}

func objectFiles(t *testing.T, dir string) (files []string) {
	t.Helper()
	err := filepath.WalkDir(filepath.Join(dir, "objects"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestPackLimit(t *testing.T) {
	at, over := bytes.Repeat([]byte("a"), testObjectLimit), bytes.Repeat([]byte("a"), testObjectLimit+1)
	long := strings.Repeat("b", 100)
	small := []byte("a")
	cases := map[string]struct {
		build func(*packBuilder)
		one   bool
		ok    bool
	}{
		"a file at the limit":      {func(b *packBuilder) { b.blob(at) }, false, true},
		"a file over it":           {func(b *packBuilder) { b.blob(over) }, true, false},
		"a directory at the limit": {func(b *packBuilder) { b.entry(plumbing.TreeObject, len(at), nil, at) }, false, true},
		"a directory over it":      {func(b *packBuilder) { b.entry(plumbing.TreeObject, len(over), nil, over) }, true, false},
		"a delta to a directory over it": {func(b *packBuilder) {
			b.offsetDelta(b.entry(plumbing.TreeObject, len(at), nil, at), appendDelta(testObjectLimit, long))
		}, true, false},
		"a commit over it": {func(b *packBuilder) { b.entry(plumbing.CommitObject, len(over), nil, over) }, true, false},
		"a tag over it":    {func(b *packBuilder) { b.entry(plumbing.TagObject, len(over), nil, over) }, true, false},
		"a delta to a file at the limit": {func(b *packBuilder) {
			b.offsetDelta(b.blob(at[:testObjectLimit-100]), appendDelta(testObjectLimit-100, long))
		}, false, true},
		"a delta to a file over it": {func(b *packBuilder) { b.offsetDelta(b.blob(at), appendDelta(testObjectLimit, long)) }, true, false},
		"a small file on a base over it": {func(b *packBuilder) {
			b.offsetDelta(b.blob(over), headDelta(len(over)))
		}, true, false},
		"many versions of a large file": {func(b *packBuilder) {
			base := b.blob(at[:testObjectLimit-1])
			for range 70 {
				b.offsetDelta(base, appendDelta(testObjectLimit-1, "b"))
			}
		}, false, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			b := &packBuilder{}
			b.blob(small)
			tc.build(b)
			pack := b.pack()
			_, dir, err := storeFetched(t, testObjectLimit, pack, 7)
			checkLimit(t, "fetch", dir, err, tc.ok, tc.one)
			_, dir, status, err := pushPack(t, testObjectLimit, pack)
			checkLimit(t, "push", dir, err, tc.ok, tc.one)
			if !tc.ok && (status == nil || status.UnpackStatus != err.Error() || status.CommandStatuses[0].Error() == nil) {
				t.Errorf("status = %+v, want the reason %q", status, err)
			}
			if _, _, err := storeFetched(t, 0, pack, 1<<10); err != nil {
				t.Errorf("without a limit: %v", err)
			}
		})
	}
}

func checkLimit(t *testing.T, way, dir string, err error, ok, one bool) {
	t.Helper()
	if ok {
		if err != nil {
			t.Errorf("%s: %v", way, err)
		}
		return
	}
	var limit *gittransport.PackLimitError
	if !errors.As(err, &limit) || limit.OneObject() != one {
		t.Errorf("%s: err = %v, want a limit error with OneObject = %v", way, err, one)
	}
	if left := objectFiles(t, dir); len(left) > 0 {
		t.Errorf("%s: refused, yet it left %v", way, left)
	}
}

func randomText(t *testing.T, n int) string {
	t.Helper()
	var out strings.Builder
	h := sha1.Sum([]byte(t.Name()))
	for out.Len() < n {
		h = sha1.Sum(h[:])
		out.Write(h[:])
	}
	return out.String()[:n]
}

func TestPackLimit_WhatThePackUnpacksTo(t *testing.T) {
	const limit = 32 << 10
	base := bytes.Repeat([]byte("a"), limit-1)
	total := &packBuilder{}
	at := total.blob(base)
	for range 70 {
		total.offsetDelta(at, appendDelta(len(base), "b"))
	}
	size := limit / 2
	chain := &packBuilder{}
	at = chain.blob(base[:size])
	for i := range 140 {
		at = chain.offsetDelta(at, appendDelta(size+i, "b"))
	}
	pack := total.pack()
	_, dir, err := storeFetched(t, limit, pack, 1<<10)
	checkLimit(t, "total fetched", dir, err, false, false)
	_, dir, _, err = pushPack(t, limit, pack)
	checkLimit(t, "total pushed", dir, err, false, false)

	// Data that doesn't compress makes room for the total, so that only the chain is over.
	chain.blob([]byte(randomText(t, limit)))
	_, dir, err = storeFetched(t, limit, chain.pack(), 1<<10)
	checkLimit(t, "chain fetched", dir, err, false, false)
	_, dir, _, err = pushPack(t, limit, chain.pack())
	checkLimit(t, "chain pushed", dir, err, false, false)
}

func TestPackLimit_ObjectCount(t *testing.T) {
	b := &packBuilder{}
	b.blob(nil)
	const count = 1<<18 + 100_000
	one := bytes.Clone(b.body.Bytes())
	b.body.Write(bytes.Repeat(one, count-1))
	b.count = count
	_, dir, err := storeFetched(t, testObjectLimit, b.pack(), 32<<10)
	checkLimit(t, "fetch", dir, err, false, false)
}

func TestPackLimit_ObjectCountGrowsWithThePackLimit(t *testing.T) {
	for _, tc := range []struct {
		count     uint32
		packBytes int64
		refused   bool
	}{{5_000_000, 1 << 20, false}, {5_000_001, 1 << 20, true}, {6_500_000, 2 << 30, false}, {7_000_000, 2 << 30, true}, {7_000_000, 3 << 30, false}, {7_000_000, 0, false}} {
		repo, err := gogit.PlainInit(t.TempDir(), true)
		if err != nil {
			t.Fatal(err)
		}
		s, err := gittransport.LimitPacks(context.Background(), repo.Storer, gittransport.PackLimits{ObjectBytes: testObjectLimit, PackBytes: tc.packBytes})
		if err != nil {
			t.Fatal(err)
		}
		w, err := s.(storer.PackfileWriter).PackfileWriter()
		if err != nil {
			t.Fatal(err)
		}
		_, err = w.Write(binary.BigEndian.AppendUint32([]byte("PACK\x00\x00\x00\x02"), tc.count))
		_ = w.Close()
		var limit *gittransport.PackLimitError
		if got := errors.As(err, &limit) && limit.TooManyObjects(); got != tc.refused {
			t.Errorf("%d objects, packs of up to %d bytes: err = %v, want refused = %v", tc.count, tc.packBytes, err, tc.refused)
		}
	}
}

func TestPackLimit_AsHighAsItGoes(t *testing.T) {
	b := &packBuilder{}
	b.offsetDelta(b.blob([]byte("base")), appendDelta(4, "tail"))
	if _, _, err := storeFetched(t, math.MaxInt64, b.pack(), 64); err != nil {
		t.Error(err)
	}
}

func TestLimitedPack_ChainDepth(t *testing.T) {
	for depth, ok := range map[int]bool{4095: true, 4096: false} {
		b := &packBuilder{}
		at := b.blob([]byte("a"))
		for range depth {
			at = b.offsetDelta(at, headDelta(1))
		}
		if _, _, err := storeFetched(t, 0, b.pack(), 32<<10); (err == nil) != ok {
			t.Errorf("depth %d: err = %v", depth, err)
		}
	}
}

func TestLimitedPack_BuildsDroppedBasesAgain(t *testing.T) {
	text := randomText(t, 1000)
	b := &packBuilder{}
	b.blob([]byte(text))
	want := map[plumbing.Hash]bool{plumbing.ComputeHash(plumbing.BlobObject, []byte(text)): true}
	// Reference deltas give the resolver no hint which one the others build on.
	for i := range 30 {
		base := plumbing.ComputeHash(plumbing.BlobObject, []byte(text))
		side := text + "side" + strconv.Itoa(i)
		next := text + "next"
		b.refDelta(base, appendDelta(len(text), "next"))
		b.refDelta(base, appendDelta(len(text), side[len(text):]))
		b.refDelta(plumbing.ComputeHash(plumbing.BlobObject, []byte(side)), headDelta(len(side)))
		want[plumbing.ComputeHash(plumbing.BlobObject, []byte(side))] = true
		text = next
		want[plumbing.ComputeHash(plumbing.BlobObject, []byte(text))] = true
	}
	want[plumbing.ComputeHash(plumbing.BlobObject, []byte(text[:1]))] = true
	pack := b.pack()
	got, rebuilt, err := gittransport.ResolvePack(pack, 3000, math.MaxInt64)
	if err != nil {
		t.Fatal(err)
	}
	if rebuilt < 10_000 || rebuilt > 250_000 {
		t.Errorf("rebuilt %d bytes, want some, but not every base from the start", rebuilt)
	}
	stored := map[plumbing.Hash]bool{}
	for _, h := range got {
		stored[h] = true
	}
	if !maps.Equal(stored, want) {
		t.Errorf("stored %v, want %v", stored, want)
	}
	var limit *gittransport.PackLimitError
	if _, _, err := gittransport.ResolvePack(pack, 3000, 10_000); !errors.As(err, &limit) {
		t.Errorf("past what may be built again: err = %v, want a limit error", err)
	}
}

func TestLimitedPack_HoldsFewBasesWhenEveryVersionHasTwo(t *testing.T) {
	b := &packBuilder{}
	at, n := b.blob([]byte(randomText(t, 1000))), 1000
	for range 100 {
		next := b.offsetDelta(at, appendDelta(n, "next"))
		b.offsetDelta(at, headDelta(n))
		at, n = next, n+4
	}
	if _, rebuilt, err := gittransport.ResolvePack(b.pack(), 1, math.MaxInt64); err != nil || rebuilt > 100*2*1400 {
		t.Errorf("rebuilt %d bytes, err = %v", rebuilt, err)
	}
}

func TestLimitedPack_StopsWaitingForItsTurn(t *testing.T) {
	defer gittransport.HoldLargeObjectSlot()()
	base := make([]byte, 16<<20+1)
	b := &packBuilder{}
	b.offsetDelta(b.blob(base), headDelta(len(base)))
	repo, err := gogit.PlainInit(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	s, err := gittransport.LimitPacks(ctx, repo.Storer, gittransport.PackLimits{})
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.(storer.PackfileWriter).PackfileWriter()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(b.pack()); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the deadline", err)
	}
}

func storeBlob(t *testing.T, repo *gogit.Repository, content []byte) plumbing.Hash {
	t.Helper()
	o := repo.Storer.NewEncodedObject()
	o.SetType(plumbing.BlobObject)
	w, err := o.Writer()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	h, err := repo.Storer.SetEncodedObject(o)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestPackLimit_ReadingStoredBases(t *testing.T) {
	repo, err := gogit.PlainInit(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	const limit = 512 << 10
	b := &packBuilder{}
	for i := range 300 {
		base := bytes.Repeat([]byte{byte(i), byte(i >> 8)}, limit/2)
		b.refDelta(storeBlob(t, repo, base), headDelta(len(base)))
	}
	_, err = pushPackTo(t, repo, gittransport.Hooks{Limits: gittransport.PackLimits{ObjectBytes: limit}}, b.pack())
	var over *gittransport.PackLimitError
	if !errors.As(err, &over) || over.OneObject() {
		t.Errorf("err = %v, want a limit error", err)
	}
}

func TestPackLimit_PushBuildingOnAnOlderLargerFile(t *testing.T) {
	old := bytes.Repeat([]byte("a"), testObjectLimit+1)
	b := &packBuilder{}
	b.refDelta(plumbing.ComputeHash(plumbing.BlobObject, old), headDelta(len(old)))
	hidden := func(plumbing.Hash) (bool, error) { return false, nil }
	for name, tc := range map[string]struct {
		hooks gittransport.Hooks
		want  string
	}{
		"seen":   {gittransport.Hooks{Limits: gittransport.PackLimits{ObjectBytes: testObjectLimit}}, "use git push --no-thin"},
		"unseen": {gittransport.Hooks{Limits: gittransport.PackLimits{ObjectBytes: testObjectLimit}, SeesCommit: hidden}, plumbing.ErrObjectNotFound.Error()},
	} {
		repo, err := gogit.PlainInit(t.TempDir(), true)
		if err != nil {
			t.Fatal(err)
		}
		storeBlob(t, repo, old)
		status, err := pushPackTo(t, repo, tc.hooks, b.pack())
		if err == nil || status == nil || !strings.Contains(status.UnpackStatus, tc.want) {
			t.Errorf("%s: status %+v, err %v, want %q", name, status, err, tc.want)
		}
	}
}

func TestLimitedPack_ReadsBackLikeGoGits(t *testing.T) {
	base := []byte(randomText(t, 3000))
	b := &packBuilder{}
	b.refDelta(plumbing.ComputeHash(plumbing.BlobObject, base), appendDelta(len(base), "xyz"))
	at, n := b.blob(base), len(base)
	for range 60 {
		b.offsetDelta(at, headDelta(n))
		at = b.offsetDelta(at, appendDelta(n, "more"))
		n += len("more")
	}
	b.blob(nil)
	b.entry(plumbing.TreeObject, 0, nil, nil)
	pack := b.pack()

	want, err := gogit.PlainInit(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := packfile.UpdateObjectStorage(want.Storer, bytes.NewReader(pack)); err != nil {
		t.Fatal(err)
	}
	fetched, dir, err := storeFetched(t, 0, pack, 11)
	if err != nil {
		t.Fatal(err)
	}
	if files := objectFiles(t, dir); len(files) != 2 {
		t.Errorf("files = %v, want one pack and its index", files)
	}
	pushed, _, _, _ := pushPack(t, 0, pack)
	for way, got := range map[string]*gogit.Repository{"fetch": fetched, "push": pushed} {
		seen := 0
		it, err := want.Storer.IterEncodedObjects(plumbing.AnyObject)
		if err != nil {
			t.Fatal(err)
		}
		if err := it.ForEach(func(o plumbing.EncodedObject) error {
			seen++
			g, err := got.Storer.EncodedObject(o.Type(), o.Hash())
			if err != nil {
				t.Errorf("%s: %s %s: %v", way, o.Type(), o.Hash(), err)
				return nil
			}
			if !bytes.Equal(content(t, g), content(t, o)) {
				t.Errorf("%s: %s differs", way, o.Hash())
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if seen < 60 {
			t.Errorf("compared %d objects", seen)
		}
	}
}

func content(t *testing.T, o plumbing.EncodedObject) []byte {
	t.Helper()
	r, err := o.Reader()
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLimitedPack_RefusesBrokenPacks(t *testing.T) {
	b := &packBuilder{}
	b.offsetDelta(b.blob([]byte("base")), appendDelta(4, "tail"))
	good := b.pack()
	flipped := bytes.Clone(good)
	flipped[len(flipped)-1] ^= 1
	short := &packBuilder{}
	short.entry(plumbing.BlobObject, 9, nil, []byte("four"))
	long := &packBuilder{}
	long.entry(plumbing.BlobObject, 2, nil, []byte("four"))
	wrongBase := &packBuilder{}
	wrongBase.offsetDelta(wrongBase.blob([]byte("base")), appendDelta(5, "tail"))
	missing := &packBuilder{}
	missing.refDelta(plumbing.NewHash("1234567890123456789012345678901234567890"), appendDelta(4, "tail"))
	vast := &packBuilder{}
	vast.offsetDelta(vast.blob([]byte("base")), append(binary.AppendUvarint([]byte{4}, 1<<60), 0x90, 4))
	for name, tc := range map[string]struct {
		pack []byte
		want error
	}{
		"truncated":                    {good[:len(good)-25], packfile.ErrMalformedPackFile},
		"wrong checksum":               {flipped, packfile.ErrMalformedPackFile},
		"shorter than declared":        {short.pack(), packfile.ErrMalformedPackFile},
		"longer than declared":         {long.pack(), packfile.ErrMalformedPackFile},
		"delta for another base":       {wrongBase.pack(), packfile.ErrInvalidDelta},
		"delta to more than it builds": {vast.pack(), packfile.ErrInvalidDelta},
		"delta on an absent object":    {missing.pack(), packfile.ErrReferenceDeltaNotFound},
	} {
		_, dir, err := storeFetched(t, 0, tc.pack, 5)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
		if left := objectFiles(t, dir); len(left) > 0 {
			t.Errorf("%s: left %v", name, left)
		}
	}
}

func TestLimitedPack_ReferenceToAnotherDelta(t *testing.T) {
	first, second := []byte("base"), []byte("basetail")
	b := &packBuilder{}
	b.refDelta(plumbing.ComputeHash(plumbing.BlobObject, second), appendDelta(len(second), "end"))
	b.refDelta(plumbing.ComputeHash(plumbing.BlobObject, first), appendDelta(len(first), "tail"))
	b.blob(first)
	repo, _, err := storeFetched(t, 0, b.pack(), 1<<10)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.HasEncodedObject(plumbing.ComputeHash(plumbing.BlobObject, []byte("basetailend"))); err != nil {
		t.Error(err)
	}
}

func TestLimitedPack_DamagedAnywhere(t *testing.T) {
	b := &packBuilder{}
	at := b.offsetDelta(b.blob([]byte("base")), appendDelta(4, "tail"))
	b.refDelta(plumbing.ComputeHash(plumbing.BlobObject, []byte("basetail")), appendDelta(8, "end"))
	b.offsetDelta(at, headDelta(8))
	good := b.pack()
	try := func(what string, i int, pack []byte) {
		_, dir, ferr := storeFetched(t, testObjectLimit, pack, 1<<10)
		_, pushed, _, perr := pushPack(t, testObjectLimit, pack)
		if ferr == nil || perr == nil {
			t.Errorf("%s %d: fetch %v, push %v, want both refused", what, i, ferr, perr)
		}
		if left := append(objectFiles(t, dir), objectFiles(t, pushed)...); len(left) > 0 {
			t.Errorf("%s %d: left %v", what, i, left)
		}
	}
	for i := 1; i < len(good); i++ {
		try("cut at", i, good[:i])
	}
	for i := range len(good) {
		bad := bytes.Clone(good)
		bad[i] ^= 0x15
		try("changed at", i, bad)
	}
}

func TestLimitedPack_DeltasWithoutARoot(t *testing.T) {
	one := plumbing.NewHash("1111111111111111111111111111111111111111")
	two := plumbing.NewHash("2222222222222222222222222222222222222222")
	for name, build := range map[string]func(*packBuilder){
		"on itself":       func(b *packBuilder) { b.offsetDelta(int64(12+b.body.Len()), appendDelta(4, "x")) },
		"on a later one":  func(b *packBuilder) { b.refDelta(one, appendDelta(4, "x")); b.refDelta(two, appendDelta(4, "y")) },
		"on the header":   func(b *packBuilder) { b.offsetDelta(3, appendDelta(4, "x")) },
		"inside an entry": func(b *packBuilder) { b.offsetDelta(b.blob([]byte("base"))+1, appendDelta(4, "x")) },
	} {
		b := &packBuilder{}
		b.blob([]byte("other"))
		build(b)
		_, dir, ferr := storeFetched(t, 0, b.pack(), 1<<10)
		_, pushed, _, perr := pushPack(t, 0, b.pack())
		if ferr == nil || perr == nil {
			t.Errorf("%s: fetch %v, push %v, want both refused", name, ferr, perr)
		}
		if left := append(objectFiles(t, dir), objectFiles(t, pushed)...); len(left) > 0 {
			t.Errorf("%s: left %v", name, left)
		}
	}
}

func TestLimitedPack_KeepsAnObjectItHasTwice(t *testing.T) {
	b := &packBuilder{}
	b.blob([]byte("base"))
	b.blob([]byte("base"))
	b.refDelta(plumbing.ComputeHash(plumbing.BlobObject, []byte("base")), appendDelta(4, "tail"))
	repo, dir, err := storeFetched(t, 0, b.pack(), 1<<10)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.HasEncodedObject(plumbing.ComputeHash(plumbing.BlobObject, []byte("basetail"))); err != nil {
		t.Error(err)
	}
	for _, f := range objectFiles(t, dir) {
		if index, err := os.ReadFile(f); strings.HasSuffix(f, ".idx") && (err != nil || binary.BigEndian.Uint32(index[8+255*4:]) != 3) {
			t.Errorf("the index must count every entry of the pack, as git does (%v)", err)
		}
	}
}

func TestLimitedPack_ManyCopiesOfABaseWithManyDeltas(t *testing.T) {
	const n = 60_000
	base, other := []byte("base"), []byte("other")
	resolve := func(copied []byte) time.Duration {
		b := &packBuilder{}
		b.blob(base)
		start := b.body.Len()
		b.blob(copied)
		one := bytes.Clone(b.body.Bytes()[start:])
		b.body.Write(bytes.Repeat(one, n-1))
		start = b.body.Len()
		b.refDelta(plumbing.ComputeHash(plumbing.BlobObject, base), headDelta(len(base)))
		one = bytes.Clone(b.body.Bytes()[start:])
		b.body.Write(bytes.Repeat(one, n-1))
		b.count = 1 + 2*n
		pack := b.pack()
		began := time.Now()
		stored, _, err := gittransport.ResolvePack(pack, 1<<20, math.MaxInt64)
		if err != nil || len(stored) != int(b.count) {
			t.Fatalf("stored %d objects, err = %v", len(stored), err)
		}
		return time.Since(began)
	}
	if apart, copies := resolve(other), resolve(base); copies > 5*apart+time.Second {
		t.Errorf("took %v, but %v when the copies are of another object", copies, apart)
	}
}

func FuzzLimitedPack(f *testing.F) {
	b := &packBuilder{}
	b.offsetDelta(b.blob([]byte("base")), appendDelta(4, "tail"))
	f.Add(b.pack())
	f.Fuzz(func(t *testing.T, pack []byte) {
		if len(pack) > 20 {
			pack = bytes.Clone(pack)
			sum := sha1.Sum(pack[:len(pack)-20])
			copy(pack[len(pack)-20:], sum[:])
		}
		_, _, _ = storeFetched(t, testObjectLimit, pack, 64)
	})
}
