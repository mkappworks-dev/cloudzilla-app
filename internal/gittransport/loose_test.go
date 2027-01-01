package gittransport_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gittransport"
)

// versionsPack holds n versions of a file of text, each as a small change to it.
func versionsPack(text string, n int) []byte {
	b := &packBuilder{}
	at := b.blob([]byte(text))
	for i := range n {
		delta := binary.AppendUvarint(nil, uint64(len(text)))
		delta = binary.AppendUvarint(delta, uint64(len(text)+2))
		delta = append(delta, 0xf0, byte(len(text)), byte(len(text)>>8), byte(len(text)>>16), 2, byte(i), byte(i>>8))
		b.offsetDelta(at, delta)
	}
	return b.pack()
}

func diskUse(t *testing.T, dir string) (bytes int64) {
	t.Helper()
	for _, f := range objectFiles(t, dir) {
		info, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		bytes += info.Size()
	}
	return bytes
}

func initRepo(t *testing.T) (*gogit.Repository, string) {
	t.Helper()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	return repo, dir
}

type space struct {
	left, held int64
	asked      error
}

var errNoSpace = errors.New("the space is used up")

func (s *space) reserve(_ context.Context, bytes int64) (func(), error) {
	if s.asked != nil {
		return nil, s.asked
	}
	if bytes > s.left-s.held {
		return nil, &gittransport.NoRoomError{Left: s.left - s.held, Reason: errNoSpace}
	}
	s.held += bytes
	return func() {}, nil
}

func TestPackLimit_WhatAPushMayStore(t *testing.T) {
	const limit = 128 << 10
	text := randomText(t, limit-2)
	hooks := gittransport.Hooks{Limits: gittransport.PackLimits{ObjectBytes: limit}}
	received := int64(len(versionsPack(text, 0)))

	repo, dir := initRepo(t)
	_, err := pushPackTo(t, repo, hooks, versionsPack(text, 40))
	if err != nil {
		t.Fatalf("40 versions: %v", err)
	}
	if use := diskUse(t, dir); use < 4*limit || use > 100*received {
		t.Errorf("40 versions take %d bytes", use)
	}

	// A small pack of large files: the same file again in a repository that has it.
	small := &packBuilder{}
	for i := range 6 {
		delta := binary.AppendUvarint(nil, uint64(len(text)))
		delta = append(binary.AppendUvarint(delta, uint64(len(text))), 0xf0, 0xfd, 0xff, 1, 1, byte('0'+i))
		small.refDelta(plumbing.ComputeHash(plumbing.BlobObject, []byte(text)), delta)
	}
	before := len(objectFiles(t, dir))
	status, err := pushPackTo(t, repo, hooks, small.pack())
	var over *gittransport.PackLimitError
	if !errors.As(err, &over) || over.OneObject() || !strings.Contains(status.UnpackStatus, "smaller parts") {
		t.Errorf("status = %+v, err = %v, want a limit error that says what to do", status, err)
	}
	if left := len(objectFiles(t, dir)); left != before {
		t.Errorf("a refused push left %d files", left-before)
	}
}

func TestPackLimit_ASmallChangeToTheLargestFile(t *testing.T) {
	const limit = 1 << 20
	text := randomText(t, limit-1)
	repo, _ := initRepo(t)
	base := storeBlob(t, repo, []byte(text))
	b := &packBuilder{}
	delta := binary.AppendUvarint(binary.AppendUvarint(nil, limit-1), limit)
	b.refDelta(base, append(delta, 0xf0, 0xff, 0xff, 0x0f, 1, 'x'))
	if _, err := pushPackTo(t, repo, gittransport.Hooks{Limits: gittransport.PackLimits{ObjectBytes: limit}}, b.pack()); err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.HasEncodedObject(plumbing.ComputeHash(plumbing.BlobObject, []byte(text+"x"))); err != nil {
		t.Error(err)
	}
}

func TestPackLimits_ReserveCountsWhatLandsOnDisk(t *testing.T) {
	text := strings.Repeat(randomText(t, 1000), 100)
	pack := versionsPack(text, 20)
	repo, dir := initRepo(t)
	plenty := &space{left: math.MaxInt64}
	if _, err := pushPackTo(t, repo, gittransport.Hooks{Limits: gittransport.PackLimits{Reserve: plenty.reserve}}, pack); err != nil {
		t.Fatal(err)
	}
	want := diskUse(t, dir)
	if want > int64(len(text)) || plenty.held < want {
		t.Fatalf("reserved %d bytes for %d", plenty.held, want)
	}

	repo, dir = initRepo(t)
	exact := &space{left: want}
	if _, err := pushPackTo(t, repo, gittransport.Hooks{Limits: gittransport.PackLimits{Reserve: exact.reserve}}, pack); err != nil {
		t.Fatalf("with just enough space: %v", err)
	}
	if use := diskUse(t, dir); use != want || exact.held != want {
		t.Errorf("stored %d bytes and reserved %d, want %d", use, exact.held, want)
	}
	for i := range 20 {
		want := text + string([]byte{byte(i), 0})
		o, err := repo.Storer.EncodedObject(plumbing.BlobObject, plumbing.ComputeHash(plumbing.BlobObject, []byte(want)))
		if err != nil {
			t.Fatal(err)
		}
		if string(content(t, o)) != want {
			t.Errorf("version %d reads back differently", i)
		}
	}
	if _, err := pushPackTo(t, repo, gittransport.Hooks{Limits: gittransport.PackLimits{Reserve: exact.reserve}}, pack); err != nil {
		t.Errorf("the same push again needs no space: %v", err)
	}

	repo, dir = initRepo(t)
	short := &space{left: want - 1}
	status, err := pushPackTo(t, repo, gittransport.Hooks{Limits: gittransport.PackLimits{Reserve: short.reserve}}, pack)
	if !errors.Is(err, errNoSpace) || status.UnpackStatus != errNoSpace.Error() {
		t.Errorf("a byte short: status = %+v, err = %v", status, err)
	}
	if left := objectFiles(t, dir); len(left) > 0 || short.held != 0 {
		t.Errorf("a refused push left %v and %d bytes reserved", left, short.held)
	}

	failing := &space{asked: errors.New("no database")}
	if _, err := pushPackTo(t, repo, gittransport.Hooks{Limits: gittransport.PackLimits{Reserve: failing.reserve}}, pack); !errors.Is(err, gittransport.ErrUnpackFailed) {
		t.Errorf("when asking fails: err = %v", err)
	}
}

