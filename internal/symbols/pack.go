package symbols

import (
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"slices"
	"strings"
)

// Packed is a File as it is stored: keys to find it by, and its places compressed.
type Packed struct {
	Defines, Uses []int64
	Data          []byte
}

// Key stands for a name in the index, which holds numbers because they are smaller. Two names can share one, so a
// match is checked with Find. The repository is part of it so that a name costs nothing for other repositories' use.
func Key(repoID int64, family, name string) int64 {
	h := fnv.New64a()
	_, _ = h.Write(binary.AppendVarint(nil, repoID))
	_, _ = io.WriteString(h, family)
	_, _ = h.Write([]byte{0})
	_, _ = io.WriteString(h, name)
	return int64(h.Sum64())
}

// Stored by index: append only, or raise Version.
var kinds = []Kind{"", Function, Method, Class, Struct, Interface, Trait, Enum, Type, Constant, Variable, Field, Macro, Module, Declaration}

var errCorrupt = errors.New("corrupt symbol data")

func Pack(repoID int64, family string, f *File) Packed {
	byName := map[string]*File{}
	of := func(name string) *File {
		if byName[name] == nil {
			byName[name] = &File{}
		}
		return byName[name]
	}
	for _, d := range f.Definitions {
		n := of(d.Name)
		n.Definitions = append(n.Definitions, d)
	}
	for _, r := range f.References {
		n := of(r.Name)
		n.References = append(n.References, r)
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	slices.Sort(names)

	var p Packed
	var raw []byte
	for _, name := range names {
		n := byName[name]
		key := Key(repoID, family, name)
		if len(n.Definitions) > 0 {
			p.Defines = append(p.Defines, key)
		}
		if len(n.References) > 0 {
			p.Uses = append(p.Uses, key)
		}
		var places []byte
		places = binary.AppendUvarint(places, uint64(len(n.Definitions)))
		for _, d := range n.Definitions {
			places = binary.AppendUvarint(places, uint64(max(slices.Index(kinds, d.Kind), 0)))
			places = binary.AppendUvarint(places, uint64(d.Line))
			places = binary.AppendUvarint(places, uint64(d.Col))
		}
		line := 0
		for _, r := range n.References {
			places = binary.AppendUvarint(places, uint64(r.Line-line))
			places = binary.AppendUvarint(places, uint64(r.Col))
			line = r.Line
		}
		raw = binary.AppendUvarint(raw, uint64(len(name)))
		raw = append(raw, name...)
		raw = binary.AppendUvarint(raw, uint64(len(places)))
		raw = append(raw, places...)
	}
	var out bytes.Buffer
	w, _ := flate.NewWriter(&out, flate.DefaultCompression)
	_, _ = w.Write(raw)
	_ = w.Close()
	p.Data = out.Bytes()
	return p
}

// Find returns the first limit definitions and the first limit references of one name.
func (p *Packed) Find(name string, limit int) (File, error) {
	var f File
	z := flate.NewReader(bytes.NewReader(p.Data))
	defer func() { _ = z.Close() }()
	r := bufio.NewReader(z)
	for {
		n, err := binary.ReadUvarint(r)
		if errors.Is(err, io.EOF) {
			return f, nil
		}
		if err != nil || n > maxNameBytes {
			return f, fmt.Errorf("%w: name: %v", errCorrupt, err)
		}
		at := make([]byte, n)
		if _, err := io.ReadFull(r, at); err != nil {
			return f, fmt.Errorf("%w: name: %v", errCorrupt, err)
		}
		size, err := binary.ReadUvarint(r)
		if err != nil || size > 32*MaxBytes {
			return f, fmt.Errorf("%w: size: %v", errCorrupt, err)
		}
		if order := strings.Compare(string(at), name); order > 0 {
			return f, nil
		} else if order < 0 {
			if _, err := r.Discard(int(size)); err != nil {
				return f, fmt.Errorf("%w: %v", errCorrupt, err)
			}
			continue
		}
		places := make([]byte, size)
		if _, err := io.ReadFull(r, places); err != nil {
			return f, fmt.Errorf("%w: places: %v", errCorrupt, err)
		}
		return unpack(name, places, limit)
	}
}

func unpack(name string, b []byte, limit int) (File, error) {
	var f File
	bad := false
	next := func() int {
		v, n := binary.Uvarint(b)
		if n <= 0 || v > 1<<31 {
			bad, b = true, nil
			return 0
		}
		b = b[n:]
		return int(v)
	}
	for n := next(); n > 0 && !bad; n-- {
		kind := next()
		if kind >= len(kinds) {
			return f, errCorrupt
		}
		at := Position{Line: next(), Col: next()}
		if len(f.Definitions) < limit {
			f.Definitions = append(f.Definitions, Definition{Name: name, Kind: kinds[kind], Position: at})
		}
	}
	line := 0
	for len(b) > 0 && len(f.References) < limit {
		line += next()
		f.References = append(f.References, Reference{Name: name, Position: Position{Line: line, Col: next()}})
	}
	if bad {
		return File{}, errCorrupt
	}
	return f, nil
}

func Families() []string {
	var out []string
	for _, g := range grammars {
		if !slices.Contains(out, g.family) {
			out = append(out, g.family)
		}
	}
	slices.Sort(out)
	return out
}
