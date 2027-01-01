package gittransport

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"io"
	"slices"
	"sort"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
)

const (
	// git's own ceiling for a delta chain.
	maxDeltaDepth = 4095
	maxHeldBases  = 64 << 20
	largeObject   = 16 << 20
	// How many times what a pack may unpack to can be spent on reading stored bases and building dropped ones again.
	rebuildFactor = 4
	// How many times the object limit an object's deltas may unpack to: go-git holds its whole chain during a read.
	chainFactor = 2
)

type packResolver struct {
	ctx        context.Context
	pack       io.ReaderAt
	entries    *packTable
	max        int64
	maxHeld    int64
	maxRebuilt int64
	// store hears of every object once; data is nil for one the pack holds whole. A nil store only checks the pack.
	store func(e *packEntry, data []byte) error
	// Nil where every pack has to be self-contained.
	bases baseReader

	// The deltas on entry i are first[i], next[first[i]] and so on, until noBase.
	first, next []int32
	weight      []int32
	rebuilt     int64
	account     int64
	leave       func() // nil without a turn
	turnEnds    time.Time
	resumed     bool // what the turn given away dropped isn't counted again
	costly      bool // to read from the pack, so better not kept as one
	zr          io.ReadCloser
	src         *bufio.Reader
	object      objectHasher
	stack       baseStack
}

type baseReader interface {
	baseSize(plumbing.Hash) (int64, error)
	readBase(plumbing.Hash) (plumbing.ObjectType, []byte, error)
}

type baseFrame struct {
	entry   int32 // noBase for one outside the pack
	outside plumbing.Hash
	typ     plumbing.ObjectType
	data    []byte
	size    int64
	chain   int64
	deltas  int64 // unpacked, from the root to here
	pending []int32
}

type baseStack struct {
	frames []baseFrame
	max    int64
	held   int64
	low    int // no frame below it holds data that can be dropped
}

func (s *baseStack) push(f baseFrame) {
	data := f.data
	f.data = nil
	s.frames = append(s.frames, f)
	s.hold(len(s.frames)-1, data)
}

func (s *baseStack) pop() {
	last := len(s.frames) - 1
	s.held -= int64(len(s.frames[last].data))
	s.frames[last] = baseFrame{}
	s.frames = s.frames[:last]
	s.low = min(s.low, last)
}

func (s *baseStack) hold(i int, data []byte) {
	s.held += int64(len(data) - len(s.frames[i].data))
	s.frames[i].data = data
	s.low = min(s.low, i)
	for ; s.held > s.max && s.low < i; s.low++ {
		// An external base can't be read from the pack again.
		if f := &s.frames[s.low]; f.entry >= 0 {
			s.held -= int64(len(f.data))
			f.data = nil
		}
	}
}

func (s *baseStack) drop() {
	for i := range s.frames {
		s.frames[i].data = nil
	}
	s.held, s.low = 0, 0
}

func (r *packResolver) run() error {
	defer r.release()
	r.rebuilt = 0
	deltas := r.link()
	for i := range r.entries.n {
		e := r.entries.at(i)
		if e.delta {
			continue
		}
		if err := r.ctx.Err(); err != nil {
			return err
		}
		if r.store != nil {
			if err := r.store(e, nil); err != nil {
				return err
			}
		}
		pending := r.children(int32(i), e.hash)
		if len(pending) == 0 {
			continue
		}
		n, err := r.tree(baseFrame{entry: int32(i), typ: e.typ, size: e.size, chain: e.size, pending: pending})
		if err != nil {
			return err
		}
		deltas -= n
	}
	for progress := true; deltas > 0 && progress && r.bases != nil; {
		progress = false
		var absent plumbing.Hash
		for _, ref := range r.entries.refs {
			if ref.base == absent || r.entries.at(int(ref.entry)).placed {
				continue
			}
			root, err := r.external(ref.base)
			if errors.Is(err, plumbing.ErrObjectNotFound) {
				absent = ref.base
				continue
			}
			if err != nil {
				return err
			}
			root.pending = r.children(noBase, ref.base)
			n, err := r.tree(root)
			if err != nil {
				return err
			}
			deltas -= n
			progress = true
		}
	}
	switch {
	case deltas == 0:
		return nil
	case r.bases != nil:
		return plumbing.ErrObjectNotFound
	}
	return packfile.ErrReferenceDeltaNotFound
}

