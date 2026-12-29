package symbols

import (
	"context"

	ts "github.com/odvcencio/gotreesitter"
)

const OutlineMax = 1000

// An Entry without a Kind is the name of a type whose methods follow but that isn't itself defined right above them.
type Entry struct {
	Name  string
	Kind  Kind
	Line  int
	Depth int
}

type Outline struct {
	Entries []Entry
	Cut     bool
	Partly  bool
}

func OutlineOf(ctx context.Context, filePath string, src []byte) (*Outline, error) {
	a, err := analyse(ctx, filePath, src)
	if err != nil {
		return nil, err
	}
	return a.outline(), nil
}

// A variable or constant holds what its value defines. A loop's variable doesn't hold the loop's body.
var valued = set("variable_declarator var_spec const_spec assignment assignment_expression enum_constant")

type span struct {
	start, end uint32
}

type outlined struct {
	Entry
	at    uint32
	owner string
	span
}

func listed(o *occurrence) bool {
	shared := o.owner == nil || o.owner.kind == fileScope
	switch o.kind {
	case Function, Method, Class, Struct, Interface, Trait, Enum, Type, Macro, Module:
		return true
	case Constant, Declaration:
		return shared
	case Variable:
		return shared && !o.in.inFunction()
	}
	return false
}

func (s *scope) inFunction() bool {
	for ; s != nil && s.kind != classScope; s = s.parent {
		if s.kind == funcScope || s.kind == closureScope {
			return true
		}
	}
	return false
}

func (w *walker) list(o *occurrence, at uint32) {
	_, up, _ := w.rule()
	up = max(up, 1)
	if w.up(up).field == "left" {
		up++
	}
	node := w.up(up).node
	d := outlined{Entry: Entry{Name: o.text, Kind: o.kind, Line: o.Line}, at: at, owner: w.typeOutside(w.up(up))}
	if o.kind != Variable && o.kind != Constant || valued[w.up(up).typ] {
		d.span = span{node.StartByte(), node.EndByte()}
	}
	w.outlined = append(w.outlined, d)
}

func (w *walker) typeOutside(at frame) string {
	if at.typ == "method_declaration" {
		return w.typeName(at.node.ChildByFieldName("receiver", w.lang))
	}
	if w.up(1).typ == "qualified_identifier" {
		if s := w.up(1).node.ChildByFieldName("scope", w.lang); s != nil {
			return w.typeName(s)
		}
		return ""
	}
	if w.up(1).node == at.node && w.up(2).typ == "declaration_list" && w.up(3).typ == "impl_item" {
		return w.typeName(w.up(3).node.ChildByFieldName("type", w.lang))
	}
	return ""
}

func (w *walker) typeName(n *ts.Node) string {
	for range maxPattern {
		if n == nil || n.EndByte()-n.StartByte() <= maxNameBytes && n.NamedChildCount() == 0 {
			break
		}
		next := n.ChildByFieldName("type", w.lang)
		if next == nil {
			next = n.ChildByFieldName("name", w.lang)
		}
		if next == nil {
			next = n.NamedChild(0)
		}
		n = next
	}
	if n == nil || n.EndByte()-n.StartByte() > maxNameBytes {
		return ""
	}
	return n.Text(w.src)
}

func (a *analysis) outline() *Outline {
	out := &Outline{Partly: a.partly}
	type container struct {
		span
		depth int
	}
	var inside []container
	var last []int // the latest entry at each depth, under the current parent
	add := func(e Entry) bool {
		if len(out.Entries) == OutlineMax {
			out.Cut = true
			return false
		}
		last = append(last[:min(len(last), e.Depth)], len(out.Entries))
		out.Entries = append(out.Entries, e)
		return true
	}
	for i := range a.outlined {
		d := &a.outlined[i]
		for n := len(inside); n > 0 && (inside[n-1].end <= d.at || inside[n-1].span == d.span); n = len(inside) {
			inside = inside[:n-1]
		}
		if n := len(inside); n > 0 {
			d.Depth = inside[n-1].depth + 1
		}
		var above Entry
		if d.Depth < len(last) {
			above = out.Entries[last[d.Depth]]
		}
		if d.Kind == Type && above.Name == d.Name && above.Kind.IsType() && above.Kind != Type {
			continue // typedef struct Node { … } Node
		}
		if d.owner != "" {
			if above.Name != d.owner || above.Kind != "" && !above.Kind.IsType() {
				if !add(Entry{Name: d.owner, Depth: d.Depth}) {
					break
				}
			}
			d.Depth++
		}
		if !add(d.Entry) {
			break
		}
		inside = append(inside, container{d.span, d.Depth})
	}
	return out
}
