package seed

import (
	"embed"
	"io/fs"
	"math/rand/v2"
	"path"
	"strings"
)

//go:embed all:programs
var programs embed.FS

type identifier struct{ verb, noun string }

func ident(rng *rand.Rand) identifier { return identifier{pick(rng, verbs), pick(rng, nouns)} }

func (id identifier) camel() string  { return id.verb + capitalize(id.noun) }
func (id identifier) pascal() string { return capitalize(id.verb) + capitalize(id.noun) }
func (id identifier) snake() string  { return id.verb + "_" + id.noun }
func (id identifier) phrase() string { return id.verb + " " + id.noun }

type language struct {
	Name             string
	Ext              string
	Fence            string
	Dir              string
	Gitignore        string
	header           string
	step, options    string
	imports          string
	index, indexLine string
	manifest         func(module string, rng *rand.Rand) (path, content string)
}

func (l *language) name(id identifier) string {
	switch l.Fence {
	case "go":
		return id.pascal()
	case "ts", "js":
		return id.camel()
	}
	return id.snake()
}

func (l *language) program(module string) map[string]string {
	name := path.Base(module)
	fill := strings.NewReplacer("{{module}}", module, "{{name}}", name, "{{crate}}", strings.ReplaceAll(name, "-", "_"))
	root := "programs/" + l.Fence
	out := map[string]string{}
	err := fs.WalkDir(programs, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := programs.ReadFile(p)
		out[strings.TrimSuffix(strings.TrimPrefix(p, root+"/"), ".tmpl")] = fill.Replace(string(b))
		return err
	})
	if err != nil {
		panic(err)
	}
	return out
}

func stem(p string) string { return strings.TrimSuffix(path.Base(p), path.Ext(p)) }

func (l *language) block(rng *rand.Rand, id identifier, from *block, fromPath string) block {
	b := block{name: l.name(id), step: chance(rng, 0.7)}
	tmpl, call := l.options, "clean"
	switch l.Fence {
	case "go":
		call = "text.Clean"
	case "rust":
		call = "text::clean"
	}
	if b.step {
		tmpl = l.step
	}
	if from != nil {
		b.uses, call = from.name, from.name
		if l.Fence == "rust" {
			call = "crate::" + stem(fromPath) + "::" + call
		}
		tmpl = l.imports + tmpl
	}
	b.text = "\n" + strings.NewReplacer("{from}", call, "{file}", stem(fromPath), "{name}", b.name, "{type}", id.pascal(), "{phrase}", id.phrase()).Replace(tmpl)
	return b
}

func (l *language) fileName(id identifier) string {
	stem := id.noun
	if l.Ext == ".go" || l.Ext == ".py" || l.Ext == ".rs" || l.Ext == ".rb" {
		stem = id.noun + "_" + id.verb
	}
	return l.Dir + "/" + stem + l.Ext
}

func pickDeps(rng *rand.Rand, all []string) []string {
	n := 1 + rng.IntN(len(all))
	out := make([]string, 0, n)
	for _, i := range rng.Perm(len(all))[:n] {
		out = append(out, all[i])
	}
	return out
}

