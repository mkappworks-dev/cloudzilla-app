package gittransport

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto"
	"encoding/binary"
	"io"
	"slices"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/hash"
)

// indexSize leaves out the longer offsets of a pack over 2 GiB.
func indexSize(objects int) int64 { return 4*(2+256) + 28*int64(objects) + 40 }

// encodeIndex writes git's version 2 pack index. go-git's writer holds the whole index in memory, and leaves out an
// object the pack has twice, which git then takes for a damaged index.
func encodeIndex(w io.Writer, entries *packTable, pack plumbing.Hash) error {
	order := make([]int32, entries.n)
	for i := range order {
		order[i] = int32(i)
	}
	slices.SortFunc(order, func(a, b int32) int {
		x, y := entries.at(int(a)), entries.at(int(b))
		return cmp.Or(bytes.Compare(x.hash[:], y.hash[:]), cmp.Compare(x.offset, y.offset))
	})
	sum := hash.New(crypto.SHA1)
	// A write error stays with the buffer until Flush.
	out := bufio.NewWriter(io.MultiWriter(w, sum))
	put := func(v uint32) { _, _ = out.Write(binary.BigEndian.AppendUint32(out.AvailableBuffer(), v)) }

	_, _ = out.WriteString("\xfftOc")
	put(2)
	at := 0
	for first := range 256 {
		for at < len(order) && int(entries.at(int(order[at])).hash[0]) == first {
			at++
		}
		put(uint32(at))
	}
	for _, i := range order {
		_, _ = out.Write(entries.at(int(i)).hash[:])
	}
	for _, i := range order {
		put(entries.at(int(i)).crc)
	}
	const far = 1 << 31
	var distant uint32
	for _, i := range order {
		if offset := entries.at(int(i)).offset; offset < far {
			put(uint32(offset))
		} else {
			put(far | distant)
			distant++
		}
	}
	for _, i := range order {
		if offset := entries.at(int(i)).offset; offset >= far {
			_, _ = out.Write(binary.BigEndian.AppendUint64(out.AvailableBuffer(), uint64(offset)))
		}
	}
	_, _ = out.Write(pack[:])
	if err := out.Flush(); err != nil {
		return err
	}
	_, err := w.Write(sum.Sum(nil))
	return err
}
