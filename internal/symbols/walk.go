package symbols

import (
	"context"
	"fmt"
	"time"
	"unicode"
	"unicode/utf8"

	ts "github.com/odvcencio/gotreesitter"
)

const (
	// Nesting past these is not code anyone wrote; without a bound each name would cost its whole depth.
	maxScopeDepth = 100
	maxPattern    = 24
	checkEvery    = 1 << 12
)

type scope struct {
	kind   scopeKind
	parent *scope
	depth  int
	locals map[string]Kind
	// Names the code says belong to an outer scope, such as Python's `global x`.
	outer map[string]bool
	// Members seen once already, such as `self.x`.
	members map[string]bool
}

type occurrence struct {
	text  string
	kind  Kind
	leaf  leafKind
	use   Use
	width int
	Position
	in    *scope
	owner *scope
}

type analysis struct {
	names []occurrence
	file  *scope
}

type frame struct {
	node  *ts.Node
	typ   string
	field string
	opens bool
}

type walker struct {
	*analysis
	g     *grammar
	lang  *ts.Language
	src   []byte
	path  []frame
	scope *scope
}

func walk(ctx context.Context, g *grammar, tree *ts.Tree, src []byte) (*analysis, error) {
	file := &scope{kind: fileScope}
	w := &walker{analysis: &analysis{file: file}, g: g, lang: tree.Language(), src: src, scope: file}
	cur := ts.NewTreeCursorFromTree(tree)
	deadline := time.Now().Add(parseTimeout)
	for n := 0; ; n++ {
		if n%checkEvery == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if time.Now().After(deadline) {
				return nil, fmt.Errorf("%w: too many names", ErrGaveUp)
			}
		}
		if w.enter(cur.CurrentNode(), cur.CurrentFieldName()) && cur.GotoFirstChild() {
			continue
		}
		w.leave()
		for !cur.GotoNextSibling() {
			if !cur.GotoParent() {
				w.resolve()
				return w.analysis, nil
			}
			w.leave()
		}
	}
}

func (w *walker) enter(n *ts.Node, field string) bool {
	typ := n.Type(w.lang)
	kind := w.g.scopes[typ]
	if kind == blockScope && len(w.path) > 0 {
		// The braces of a function are the same scope as its parameters.
		if k := w.g.scopes[w.path[len(w.path)-1].typ]; k == funcScope || k == closureScope || k == openScope {
			kind = 0
		}
	}
	opens := kind != 0 && kind != openScope && w.scope.depth < maxScopeDepth
	if opens {
		w.scope = &scope{kind: kind, parent: w.scope, depth: w.scope.depth + 1}
	}
	w.path = append(w.path, frame{node: n, typ: typ, field: field, opens: opens})
	if leaf := w.g.names[typ]; leaf != 0 && n.IsNamed() {
		w.name(n, leaf)
		return false
	}
	return true
}

func (w *walker) leave() {
	last := len(w.path) - 1
	if w.path[last].opens {
		w.scope = w.scope.parent
	}
	w.path[last] = frame{}
	w.path = w.path[:last]
}

// up is the frame i levels above the current node, or an empty one.
func (w *walker) up(i int) frame {
	if i = len(w.path) - 1 - i; i < 0 {
		return frame{}
	}
	return w.path[i]
}

// edgeAt is the parent and field through which the node i levels up is reached.
func (w *walker) edgeAt(i int) edge {
	return edge{w.up(i + 1).typ, w.up(i).field}
}

func (w *walker) name(n *ts.Node, leaf leafKind) {
	if n.EndByte()-n.StartByte() > maxNameBytes || n.EndByte() <= n.StartByte() {
		return
	}
	at := n.StartPoint()
	o := occurrence{text: n.Text(w.src), leaf: leaf, in: w.scope, Position: Position{Line: int(at.Row) + 1, Col: int(at.Column)}}
	o.width = len(o.text)
	parent := w.edgeAt(0)
	if w.g.ignore[parent] {
		return
	}
	if w.g.rename != nil && !w.g.rename(w, &o) {
		return
	}
	if o.text == "" || o.text == "_" || w.g.builtins[o.text] {
		return
	}
	if w.g.members[parent] || w.g.memberOf[parent] != (edge{}) && w.g.memberOf[parent] == w.edgeAt(1) {
		o.leaf = memberName
	}
	o.use = w.use(leaf)
	if w.g.outer[parent.parent] {
		if w.scope.outer == nil {
			w.scope.outer = map[string]bool{}
		}
		w.scope.outer[o.text] = true
	} else {
		w.define(&o)
	}
	w.names = append(w.names, o)
}

func (w *walker) use(leaf leafKind) Use {
	e := w.edgeAt(0)
	if leaf == typeName || e.field == "type" || w.g.types[e] {
		return TypeUse
	}
	if w.g.calls[e] || w.g.members[e] && w.g.calls[w.edgeAt(1)] {
		return CallUse
	}
	return AnyUse
}