var languages = []*language{
	{
		Name: "Go", Ext: ".go", Fence: "go", Dir: "internal/app", Gitignore: "/bin/\n*.test\ncoverage.out\n",
		header: `package app

import (
	"fmt"

	"{{module}}/internal/text"
)
`,
		step: `func {name}(items []string) ([]string, error) {
	cleaned, err := {from}(items)
	if err != nil {
		return nil, fmt.Errorf("{phrase}: %w", err)
	}
	return text.Unique(cleaned), nil
}
`,
		options: `type {type}Options struct {
	Limit   int
	Verbose bool
}

func {name}(items []string, opts {type}Options) ([]string, error) {
	kept, err := {from}(items)
	if err != nil {
		return nil, fmt.Errorf("{phrase}: %w", err)
	}
	if opts.Verbose {
		fmt.Println("{phrase}:", len(kept))
	}
	return text.Limit(kept, opts.Limit), nil
}
`,
		manifest: func(module string, rng *rand.Rand) (string, string) {
			deps := pickDeps(rng, []string{"github.com/spf13/cobra v1.8.1", "github.com/go-chi/chi/v5 v5.1.0", "github.com/jmoiron/sqlx v1.4.0", "golang.org/x/sync v0.8.0", "github.com/stretchr/testify v1.9.0"})
			return "go.mod", "module " + module + "\n\ngo 1.23\n\nrequire (\n\t" + strings.Join(deps, "\n\t") + "\n)\n"
		},
	},
	{
		Name: "Python", Ext: ".py", Fence: "python", Dir: "src", Gitignore: "__pycache__/\n*.pyc\n.venv/\n",
		header: `import logging

from src.text import clean, limit, unique

log = logging.getLogger(__name__)
`,
		imports: "from src.{file} import {from}\n\n",
		step: `def {name}(items):
    cleaned = {from}(items)
    log.debug("{phrase}: %d items", len(cleaned))
    return unique(cleaned)
`,
		options: `class {type}:
    def __init__(self, count=10):
        self.count = count

    def run(self, items):
        return limit({from}(items), self.count)
`,
		manifest: func(_ string, rng *rand.Rand) (string, string) {
			deps := pickDeps(rng, []string{"requests==2.32.3", "fastapi==0.115.0", "pydantic==2.9.2", "sqlalchemy==2.0.35", "pytest==8.3.3"})
			return "requirements.txt", strings.Join(deps, "\n") + "\n"
		},
	},
	{
		Name: "TypeScript", Ext: ".ts", Fence: "ts", Dir: "src", Gitignore: "node_modules/\ndist/\n",
		header:  "import { clean, limit, unique } from \"./text.ts\";\n",
		imports: "import { {from} } from \"./{file}.ts\";\n\n",
		step: `export function {name}(items: string[]): string[] {
  const cleaned = {from}(items);
  return unique(cleaned);
}
`,
		options: `export interface {type}Options {
  count?: number;
  verbose?: boolean;
}

export function {name}(items: string[], opts: {type}Options = {}): string[] {
  const kept = {from}(items);
  if (opts.verbose) console.log("{phrase}:", kept.length);
  return limit(kept, opts.count ?? 10);
}
`,
		manifest: func(module string, rng *rand.Rand) (string, string) {
			return "package.json", packageJSON(module, "module", rng, []string{"\"zod\": \"^3.23.8\"", "\"express\": \"^4.21.0\"", "\"date-fns\": \"^4.1.0\"", "\"typescript\": \"^5.6.2\""})
		},
	},
	{
		Name: "JavaScript", Ext: ".js", Fence: "js", Dir: "lib", Gitignore: "node_modules/\ncoverage/\n",
		header:  "\"use strict\";\n\nconst { clean, limit, unique } = require(\"./text.js\");\n",
		imports: "const { {from} } = require(\"./{file}.js\");\n\n",
		step: `function {name}(items) {
  const cleaned = {from}(items);
  return unique(cleaned);
}
module.exports.{name} = {name};
`,
		options: `function {name}(items, { count = 10, verbose = false } = {}) {
  const kept = {from}(items);
  if (verbose) console.log("{phrase}:", kept.length);
  return limit(kept, count);
}
module.exports.{name} = {name};
`,
		manifest: func(module string, rng *rand.Rand) (string, string) {
			return "package.json", packageJSON(module, "commonjs", rng, []string{"\"lodash\": \"^4.17.21\"", "\"axios\": \"^1.7.7\"", "\"commander\": \"^12.1.0\"", "\"jest\": \"^29.7.0\""})
		},
	},
	{
		Name: "Rust", Ext: ".rs", Fence: "rust", Dir: "src", Gitignore: "/target/\n",
		header:    "use crate::text;\n",
		index:     "src/lib.rs",
		indexLine: "pub mod {file};\n",
		step: `pub fn {name}(items: &[String]) -> Vec<String> {
    let cleaned = {from}(items);
    text::unique(cleaned)
}
`,
		options: `pub struct {type}Options {
    pub count: usize,
}

pub fn {name}(items: &[String], options: &{type}Options) -> Vec<String> {
    let kept = {from}(items);
    text::limit(kept, options.count)
}
`,
		manifest: func(module string, rng *rand.Rand) (string, string) {
			deps := pickDeps(rng, []string{"serde = \"1.0\"", "tokio = \"1.40\"", "clap = \"4.5\"", "anyhow = \"1.0\"", "regex = \"1.11\""})
			name := module[strings.LastIndex(module, "/")+1:]
			return "Cargo.toml", "[package]\nname = \"" + name + "\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\n" + strings.Join(deps, "\n") + "\n"
		},
	},
	{
		Name: "Ruby", Ext: ".rb", Fence: "ruby", Dir: "lib", Gitignore: ".bundle/\nvendor/\n",
		header:  "# frozen_string_literal: true\n\nrequire_relative \"text\"\n",
		imports: "require_relative \"{file}\"\n\n",
		step: `def {name}(items)
  cleaned = {from}(items)
  unique(cleaned)
end
`,
		options: `class {type}
  def initialize(count: 10)
    @count = count
  end

  def call(items)
    limit({from}(items), @count)
  end
end
`,
		manifest: func(string, *rand.Rand) (string, string) {
			return "Gemfile", "source \"https://rubygems.org\"\n\ngem \"rake\"\ngem \"rspec\"\n"
		},
	},
}

func packageJSON(module, kind string, rng *rand.Rand, all []string) string {
	name := module[strings.LastIndex(module, "/")+1:]
	return "{\n  \"name\": \"" + name + "\",\n  \"version\": \"0.1.0\",\n  \"type\": \"" + kind + "\",\n  \"dependencies\": {\n    " +
		strings.Join(pickDeps(rng, all), ",\n    ") + "\n  }\n}\n"
}

type block struct {
	text string
	name string
	uses string
	step bool
}

// Renders as header + blocks so an appended or removed block maps to known line numbers.
type srcFile struct {
	header string
	blocks []block
	lang   *language
}

func (f *srcFile) render() string {
	var b strings.Builder
	b.WriteString(f.header)
	for _, blk := range f.blocks {
		b.WriteString(blk.text)
	}
	return b.String()
}

func (f *srcFile) uses(name string) bool {
	for _, b := range f.blocks {
		if b.uses == name {
			return true
		}
	}
	return false
}

func lineCount(s string) int { return strings.Count(s, "\n") }