func (r *packResolver) link() (deltas int) {
	n := r.entries.n
	if r.first == nil {
		r.first, r.next, r.weight = make([]int32, n), make([]int32, n), make([]int32, n)
		r.entries.refs = make([]refDelta, 0, r.entries.refDeltas)
		for i := range n {
			if e := r.entries.at(i); e.base == refBase {
				r.entries.refs = append(r.entries.refs, refDelta{base: e.hash, entry: int32(i)})
			}
		}
		slices.SortFunc(r.entries.refs, func(a, b refDelta) int { return bytes.Compare(a.base[:], b.base[:]) })
	}
	for i := range n {
		r.first[i], r.weight[i] = noBase, 1
	}
	for i := n - 1; i >= 0; i-- {
		e := r.entries.at(i)
		e.placed = false
		if !e.delta {
			continue
		}
		deltas++
		if e.base >= 0 {
			r.next[i], r.first[e.base] = r.first[e.base], int32(i)
			r.weight[e.base] += r.weight[i]
		}
	}
	return deltas
}

func (r *packResolver) external(h plumbing.Hash) (baseFrame, error) {
	size, err := r.bases.baseSize(h)
	if err != nil {
		return baseFrame{}, err
	}
	if err := r.spend(size); err != nil {
		return baseFrame{}, err
	}
	if size > largeObject {
		if err := r.acquire(); err != nil {
			return baseFrame{}, err
		}
	}
	typ, data, err := r.bases.readBase(h)
	return baseFrame{entry: noBase, outside: h, typ: typ, data: data, size: size, chain: size}, err
}

// children puts the delta most others build on last: its base is no longer needed by then, so few are held at once.
func (r *packResolver) children(i int32, h plumbing.Hash) []int32 {
	var out []int32
	if i != noBase {
		for c := r.first[i]; c != noBase; c = r.next[c] {
			out = append(out, c)
		}
	}
	refs := r.entries.refs
	at := sort.Search(len(refs), func(i int) bool { return bytes.Compare(refs[i].base[:], h[:]) >= 0 })
	for ; at < len(refs) && refs[at].base == h; at++ {
		e := r.entries.at(int(refs[at].entry))
		if e.placed {
			// A pack can hold an object twice; its first entry took them all. go-git may read them from the other one, whose
			// chain can be longer.
			r.costly = r.max > 0
			break
		}
		e.placed = true
		out = append(out, refs[at].entry)
	}
	for j, last := 0, len(out)-1; j < last; j++ {
		if r.weight[out[j]] > r.weight[out[last]] {
			out[j], out[last] = out[last], out[j]
		}
	}
	return out
}

func (r *packResolver) acquire() error {
	if r.leave != nil {
		return nil
	}
	leave, err := largeObjects.enter(r.ctx, r.account)
	if err != nil {
		return err
	}
	if err := largeObjects.take(r.ctx); err != nil {
		leave()
		return err
	}
	r.leave, r.turnEnds = leave, time.Now().Add(largeObjects.length)
	return nil
}

func (r *packResolver) release() {
	if r.leave != nil {
		largeObjects.end()
		r.leave()
		r.leave = nil
	}
}

// share gives the turn to a pack that waits for it, and comes back with its own next one. Nothing is held meanwhile, so
// that waiting packs take no memory.
func (r *packResolver) share() error {
	if r.leave == nil || largeObjects.waiting.Load() == 0 || time.Now().Before(r.turnEnds) {
		return nil
	}
	r.stack.drop()
	largeObjects.end()
	if err := largeObjects.take(r.ctx); err != nil {
		r.leave()
		r.leave = nil
		return err
	}
	r.resumed = true
	return nil
}

func (r *packResolver) tree(root baseFrame) (resolved int, err error) {
	defer r.release()
	r.stack = baseStack{frames: r.stack.frames[:0], max: r.maxHeld}
	stack := &r.stack
	stack.push(root)
	for len(stack.frames) > 0 {
		if err := r.ctx.Err(); err != nil {
			return resolved, err
		}
		at := len(stack.frames) - 1
		top := &stack.frames[at]
		if len(top.pending) == 0 {
			stack.pop()
			continue
		}
		if err := r.share(); err != nil {
			return resolved, err
		}
		i := top.pending[0]
		e := r.entries.at(int(i))
		if max(e.size, e.stored, top.size) > largeObject {
			if err := r.acquire(); err != nil {
				return resolved, err
			}
		}
		if err := r.load(stack); err != nil {
			return resolved, err
		}
		data, err := r.apply(top.data, e)
		if err != nil {
			return resolved, err
		}
		top.pending = top.pending[1:]
		r.object.start(top.typ, e.size)
		_, _ = r.object.Write(data)
		e.typ, e.hash = top.typ, r.object.sum()
		next := baseFrame{entry: i, typ: top.typ, data: data, size: e.size, chain: top.chain + e.size, deltas: top.deltas + e.stored, pending: r.children(i, e.hash)}
		if r.max > 0 && next.deltas > times(chainFactor, r.max) {
			r.costly = true
		}
		if r.max > 0 && next.chain > times(unpackFactor, r.max) {
			return resolved, &PackLimitError{Limit: r.max, kind: limitUnpacked}
		}
		if at+1 > maxDeltaDepth {
			return resolved, malformedPack("a delta chain is longer than %d", maxDeltaDepth)
		}
		if r.store != nil {
			if err := r.store(e, data); err != nil {
				return resolved, err
			}
		}
		resolved++
		if len(top.pending) == 0 && top.entry >= 0 {
			stack.hold(at, nil)
		}
		if len(next.pending) > 0 {
			stack.push(next)
		}
	}
	return resolved, nil
}