func fetchInto(t *testing.T, limits gittransport.PackLimits, pack []byte) (string, error) {
	t.Helper()
	repo, dir := initRepo(t)
	limited, err := gittransport.LimitPacks(context.Background(), repo.Storer, limits)
	if err != nil {
		t.Fatal(err)
	}
	w, err := limited.(storer.PackfileWriter).PackfileWriter()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(pack); err != nil {
		t.Fatal(err)
	}
	return dir, w.Close()
}

func TestPackLimits_ReserveForAFetchedPack(t *testing.T) {
	pack := versionsPack(randomText(t, 1000), 20)
	store := func(s *space) (string, error) {
		return fetchInto(t, gittransport.PackLimits{Reserve: s.reserve}, pack)
	}
	s := &space{left: math.MaxInt64}
	dir, err := store(s)
	if use := diskUse(t, dir); err != nil || s.held != use {
		t.Errorf("reserved %d bytes for %d (%v)", s.held, use, err)
	}
	dir, err = store(&space{left: s.held - 1})
	if left := objectFiles(t, dir); !errors.Is(err, errNoSpace) || len(left) > 0 {
		t.Errorf("a byte short: err = %v, left %v", err, left)
	}
}

func TestLargeObjects_PacksShareTheTurn(t *testing.T) {
	defer gittransport.SetTurnLength(0)()
	base := bytes.Repeat([]byte{7}, 17<<20)
	repo, _ := initRepo(t)
	b := &packBuilder{}
	// On a base outside the pack, so that giving the turn away drops one that only the repository has.
	at, n := b.refDelta(storeBlob(t, repo, base), growDelta(len(base))), len(base)+1
	for range 3 {
		at, n = b.offsetDelta(at, growDelta(n)), n+1
		b.offsetDelta(at, headDelta(n))
	}
	pack := b.pack()

	ctx, stop := context.WithCancel(context.Background())
	others := make(chan int)
	go func() {
		turns := 0
		for gittransport.TakeTurn(ctx) == nil {
			turns++
			gittransport.EndTurn()
		}
		others <- turns
	}()
	_, err := pushPackTo(t, repo, gittransport.Hooks{}, pack)
	stop()
	if turns := <-others; err != nil || turns < 6 {
		t.Errorf("others had %d turns, err = %v", turns, err)
	}
	if err := repo.Storer.HasEncodedObject(plumbing.ComputeHash(plumbing.BlobObject, append(bytes.Repeat([]byte{7}, len(base)+3), 'x'))); err != nil {
		t.Error(err)
	}
}

func growDelta(size int) []byte {
	d := binary.AppendUvarint(binary.AppendUvarint(nil, uint64(size)), uint64(size+1))
	for size > 0 {
		// Copies from the start: the files are all one byte repeated.
		n := min(size, 1<<16)
		d = append(d, 0xb0, byte(n), byte(n>>8))
		size -= n
	}
	return append(d, 1, 'x')
}

func TestLargeObjects_AnAccountWaitsOnce(t *testing.T) {
	leave, err := gittransport.EnterTurns(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := gittransport.EnterTurns(context.Background(), 2); err != nil {
		t.Error(err)
	} else {
		other()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := gittransport.EnterTurns(ctx, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a second pack of the account: err = %v, want it to wait", err)
	}
	leave()
	again, err := gittransport.EnterTurns(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	again()
	if n := gittransport.WaitingAccounts(); n != 0 {
		t.Errorf("%d accounts are still kept", n)
	}
}

func TestStoreLoose_AllOrNothing(t *testing.T) {
	src, _ := initRepo(t)
	var hashes []plumbing.Hash
	for i := range 6 {
		hashes = append(hashes, storeBlob(t, src, []byte(randomText(t, 1000+i))))
	}
	read := func(h plumbing.Hash) (plumbing.EncodedObject, error) {
		return src.Storer.EncodedObject(plumbing.AnyObject, h)
	}
	limits := gittransport.PackLimits{ObjectBytes: 1 << 10}
	for received, ok := range map[int64]bool{10: false, 1 << 10: true} {
		dst, dir := initRepo(t)
		size := func() (int64, error) { return received, nil }
		err := gittransport.StoreLoose(context.Background(), dir+"/objects", limits, size, hashes, read)
		var over *gittransport.PackLimitError
		if ok != (err == nil) || !ok && !errors.As(err, &over) {
			t.Errorf("from %d bytes: err = %v", received, err)
		}
		if left := objectFiles(t, dir); !ok && len(left) > 0 {
			t.Errorf("from %d bytes: left %v", received, left)
		}
		for _, h := range hashes {
			if ok && dst.Storer.HasEncodedObject(h) != nil {
				t.Errorf("%s is missing", h)
			}
		}
	}
}
