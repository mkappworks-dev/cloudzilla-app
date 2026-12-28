package symbols

import (
	"strings"
	"sync"

	ts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars/c"
	"github.com/odvcencio/gotreesitter/grammars/cpp"
	golang "github.com/odvcencio/gotreesitter/grammars/go"
	"github.com/odvcencio/gotreesitter/grammars/javascript"
	"github.com/odvcencio/gotreesitter/grammars/tsx"
	"github.com/odvcencio/gotreesitter/grammars/typescript"
)

var extensions = map[string]string{
	".go": "go", ".templ": "templ",
	".js": "javascript", ".jsx": "javascript", ".mjs": "javascript", ".cjs": "javascript",
	".ts": "typescript", ".mts": "typescript", ".cts": "typescript", ".tsx": "tsx",
	".py": "python", ".pyi": "python",
	".java": "java",
	".cs":   "csharp",
	".c":    "c", ".h": "c",
	".cpp": "cpp", ".cc": "cpp", ".cxx": "cpp", ".hpp": "cpp", ".hh": "cpp", ".hxx": "cpp",
	".rs":  "rust",
	".rb":  "ruby",
	".php": "php",
}

// edge is a place in a syntax tree: a parent's type and the field a child sits in, written "parent.field" below.
type edge struct {
	parent, field string
}

type leafKind int

const (
	plainName leafKind = iota + 1
	// memberName is reached through another value, so it never means a local variable.
	memberName
	typeName
)

type scopeKind int

const (
	fileScope scopeKind = iota + 1
	funcScope
	// closureScope assigns to the variables around it, as a Ruby block does.
	closureScope
	classScope
	blockScope
	// genericScope holds type parameters only.
	genericScope
	// openScope hides nothing: what its block defines is visible from outside.
	openScope
)

type need int

const (
	// once: only the first assignment in a scope defines the name.
	once need = 1 << iota
	hasBody
	maybeFunction
	onlyFunction
	goType
	// lowerCase: a pattern such as Rust's `MAX => …` uses a constant.
	lowerCase
	// component: a record's parameter is a field too.
	component
)

type rule struct {
	kind  Kind
	needs need
}

type part int

const (
	plainPart part = iota
	functionPart
	groupPart
	qualifiedPart
)

type grammar struct {
	family string
	pool   func() *ts.ParserPool

	names     map[string]leafKind
	leafKinds map[string]Kind
	scopes    map[string]scopeKind
	defs      map[edge]rule
	// via edges lead from a name up through a pattern or declarator to the edge that has the rule.
	via       map[edge]part
	members   map[edge]bool
	memberOf  map[edge]edge
	calls     map[edge]bool
	types     map[edge]bool
	ignore    map[edge]bool
	outer     map[string]bool
	builtins  map[string]bool
	hoists    map[string]bool
	functions map[string]bool

	rename func(*walker, *occurrence) bool
	extra  func(*walker, *occurrence) rule
}

func pool(load func() *ts.Language) func() *ts.ParserPool {
	return sync.OnceValue(func() *ts.ParserPool {
		return ts.NewParserPool(load(), ts.WithParserPoolTimeoutMicros(uint64(parseTimeout.Microseconds())), ts.WithParserPoolMemoryBudgetBytes(parseMemory))
	})
}

func toEdge(s string) edge {
	parent, field, _ := strings.Cut(s, ".")
	return edge{parent, field}
}

func edges(list string) map[edge]bool {
	m := map[edge]bool{}
	for _, s := range strings.Fields(list) {
		m[toEdge(s)] = true
	}
	return m
}

func set(list string) map[string]bool {
	m := map[string]bool{}
	for _, s := range strings.Fields(list) {
		m[s] = true
	}
	return m
}

type definition struct {
	kind  Kind
	needs need
	at    string
}

func defs(list ...definition) map[edge]rule {
	m := map[edge]rule{}
	for _, d := range list {
		for e := range edges(d.at) {
			m[e] = rule{d.kind, d.needs}
		}
	}
	return m
}

func byName[V any](lists map[string]V) map[string]V {
	m := map[string]V{}
	for list, v := range lists {
		for _, s := range strings.Fields(list) {
			m[s] = v
		}
	}
	return m
}

func byEdge[V any](lists map[string]V) map[edge]V {
	m := map[edge]V{}
	for list, v := range lists {
		for e := range edges(list) {
			m[e] = v
		}
	}
	return m
}

var grammars = map[string]*grammar{
	"go":         golangGrammar(golang.Language),
	"templ":      templGrammar(),
	"javascript": scriptGrammar(javascript.Language),
	"typescript": scriptGrammar(typescript.Language),
	"tsx":        scriptGrammar(tsx.Language),
	"python":     pythonGrammar(),
	"java":       javaGrammar(),
	"csharp":     csharpGrammar(),
	"c":          cGrammar(c.Language),
	"cpp":        cGrammar(cpp.Language),
	"rust":       rustGrammar(),
	"ruby":       rubyGrammar(),
	"php":        phpGrammar(),
}