func (w *walker) define(o *occurrence) {
	r, at, seen := w.rule()
	if r.kind == "" && w.g.extra != nil {
		r = w.g.extra(w, o)
		at = 1
	}
	if r.kind == "" {
		return
	}
	node := w.up(at).node
	kind := r.kind
	switch {
	case r.needs&hasBody != 0 && node.ChildByFieldName("body", w.lang) == nil:
		return
	case r.needs&maybeFunction != 0 && w.isFunction(node):
		kind = Function
	case r.needs&onlyFunction != 0 && !w.isFunction(node):
		return
	case r.needs&goType != 0:
		kind = goTypeKind(node, w.lang)
	case r.needs&lowerCase != 0 && startsUpper(o.text):
		return
	}
	if (kind == Variable || kind == Parameter) && o.leaf == typeName {
		return
	}
	if k := w.g.leafKinds[w.up(0).typ]; k != "" && kind == Variable {
		kind = k
	}
	if kind == Variable || kind == Field || kind == Declaration {
		if seen.function {
			kind = Declaration
		} else if seen.qualified && kind == Variable {
			kind = Field
		}
	} else if seen.qualified && kind == Function {
		kind = Method
	}

	owner := w.scope
	if kind == Alias {
		owner = w.file
	} else if node := w.up(at); node.opens && kind != Variable && kind != Parameter && kind != TypeParam && at > 0 {
		// The name of a function belongs outside it, its parameters inside.
		owner = w.scopeAbove(at)
	}
	if kind != TypeParam {
		for owner.kind == genericScope {
			owner = owner.parent
		}
	}
	if w.g.hoists[w.up(at+1).typ] {
		for owner.kind == blockScope {
			owner = owner.parent
		}
	}
	if owner.kind == classScope {
		switch {
		case kind == Function:
			kind = Method
		case kind == Variable || r.needs&component != 0:
			kind = Field
		}
	}
	if kind == Parameter && (owner.kind == fileScope || owner.kind == classScope) {
		// A prototype's parameter has no body it could be used in.
		o.kind, o.owner = kind, &scope{}
		return
	}

	member := kind == Field || kind == Method || o.leaf == memberName && kind == Variable
	if member || owner.kind == classScope && kind != TypeParam {
		if first := firstMember(owner, o.text); !first && r.needs&once != 0 {
			return
		}
		o.kind = kind
		return
	}
	if r.needs&once != 0 && assigned(owner, o.text) {
		return
	}
	if owner.locals == nil {
		owner.locals = map[string]Kind{}
	}
	if _, ok := owner.locals[o.text]; !ok {
		owner.locals[o.text] = kind
	}
	o.kind = kind
	o.owner = owner
}

func firstMember(s *scope, name string) bool {
	for s.kind != classScope && s.kind != fileScope {
		s = s.parent
	}
	if s.members[name] {
		return false
	}
	if s.members == nil {
		s.members = map[string]bool{}
	}
	s.members[name] = true
	return true
}

func assigned(s *scope, name string) bool {
	for ; s != nil; s = s.parent {
		if _, ok := s.locals[name]; ok || s.outer[name] {
			return true
		}
		if s.kind != closureScope {
			return false
		}
	}
	return false
}

func (w *walker) scopeAbove(at int) *scope {
	s := w.scope
	for i := 0; i <= at; i++ {
		if w.up(i).opens {
			s = s.parent
		}
	}
	return s
}

type passed struct {
	function, qualified bool
}

// rule finds what the pattern around the current name defines, and how many levels up it was found.
func (w *walker) rule() (rule, int, passed) {
	var seen passed
	for i := 0; i < maxPattern; i++ {
		e := w.edgeAt(i)
		if r, ok := w.g.defs[e]; ok {
			return r, i + 1, seen
		}
		via, ok := w.g.via[e]
		if !ok {
			break
		}
		switch via {
		case functionPart:
			seen.function = true
		case groupPart:
			// `int (*f)(int)` is a variable: the group comes before the function part.
			for j := i + 1; j < maxPattern && w.g.via[w.edgeAt(j)] == functionPart; j++ {
				i = j
			}
		case qualifiedPart:
			seen.qualified = true
		}
	}
	return rule{}, 0, seen
}

func (w *walker) isFunction(n *ts.Node) bool {
	for _, field := range [...]string{"value", "right"} {
		if v := n.ChildByFieldName(field, w.lang); v != nil {
			return w.g.functions[v.Type(w.lang)]
		}
	}
	return false
}

func goTypeKind(n *ts.Node, lang *ts.Language) Kind {
	if t := n.ChildByFieldName("type", lang); t != nil {
		switch t.Type(lang) {
		case "struct_type":
			return Struct
		case "interface_type":
			return Interface
		}
	}
	return Type
}

func startsUpper(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsUpper(r)
}

// resolve runs after the walk because a scope's names are only complete once it has been read to its end.
func (a *analysis) resolve() {
	for i := range a.names {
		o := &a.names[i]
		if o.owner == nil && o.kind == "" && o.leaf != memberName {
			o.owner = lookup(o)
		}
		if o.owner != nil && o.owner.kind == fileScope && o.owner.locals[o.text] != Alias {
			o.owner = nil
		}
	}
}

func lookup(o *occurrence) *scope {
	for s := o.in; s != nil; s = s.parent {
		if s.outer[o.text] {
			continue
		}
		if k, ok := s.locals[o.text]; ok && (o.leaf != typeName || k.IsType() || k == Alias) {
			return s
		}
	}
	return nil
}

func (a *analysis) shared() *File {
	f := &File{}
	for i := range a.names {
		if o := &a.names[i]; o.owner == nil {
			f.add(o)
		}
	}
	return f
}

func (f *File) add(o *occurrence) {
	if o.kind != "" {
		f.Definitions = append(f.Definitions, Definition{Name: o.text, Kind: o.kind, Position: o.Position})
	} else {
		f.References = append(f.References, Reference{Name: o.text, Position: o.Position})
	}
}

func (a *analysis) target(i int) Target {
	at := &a.names[i]
	t := Target{Name: at.text, Use: at.use, Position: at.Position}
	if at.owner == nil {
		return t
	}
	t.Local = &File{}
	for j := range a.names {
		if o := &a.names[j]; o.owner == at.owner && o.text == at.text {
			t.Local.add(o)
		}
	}
	return t
}