func (r *packResolver) load(stack *baseStack) error {
	if r.resumed {
		began := time.Now()
		defer func() {
			r.resumed, r.turnEnds = false, time.Now().Add(max(largeObjects.length, time.Since(began)))
		}()
	}
	top := len(stack.frames) - 1
	if stack.frames[top].data != nil {
		return nil
	}
	from := top
	for from > 0 && stack.frames[from].data == nil {
		from--
	}
	data := stack.frames[from].data
	if root := &stack.frames[from]; data == nil && root.entry == noBase {
		var err error
		if _, data, err = r.bases.readBase(root.outside); err != nil {
			return err
		}
		stack.hold(from, data)
	}
	if data == nil {
		e := r.entries.at(int(stack.frames[from].entry))
		if err := r.spend(e.size); err != nil {
			return err
		}
		var err error
		if data, err = r.inflate(e); err != nil {
			return err
		}
		if from == top || len(stack.frames[from].pending) > 0 {
			stack.hold(from, data)
		}
	}
	for i := from + 1; i <= top; i++ {
		if err := r.ctx.Err(); err != nil {
			return err
		}
		e := r.entries.at(int(stack.frames[i].entry))
		if err := r.spend(e.size + e.stored); err != nil {
			return err
		}
		var err error
		if data, err = r.apply(data, e); err != nil {
			return err
		}
		if i == top || len(stack.frames[i].pending) > 0 {
			stack.hold(i, data)
		}
	}
	return nil
}

func (r *packResolver) spend(n int64) error {
	if r.resumed {
		return nil
	}
	if r.rebuilt += n; r.max > 0 && r.rebuilt > r.maxRebuilt {
		return &PackLimitError{Limit: r.max, kind: limitUnpacked}
	}
	return nil
}

func (r *packResolver) apply(base []byte, e *packEntry) ([]byte, error) {
	delta, err := r.inflate(e)
	if err != nil {
		return nil, err
	}
	return patchDelta(base, delta, e.size)
}

func patchDelta(base, delta []byte, size int64) ([]byte, error) {
	from, delta, ok := deltaSize(delta)
	if !ok || from != int64(len(base)) {
		return nil, packfile.ErrInvalidDelta
	}
	if _, delta, ok = deltaSize(delta); !ok {
		return nil, packfile.ErrInvalidDelta
	}
	// The declared size is only allocated once the instructions are known to add up to it.
	var total int64
	if err := deltaPieces(base, delta, func(p []byte) { total += int64(len(p)) }); err != nil {
		return nil, err
	}
	if total != size {
		return nil, packfile.ErrInvalidDelta
	}
	out := make([]byte, 0, size)
	err := deltaPieces(base, delta, func(p []byte) { out = append(out, p...) })
	return out, err
}

func deltaPieces(base, delta []byte, emit func([]byte)) error {
	for len(delta) > 0 {
		cmd := delta[0]
		delta = delta[1:]
		switch {
		case cmd == 0:
			return packfile.ErrDeltaCmd
		case cmd&0x80 == 0:
			if int(cmd) > len(delta) {
				return packfile.ErrInvalidDelta
			}
			emit(delta[:cmd])
			delta = delta[cmd:]
		default:
			var at, n int
			for i := range 7 {
				if cmd&(1<<i) == 0 {
					continue
				}
				if len(delta) == 0 {
					return packfile.ErrInvalidDelta
				}
				if i < 4 {
					at |= int(delta[0]) << (8 * i)
				} else {
					n |= int(delta[0]) << (8 * (i - 4))
				}
				delta = delta[1:]
			}
			if n == 0 {
				n = 0x10000
			}
			if at+n > len(base) {
				return packfile.ErrInvalidDelta
			}
			emit(base[at : at+n])
		}
	}
	return nil
}

func (r *packResolver) inflate(e *packEntry) ([]byte, error) {
	rd, err := r.open(e)
	if err != nil {
		return nil, err
	}
	data := make([]byte, e.stored)
	_, err = io.ReadFull(rd, data)
	return data, err
}

func (r *packResolver) open(e *packEntry) (io.Reader, error) {
	section := io.NewSectionReader(r.pack, e.data(), 1<<62)
	if r.src == nil {
		r.src = bufio.NewReader(section)
	} else {
		r.src.Reset(section)
	}
	if r.zr != nil {
		return r.zr, r.zr.(zlib.Resetter).Reset(r.src, nil)
	}
	var err error
	r.zr, err = zlib.NewReader(r.src)
	return r.zr, err
}
