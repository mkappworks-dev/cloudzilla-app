package symbols

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	ts "github.com/odvcencio/gotreesitter"
	"golang.org/x/sync/semaphore"
)

const Version = 3

const (
	MaxBytes = 512 << 10

	maxNameBytes = 200
	binarySniff  = 8000

	// Not a share of the CPUs: what parsing can take must not grow with the machine.
	MaxParses  = 2
	aloneBytes = 64 << 10

	// The parser empties its own page pool only after up to a minute without a parse.
	releaseAfter = 65 * time.Second
)

var (
	parseTimeout       = 500 * time.Millisecond * raceSlowdown
	parseMemory  int64 = 64 << 20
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

type File struct {
	Definitions []Definition
	References  []Reference
}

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

func Skipped(err error) bool {
	return errors.Is(err, ErrUnsupported) || errors.Is(err, ErrTooLarge) || errors.Is(err, ErrBinary) || errors.Is(err, ErrGaveUp)
}

func Language(filePath string) string {
	return extensions[strings.ToLower(path.Ext(filePath))]
}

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

var slots = semaphore.NewWeighted(MaxParses)

var idle = time.AfterFunc(releaseAfter, release)

// The parser keeps up to 512 MB of arenas in a global the garbage collector can't empty, and an idle server collects
// nothing for minutes. The grammars stay: the parser's caches would leak each one that is loaded again.
func release() {
	ts.DrainArenaPools()
	runtime.GC() // a sync.Pool gives its memory up at the second collection, which FreeOSMemory is
	debug.FreeOSMemory()
}

type meterKey struct{}

// Metered reports the parsing time of ctx's calls as slot time: a second that takes every slot counts MaxParses times.
// Waiting for a slot isn't counted. spent can be called from several goroutines at once.
func Metered(ctx context.Context, spent func(time.Duration)) context.Context {
	return context.WithValue(ctx, meterKey{}, spent)
}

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
	held := int64(1)
	if len(src) > aloneBytes {
		held = MaxParses
	}
	if err := slots.Acquire(ctx, held); err != nil {
		return nil, err
	}
	since := time.Now()
	giveBack := func() {
		if spent, ok := ctx.Value(meterKey{}).(func(time.Duration)); ok {
			spent(time.Since(since) * time.Duration(held))
		}
		slots.Release(held)
	}
	defer func() {
		giveBack()
		idle.Reset(releaseAfter)
	}()
	defer func() {
		if r := recover(); r != nil {
			a, err = nil, fmt.Errorf("%w: panic: %v", ErrGaveUp, r)
		}
	}()
	tree, err := g.parse(src, held == MaxParses)
	// The parser charges a file for memory that others left in its pools or are using, so only a parse alone says that
	// the file itself is over the limit.
	if held < MaxParses && tree != nil && tree.ParseStopReason() == ts.ParseStopMemoryBudget {
		tree.Release()
		giveBack()
		held = 0
		if err := slots.Acquire(ctx, MaxParses); err != nil {
			return nil, err
		}
		held, since = MaxParses, time.Now()
		tree, err = g.parse(src, true)
	}
	if tree != nil {
		defer tree.Release()
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrGaveUp, err)
	}
	return walk(ctx, g, tree, src)
}
