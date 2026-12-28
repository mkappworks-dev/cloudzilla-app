// Package symbols finds the names a source file defines and uses, by parsing it.
package symbols

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// Version must go up with every change to what a file yields, so stored results are built again.
const Version = 1

const (
	MaxBytes = 512 << 10

	parseTimeout = 500 * time.Millisecond
	parseMemory  = 64 << 20
	maxNameBytes = 200
	binarySniff  = 8000
)

type Kind string

const (
	Function    Kind = "function"
	Method      Kind = "method"
	Class       Kind = "class"
	Struct      Kind = "struct"
	Interface   Kind = "interface"
	Trait       Kind = "trait"
	Enum        Kind = "enum"
	Type        Kind = "type"
	Constant    Kind = "constant"
	Variable    Kind = "variable"
	Field       Kind = "field"
	Macro       Kind = "macro"
	Module      Kind = "module"
	Declaration Kind = "declaration"
	Parameter   Kind = "parameter"
	TypeParam   Kind = "type parameter"
	Alias       Kind = "import alias"
)

func (k Kind) Callable() bool {
	switch k {
	case Function, Method, Class, Macro:
		return true
	}
	return false
}

func (k Kind) IsType() bool {
	switch k {
	case Class, Struct, Interface, Trait, Enum, Type, TypeParam:
		return true
	}
	return false
}

// Use is what the code around a name says it must be.
type Use int

const (
	AnyUse Use = iota
	CallUse
	TypeUse
)

func (u Use) Matches(k Kind) bool {
	switch u {
	case CallUse:
		return k.Callable()
	case TypeUse:
		return k.IsType()
	}
	return false
}

// Position has a 1-based line and a 0-based column in bytes.
type Position struct {
	Line, Col int
}

type Definition struct {
	Name string
	Kind Kind
	Position
}

type Reference struct {
	Name string
	Position
}

// File is what other files can see of one: names that mean something only inside a function are left out.
type File struct {
	Definitions []Definition
	References  []Reference
}

// Target is a name in a file, with every place in that file that means the same. Local says no other file can see it.
type Target struct {
	Name string
	Use  Use
	Position
	Local  bool
	Places File
}

var (
	ErrUnsupported = errors.New("language has no symbols")
	ErrTooLarge    = errors.New("file is too large to parse")
	ErrBinary      = errors.New("file is binary")
	ErrGaveUp      = errors.New("parser gave up on the file")
)

// Skipped reports whether err says something lasting about the content, unlike a cancelled context.
func Skipped(err error) bool {
	return errors.Is(err, ErrUnsupported) || errors.Is(err, ErrTooLarge) || errors.Is(err, ErrBinary) || errors.Is(err, ErrGaveUp)
}

// Language names the grammar for a path, or "".
func Language(filePath string) string {
	return extensions[strings.ToLower(path.Ext(filePath))]
}

// Family is the group of languages that can use each other's names, or "".
func Family(filePath string) string {
	if g := grammars[Language(filePath)]; g != nil {
		return g.family
	}
	return ""
}

func Parse(ctx context.Context, filePath string, src []byte) (*File, error) {
	a, err := analyse(ctx, filePath, src)
	if err != nil {
		return nil, err
	}
	return a.shared(), nil
}

// At finds the name at a 1-based line and a 0-based column in UTF-16 units, which is what a browser counts in.
func At(ctx context.Context, filePath string, src []byte, line, col int) (Target, bool, error) {
	a, err := analyse(ctx, filePath, src)
	if err != nil {
		return Target{}, false, err
	}
	byteCol, ok := byteColumn(src, line, col)
	if !ok {
		return Target{}, false, nil
	}
	for i := range a.names {
		n := &a.names[i]
		if n.Line == line && n.Col <= byteCol && byteCol < n.Col+n.width {
			return a.target(i), true, nil
		}
	}
	return Target{}, false, nil
}

// Named finds a name wherever the file uses it, taking a place other files can see over a local one.
func Named(ctx context.Context, filePath string, src []byte, name string) (Target, bool, error) {
	a, err := analyse(ctx, filePath, src)
	if err != nil {
		return Target{}, false, err
	}
	found := -1
	for i := range a.names {
		if a.names[i].text != name {
			continue
		}
		if a.names[i].owner == nil {
			return a.target(i), true, nil
		}
		if found < 0 {
			found = i
		}
	}
	if found < 0 {
		return Target{}, false, nil
	}
	return a.target(found), true, nil
}

func byteColumn(src []byte, line, col int) (int, bool) {
	if line < 1 || col < 0 {
		return 0, false
	}
	for ; line > 1; line-- {
		i := bytes.IndexByte(src, '\n')
		if i < 0 {
			return 0, false
		}
		src = src[i+1:]
	}
	at := 0
	for col > 0 {
		r, n := utf8.DecodeRune(src[at:])
		if n == 0 || r == '\n' {
			return 0, false
		}
		at += n
		col -= max(utf16.RuneLen(r), 1)
	}
	return at, true
}

var slots = make(chan struct{}, max(2, runtime.GOMAXPROCS(0)/2))

func analyse(ctx context.Context, filePath string, src []byte) (a *analysis, err error) {
	g := grammars[Language(filePath)]
	switch {
	case g == nil:
		return nil, ErrUnsupported
	case len(src) > MaxBytes:
		return nil, ErrTooLarge
	case bytes.IndexByte(src[:min(len(src), binarySniff)], 0) >= 0:
		return nil, ErrBinary
	}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() {
		if r := recover(); r != nil {
			a, err = nil, fmt.Errorf("%w: panic: %v", ErrGaveUp, r)
		}
	}()
	tree, err := g.pool().ParseStrict(src)
	if tree != nil {
		defer tree.Release()
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrGaveUp, err)
	}
	return walk(ctx, g, tree, src)
}
