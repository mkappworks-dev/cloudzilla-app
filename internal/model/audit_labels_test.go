package model

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestAuditChoices_CoverEveryConstant(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "audit_log.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var actions, targets []string
	ast.Inspect(f, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || len(spec.Values) != 1 {
			return true
		}
		lit, ok := spec.Values[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		v, _ := strconv.Unquote(lit.Value)
		switch name := spec.Names[0].Name; {
		case strings.HasPrefix(name, "AuditAction"):
			actions = append(actions, v)
		case strings.HasPrefix(name, "AuditTarget"):
			targets = append(targets, v)
		}
		return true
	})
	for _, v := range actions {
		if AuditActionLabel(v) == "" {
			t.Errorf("action %q has no label in AuditActions", v)
		}
	}
	for _, v := range targets {
		if AuditTargetLabel(v) == "" {
			t.Errorf("target type %q has no label in AuditTargetTypes", v)
		}
	}
	for _, c := range AuditActions {
		if !slices.Contains(actions, c.Value) {
			t.Errorf("AuditActions lists %q, which is not a constant", c.Value)
		}
	}
}
