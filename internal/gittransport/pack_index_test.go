package gittransport

import (
	"bytes"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/idxfile"
)

func TestEncodeIndex_OffsetsPast2GiB(t *testing.T) {
	var entries packTable
	want := map[plumbing.Hash]int64{}
	for i, offset := range []int64{12, 1<<31 - 1, 1 << 31, 1<<32 - 1, 1 << 32, 5<<32 + 7} {
		h := plumbing.ComputeHash(plumbing.BlobObject, []byte{byte(i)})
		entries.add(packEntry{offset: offset, hash: h, crc: uint32(i)})
		want[h] = offset
	}
	var b bytes.Buffer
	if err := encodeIndex(&b, &entries, plumbing.ZeroHash); err != nil {
		t.Fatal(err)
	}
	index := idxfile.NewMemoryIndex()
	if err := idxfile.NewDecoder(&b).Decode(index); err != nil {
		t.Fatal(err)
	}
	for h, offset := range want {
		if got, err := index.FindOffset(h); err != nil || got != offset {
			t.Errorf("offset = %d, %v, want %d", got, err, offset)
		}
	}
}
