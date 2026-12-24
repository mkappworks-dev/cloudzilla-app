package workflow

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
)

const cacheHead = "on: push\njobs:\n  a:\n    runs-on: x\n    steps: [{run: x}]\n    cache:\n"

func TestParse_Cache(t *testing.T) {
	w, errs := Parse("w.yml", []byte(cacheHead+`      - key: go-${{ hashFiles('go.sum', '**/go.sum') }}
        path: ~/go/pkg/mod
        restore-keys: go-
      - key: >
          ${{ matrix.os }}
        path: |
          node_modules

          ${{ matrix.dir }}/x
        restore-keys: [a, "b-${{ hashfiles('x') }}"]
`))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	want := []runnerapi.CacheSpec{
		{Key: "go-${{ hashFiles('go.sum', '**/go.sum') }}", Paths: []string{"~/go/pkg/mod"}, RestoreKeys: []string{"go-"}},
		{Key: "${{ matrix.os }}", Paths: []string{"node_modules", "${{ matrix.dir }}/x"}, RestoreKeys: []string{"a", "b-${{ hashfiles('x') }}"}},
	}
	if !reflect.DeepEqual(w.Jobs[0].Caches, want) {
		t.Errorf("caches = %+v", w.Jobs[0].Caches)
	}
}

func TestParse_CacheErrors(t *testing.T) {
	const hashOnly = "hashFiles() can only be used in a cache's key"
	for name, tt := range map[string]struct {
		yaml string
		line int
		want string
	}{
		"a mapping":           {"      key: x\n", 7, "cache must be a list"},
		"too many":            {strings.Repeat("      - {key: k, path: p}\n", 6), 7, "6 caches is over the limit of 5"},
		"no key":              {"      - path: x\n", 7, `requires "key"`},
		"no path":             {"      - key: x\n", 7, `requires "path"`},
		"an empty key":        {"      - {key: '', path: p}\n", 7, "key must not be empty"},
		"an empty path":       {"      - {key: k, path: []}\n", 7, "path must not be empty"},
		"a glob":              {"      - key: k\n        path: '**/node_modules'\n", 8, "patterns are not supported"},
		"outside the job":     {"      - key: k\n        path: ../x\n", 8, "must be inside the checkout"},
		"the whole home":      {"      - key: k\n        path: ~/\n", 8, "must name a directory below ~/"},
		"too many restores":   {"      - key: k\n        path: p\n        restore-keys: [a,b,c,d,e,f,g,h,i,j,k]\n", 9, "11 restore-keys is over the limit of 10"},
		"a runner's path":     {"      - key: k\n        path: ~/.cz-step/1.env\n", 8, "belongs to the runner"},
		"a long key":          {"      - key: " + strings.Repeat("k", 513) + "\n        path: p\n", 7, "over the limit of 512 bytes"},
		"a key of two lines":  {"      - key: \"a\\nb\"\n        path: p\n", 7, "must be one line"},
		"a rooted pattern":    {"      - key: ${{ hashFiles('/go.sum') }}\n        path: p\n", 7, `"/go.sum" never matches`},
		"a class in a glob":   {"      - key: ${{ hashFiles('./a', '!./[ab]') }}\n        path: p\n", 7, "which are not supported"},
		"a secret":            {"      - key: k-${{ secrets.X }}\n        path: p\n", 7, "can't use secrets.X"},
		"the token":           {"      - key: k-${{ github.token }}\n        path: p\n", 7, "can't use github.token"},
		"a step's output":     {"      - key: k-${{ steps.a.outputs.b }}\n        path: p\n", 7, "can only be used in a step"},
		"a broken expression": {"      - key: k\n        path: p\n        restore-keys: \"${{ x\"\n", 9, "unterminated"},
		"hashFiles in a path": {"      - key: k\n        path: \"${{ hashFiles('x') }}\"\n", 8, hashOnly},
		"hashFiles in env":    {"      - {key: k, path: p}\n    env: {A: \"${{ hashFiles('x') }}\"}\n", 8, hashOnly},
		"hashFiles in an if":  {"      - {key: k, path: p}\n    if: hashFiles('x') != ''\n", 8, hashOnly},
		"hashFiles of none":   {"      - {key: \"${{ hashFiles() }}\", path: p}\n", 7, "wrong number of arguments"},
	} {
		t.Run(name, func(t *testing.T) {
			_, errs := Parse("w.yml", []byte(cacheHead+tt.yaml))
			for _, e := range errs {
				if e.Line == tt.line && strings.Contains(e.Message, tt.want) {
					return
				}
			}
			t.Errorf("no error at line %d with %q in %v", tt.line, tt.want, errs)
		})
	}
}
