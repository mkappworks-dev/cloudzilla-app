package workflow

import (
	"errors"
	"maps"
	"strings"
	"testing"
)

func TestResolveEnv(t *testing.T) {
	ctx := Context{
		Env:     map[string]string{"A": "outer", "X": "${{ secrets.S }}"},
		Secrets: map[string]string{"S": "s"},
	}
	got, err := ResolveEnv(map[string]string{
		"A": "${{ env.A }}+", "B": "${{ env.C }}", "C": "${{ secrets.S }}", "D": "${{ env.B }}", "E": "${{ env.X }}",
	}, ctx)
	want := map[string]string{"A": "outer+", "B": "s", "C": "s", "D": "", "E": "${{ secrets.S }}"}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("got %q, %v, want %q", got, err, want)
	}
	ctx.Env = map[string]string{"BIG": strings.Repeat("x", 1<<20)}
	big := map[string]string{}
	for _, k := range strings.Split("ABCDE", "") {
		big[k] = "${{ env.BIG }}"
	}
	if _, err := ResolveEnv(big, ctx); !errors.Is(err, ErrEnvTooLarge) {
		t.Errorf("5 MiB: err = %v", err)
	}
}

func TestInterpolate_CheckSeesOnlyWhatARunProduced(t *testing.T) {
	refused := errors.New("refused")
	ctx := Context{
		GitHub: map[string]string{"actor": "app"}, Env: map[string]string{"E": "app"},
		Steps: map[string]map[string]string{"s": {"o": "app"}}, NeedsOutputs: map[string]map[string]string{"n": {"o": "app"}},
		Check: func(v string) error {
			if strings.Contains(v, "app") {
				return refused
			}
			return nil
		},
	}
	for in, want := range map[string]error{
		"app/${{ github.actor }}": nil, "${{ env.none }}app": nil,
		"${{ env.E }}": refused, "${{ steps.s.outputs.o }}": refused, "x-${{ format('{0}', needs.n.outputs.o) }}": refused,
	} {
		if _, err := Interpolate(in, ctx); err != want {
			t.Errorf("%s: err = %v, want %v", in, err, want)
		}
	}
}

func TestCompareBudget_IsSharedByExpressions(t *testing.T) {
	ctx := Context{NeedsOutputs: map[string]map[string]string{"a": {"x": strings.Repeat("x", 1<<20)}}, CompareBudget: NewCompareBudget()}
	e, err := ParseExpr("contains(needs.a.outputs.x, 'y')")
	if err != nil {
		t.Fatal(err)
	}
	for range maxComparedBytes>>20 - 1 {
		if _, err := e.Eval(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.Eval(ctx); err != errComparesTooMuch {
		t.Errorf("err = %v", err)
	}
}
